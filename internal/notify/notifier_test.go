package notify

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/luontola/upload-only/internal/bytesize"
	"github.com/luontola/upload-only/internal/config"
	"github.com/luontola/upload-only/internal/store"
)

var zone = time.FixedZone("EET", 2*60*60)

type fakeSender struct {
	sent []Message
	// err is the result of the next sends.
	err   error
	tries int
}

func (f *fakeSender) Send(_ context.Context, msg Message) error {
	f.tries++
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, msg)
	return nil
}

type env struct {
	t        *testing.T
	dir      string
	now      time.Time
	store    *store.Store
	sender   *fakeSender
	notifier *Notifier
}

const pagesJSON = `{"pages": [{"path": "me", "title": "Upload to Me", "fields": [
	{"name": "name", "label": "Your name", "type": "text", "required": true, "folderName": true},
	{"name": "comments", "label": "Comments", "type": "textarea"}]}]}`

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, dir: t.TempDir(), now: time.Date(2026, 12, 1, 6, 0, 0, 0, zone), sender: &fakeSender{}}
	e.restart()
	return e
}

// restart opens a new store and notifier on the same folder, like after a server restart.
func (e *env) restart() {
	e.t.Helper()
	st, err := store.Open(store.Options{
		Dir:                  e.dir,
		ChunkSize:            4,
		SetOpenDuration:      time.Hour,
		IncompleteSetTimeout: 6 * time.Hour,
		Now:                  func() time.Time { return e.now },
		FreeBytes:            func(string) (int64, error) { return 123_400_000_000, nil },
	})
	if err != nil {
		e.t.Fatal(err)
	}
	pages, err := config.ParsePages([]byte(pagesJSON))
	if err != nil {
		e.t.Fatal(err)
	}
	n, err := New(Options{
		Store:       st,
		Pages:       pages,
		Sender:      e.sender,
		From:        "Upload Only <uploads@mg.example.com>",
		To:          "owner@example.com",
		MinInterval: 12 * time.Hour,
		Now:         func() time.Time { return e.now },
	})
	if err != nil {
		e.t.Fatal(err)
	}
	e.store, e.notifier = st, n
}

func (e *env) at(hhmm string) {
	e.t.Helper()
	t, err := time.Parse("15:04", hhmm)
	if err != nil {
		e.t.Fatal(err)
	}
	y, m, d := e.now.Date()
	e.now = time.Date(y, m, d, t.Hour(), t.Minute(), 0, 0, zone)
}

func (e *env) nextDay() {
	e.now = e.now.AddDate(0, 0, 1)
}

// createSet makes a set with an empty file, so the set is complete. It closes after 1 hour.
func (e *env) createSet(page, name string, files ...store.NewFile) string {
	e.t.Helper()
	if len(files) == 0 {
		files = []store.NewFile{{Name: "empty.txt"}}
	}
	upload, err := e.store.CreateSet(store.CreateRequest{
		Page:       page,
		Form:       map[string]string{"name": name},
		FolderName: name,
		Files:      files,
		Client:     store.Client{SessionHash: "session"},
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return upload.UploadID
}

// check runs a check, and returns the upload IDs in the email that it sent, or nil.
func (e *env) check() []string {
	e.t.Helper()
	before := len(e.sender.sent)
	if _, err := e.notifier.Check(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	if len(e.sender.sent) == before {
		return nil
	}
	var ids []string
	for l := range strings.Lines(e.sender.sent[len(e.sender.sent)-1].Text) {
		if id, ok := strings.CutPrefix(strings.TrimSpace(l), "Upload ID: "); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

func TestSendsWhenTheUploadsHaveStopped(t *testing.T) {
	e := newEnv(t)
	first := e.createSet("me", "First") // closes at 07:00

	e.at("06:59")
	if got := e.check(); got != nil {
		t.Errorf("while the set is open: got an email with %v", got)
	}
	e.at("07:00")
	if got := e.check(); !slices.Equal(got, []string{first}) {
		t.Errorf("when the set is closed: got %v, want %v", got, []string{first})
	}
	e.at("08:00")
	if got := e.check(); got != nil {
		t.Errorf("no new sets: got an email with %v", got)
	}
}

func TestWaitsForTheMinInterval(t *testing.T) {
	e := newEnv(t)
	first := e.createSet("me", "First")
	e.at("07:00")
	if got := e.check(); !slices.Equal(got, []string{first}) {
		t.Fatalf("got %v, want %v", got, []string{first})
	}
	e.at("08:00")
	second := e.createSet("me", "Second") // closes at 09:00

	e.at("18:59")
	if got := e.check(); got != nil {
		t.Errorf("before 12 hours: got an email with %v", got)
	}
	e.at("19:00")
	if got := e.check(); !slices.Equal(got, []string{second}) {
		t.Errorf("after 12 hours: got %v, want only %v", got, []string{second})
	}
	e.nextDay()
	e.at("08:00")
	if got := e.check(); got != nil {
		t.Errorf("no new sets: got an email with %v", got)
	}
}

func TestDoesNotWaitForActiveSets(t *testing.T) {
	e := newEnv(t)
	closed := e.createSet("me", "Closed") // closes at 07:00
	e.at("06:30")
	open := e.createSet("me", "Open") // closes at 07:30

	e.at("07:00")
	if got := e.check(); !slices.Equal(got, []string{closed}) {
		t.Errorf("while a set is open: got %v, want only %v", got, []string{closed})
	}
	if text := e.sender.sent[0].Text; !strings.Contains(text, "\nStill uploading or open: 1 upload set. They will be in a later email.\n") {
		t.Errorf("the email does not tell about the open set:\n%s", text)
	}
	e.at("19:00")
	if got := e.check(); !slices.Equal(got, []string{open}) {
		t.Errorf("after 12 hours: got %v, want %v", got, []string{open})
	}
}

func TestRetriesAFailedSend(t *testing.T) {
	e := newEnv(t)
	id := e.createSet("me", "First")
	e.sender.err = errors.New("network error")

	e.at("07:00")
	if sent, err := e.notifier.Check(context.Background()); sent || err == nil || !strings.Contains(err.Error(), "network error") {
		t.Errorf("got sent %v, error %v; want the send error", sent, err)
	}
	e.sender.err = nil
	e.at("07:14")
	if got := e.check(); got != nil || e.sender.tries != 1 {
		t.Errorf("before 15 minutes: got %v after %d tries", got, e.sender.tries)
	}
	e.at("07:15")
	if got := e.check(); !slices.Equal(got, []string{id}) {
		t.Errorf("after 15 minutes: got %v, want %v", got, []string{id})
	}
}

func TestRestartRemembersTheLastEmail(t *testing.T) {
	e := newEnv(t)
	first := e.createSet("me", "First")
	e.at("07:00")
	if got := e.check(); !slices.Equal(got, []string{first}) {
		t.Fatalf("got %v, want %v", got, []string{first})
	}
	e.at("08:00")
	e.createSet("me", "Second")
	e.at("12:00")

	e.restart()

	if got := e.check(); got != nil {
		t.Errorf("after a restart, before 12 hours: got an email with %v", got)
	}
	e.at("19:00")
	if got := e.check(); len(got) != 1 || got[0] == first {
		t.Errorf("after 12 hours: got %v, want only the second set", got)
	}
}

func TestEmailContent(t *testing.T) {
	e := newEnv(t)
	complete := e.createSet("me", "Jöhn Doe", store.NewFile{Name: "video.mp4", Size: 4}, store.NewFile{Name: "notes:1.txt", Size: 8}, store.NewFile{Name: "big.bin", Size: 8})
	if _, err := e.store.WriteChunk(complete, "session", 0, 0, strings.NewReader("0123")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.WriteChunk(complete, "session", 1, 0, strings.NewReader("0123")); err != nil {
		t.Fatal(err)
	}
	if err := e.store.CancelFile(complete, "session", 2); err != nil {
		t.Fatal(err)
	}
	e.at("07:00")
	upload, err := e.store.CreateSet(store.CreateRequest{
		Page:   "old-page",
		Form:   map[string]string{"name": "Mary", "message": "Line 1\r\nLine 2\n", "empty": ""},
		Files:  []store.NewFile{{Name: "a.txt"}},
		Client: store.Client{SessionHash: "session"},
	})
	if err != nil {
		t.Fatal(err)
	}
	other := upload.UploadID
	e.at("12:00") // the first set is closed with an incomplete file after 6 hours
	usage, err := e.store.DiskUsage()
	if err != nil {
		t.Fatal(err)
	}
	size := map[string]int64{}
	for _, u := range usage.Sets {
		size[u.UploadID] = u.Bytes
	}

	if got := e.check(); len(got) != 2 {
		t.Fatalf("got %v, want 2 sets", got)
	}

	msg := e.sender.sent[0]
	if msg.From != "Upload Only <uploads@mg.example.com>" || msg.To != "owner@example.com" {
		t.Errorf("from %q, to %q", msg.From, msg.To)
	}
	inEmail := bytesize.Format(size[complete] + size[other])
	if want := "Upload Only: 2 new upload sets, " + inEmail; msg.Subject != want {
		t.Errorf("subject\ngot  %q\nwant %q", msg.Subject, want)
	}
	partial := usage.Sets[slices.IndexFunc(usage.Sets, func(u store.SetUsage) bool { return u.UploadID == complete })].PartialBytes
	want := fmt.Sprintf(`Upload sets in this email: 2. They are closed: they accept no more files.

Free disk space: 123.4 GB
All upload sets on disk: %s
The upload sets in this email: %s

Incomplete data, in the .partial folder of the set. The app does not delete it.
- %s: %s


Upload ID: %s
Page: Upload to Me (/me)
Created: 2026-12-01 06:00:00
Your name: Jöhn Doe
Files: 3, 20 B
- video.mp4
  4 B, complete, MD5 %s
- notes_1.txt
  4 / 8 B uploaded, incomplete
  Original name: notes:1.txt
- big.bin
  8 B, cancelled


Upload ID: %s
Page: /old-page
Created: 2026-12-01 07:00:00
message:
  Line 1
  Line 2
name: Mary
Files: 1, 0 B
- a.txt
  0 B, complete, MD5 d41d8cd98f00b204e9800998ecf8427e
`, bytesize.Format(usage.Total), inEmail, complete, bytesize.Format(partial),
		complete, "eb62f6b9306db575c2d596b1279627a4", other)
	if msg.Text != want {
		t.Errorf("text\ngot:\n%s\nwant:\n%s", msg.Text, want)
	}
}
