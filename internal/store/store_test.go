package store

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const (
	sessionA = "session-a-hash"
	sessionB = "session-b-hash"
	minFree  = 1000
	maxFiles = 6
)

type env struct {
	t     *testing.T
	dir   string
	now   time.Time
	free  int64
	log   bytes.Buffer
	store *Store
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{
		t:    t,
		dir:  t.TempDir(),
		now:  time.Date(2026, 12, 1, 15, 30, 12, 0, time.Local),
		free: 1 << 40,
	}
	e.restart()
	return e
}

// restart opens a new store on the same folder, like after a server restart.
func (e *env) restart() {
	e.t.Helper()
	s, err := Open(Options{
		Dir:                  e.dir,
		ChunkSize:            4,
		MinFreeBytes:         minFree,
		SetOpenDuration:      time.Hour,
		IncompleteSetTimeout: 6 * time.Hour,
		MaxFiles:             maxFiles,
		Now:                  func() time.Time { return e.now },
		FreeBytes:            func(string) (int64, error) { return e.free, nil },
		Logger:               log.New(&e.log, "", 0),
	})
	if err != nil {
		e.t.Fatal(err)
	}
	e.store = s
}

var lastModified = time.UnixMilli(1764590000000)

func file(name string, size int64) NewFile {
	return NewFile{Name: name, Size: size, LastModified: lastModified}
}

func (e *env) create(folderName string, files ...NewFile) *Upload {
	e.t.Helper()
	upload, err := e.store.CreateSet(CreateRequest{
		Page:       "me",
		Form:       map[string]string{"name": folderName, "comments": ""},
		FolderName: folderName,
		Files:      files,
		Client:     Client{IP: "203.0.113.1", UserAgent: "Test", AcceptLanguage: "fi", SessionHash: sessionA},
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return upload
}

func (e *env) meta(uploadID string) *Meta {
	e.t.Helper()
	m, err := readMeta(filepath.Join(e.dir, uploadID))
	if err != nil {
		e.t.Fatal(err)
	}
	return m
}

func (e *env) put(uploadID string, fileID int, offset int64, data string) *ChunkResult {
	e.t.Helper()
	result, err := e.store.WriteChunk(uploadID, sessionA, fileID, offset, strings.NewReader(data))
	if err != nil {
		e.t.Fatal(err)
	}
	return result
}

func (e *env) readFile(uploadID, name string) string {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.dir, uploadID, name))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(data)
}

func md5hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func assertOffsetError(t *testing.T, err error, want int64) {
	t.Helper()
	var oe *OffsetError
	if !errors.As(err, &oe) {
		t.Fatalf("got %v, want an OffsetError", err)
	}
	if oe.Offset != want {
		t.Errorf("offset: got %d, want %d", oe.Offset, want)
	}
}

// Creating sets

func TestOpenValidatesTheOptions(t *testing.T) {
	_, err := Open(Options{MinFreeBytes: -1})
	want := "store options: Dir is empty\n" +
		"ChunkSize must be > 0, got 0\n" +
		"MinFreeBytes must be >= 0, got -1\n" +
		"MaxFiles must be > 0, got 0\n" +
		"SetOpenDuration must be > 0, got 0s\n" +
		"IncompleteSetTimeout must be > 0, got 0s"
	if err == nil || err.Error() != want {
		t.Errorf("got %v\nwant %s", err, want)
	}
}

func TestCreateSet(t *testing.T) {
	e := newEnv(t)

	upload := e.create("John Doe", file("video1.mp4", 10), file("video2.mp4", 5))

	if !regexp.MustCompile(`^2026-12-01_153012_John_Doe_[a-z0-9]{4}$`).MatchString(upload.UploadID) {
		t.Errorf("upload ID: got %q", upload.UploadID)
	}
	if upload.ChunkSize != 4 {
		t.Errorf("chunk size: got %d", upload.ChunkSize)
	}
	want := []FileUpload{{ID: 0, Name: "video1.mp4"}, {ID: 1, Name: "video2.mp4"}}
	if !equalFiles(upload.Files, want) {
		t.Errorf("files: got %+v, want %+v", upload.Files, want)
	}

	m := e.meta(upload.UploadID)
	if m.UploadID != upload.UploadID || m.Page != "me" || m.Form["name"] != "John Doe" {
		t.Errorf("meta: got %+v", m)
	}
	if !m.CreatedAt.Equal(e.now) || !m.LastActivityAt.Equal(e.now) {
		t.Errorf("times: got %v and %v", m.CreatedAt, m.LastActivityAt)
	}
	if m.Client != (Client{IP: "203.0.113.1", UserAgent: "Test", AcceptLanguage: "fi", SessionHash: sessionA}) {
		t.Errorf("client: got %+v", m.Client)
	}
	f := m.Files[0]
	if f.ID != 0 || f.OriginalName != "video1.mp4" || f.Name != "video1.mp4" || f.Size != 10 ||
		!f.LastModified.Equal(lastModified) || f.Status != StatusUploading || !f.StartedAt.Equal(e.now) || f.CompletedAt != nil {
		t.Errorf("file: got %+v", f)
	}
}

func equalFiles(a, b []FileUpload) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCreateSetWithoutFolderName(t *testing.T) {
	e := newEnv(t)

	upload := e.create("", file("a.txt", 1))

	if !regexp.MustCompile(`^2026-12-01_153012_[a-z0-9]{4}$`).MatchString(upload.UploadID) {
		t.Errorf("upload ID: got %q", upload.UploadID)
	}
}

func TestCreateSetSanitizesTheFolderName(t *testing.T) {
	e := newEnv(t)

	upload := e.create("../../etc", file("a.txt", 1))

	if !regexp.MustCompile(`^2026-12-01_153012_etc_[a-z0-9]{4}$`).MatchString(upload.UploadID) {
		t.Errorf("upload ID: got %q", upload.UploadID)
	}
}

func TestCreateSetFileNames(t *testing.T) {
	e := newEnv(t)

	upload := e.create("x",
		file("a.txt", 1), file("a.txt", 1), file("A.TXT", 1),
		file("meta.json", 1), file("../.partial", 1), file("", 1))

	var got []string
	for _, f := range upload.Files {
		got = append(got, f.Name)
	}
	want := "a.txt|a (1).txt|A (2).TXT|meta (1).json|partial|file"
	if strings.Join(got, "|") != want {
		t.Errorf("got %q, want %q", strings.Join(got, "|"), want)
	}
	if m := e.meta(upload.UploadID); m.Files[4].OriginalName != "../.partial" {
		t.Errorf("original name: got %q", m.Files[4].OriginalName)
	}
}

func TestCreateSetWithEmptyFile(t *testing.T) {
	e := newEnv(t)

	upload := e.create("x", file("empty.txt", 0))

	if !upload.Files[0].Complete {
		t.Error("the empty file is not complete")
	}
	f := e.meta(upload.UploadID).Files[0]
	if f.Status != StatusComplete || f.MD5 != md5hex("") || f.CompletedAt == nil {
		t.Errorf("file: got %+v", f)
	}
	if got := e.readFile(upload.UploadID, "empty.txt"); got != "" {
		t.Errorf("content: got %q", got)
	}
}

func TestCreateSetValidation(t *testing.T) {
	e := newEnv(t)
	for name, files := range map[string][]NewFile{
		"no files":      nil,
		"negative size": {file("a", -1)},
		"size overflow": {file("a", 1<<62), file("b", 1<<62)},
		"long name":     {file(strings.Repeat("a", 1025), 1)},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.store.CreateSet(CreateRequest{Files: files, Client: Client{SessionHash: sessionA}})
			if !errors.Is(err, ErrInvalid) {
				t.Errorf("got %v, want ErrInvalid", err)
			}
		})
	}
}

func TestCreateSetRefusesWhenDiskIsFull(t *testing.T) {
	e := newEnv(t)
	e.free = minFree + 15

	_, err := e.store.CreateSet(CreateRequest{Files: []NewFile{file("a", 10), file("b", 6)}, Client: Client{SessionHash: sessionA}})
	if !errors.Is(err, ErrNoSpace) {
		t.Errorf("got %v, want ErrNoSpace", err)
	}
	entries, _ := os.ReadDir(e.dir)
	if len(entries) != 0 {
		t.Errorf("a folder was made: %v", entries)
	}

	e.create("x", file("a", 10), file("b", 5)) // exactly at the limit
}

func TestCreateSetAcceptsLongOriginalName(t *testing.T) {
	e := newEnv(t)
	upload := e.create("x", file(strings.Repeat("a", 1024), 1))
	if got := e.meta(upload.UploadID).Files[0].OriginalName; len(got) != 1024 {
		t.Errorf("original name: got %d bytes", len(got))
	}
}

func TestCreateSetRefusesTooManyFiles(t *testing.T) {
	e := newEnv(t)
	files := make([]NewFile, maxFiles+1)
	for i := range files {
		files[i] = file("a", 1)
	}

	_, err := e.store.CreateSet(CreateRequest{Files: files, Client: Client{SessionHash: sessionA}})
	var tooMany *TooManyFilesError
	if !errors.As(err, &tooMany) || tooMany.Max != maxFiles {
		t.Errorf("got %v, want TooManyFilesError", err)
	}
	entries, _ := os.ReadDir(e.dir)
	if len(entries) != 0 {
		t.Errorf("a folder was made: %v", entries)
	}

	e.create("x", files[:maxFiles]...) // exactly at the limit
}

// Uploading chunks

func TestUploadInChunks(t *testing.T) {
	e := newEnv(t)
	upload := e.create("x", file("data.bin", 10))
	id := upload.UploadID

	if r := e.put(id, 0, 0, "0123"); *r != (ChunkResult{Offset: 4}) {
		t.Errorf("chunk 1: got %+v", r)
	}
	if r := e.put(id, 0, 4, "4567"); *r != (ChunkResult{Offset: 8}) {
		t.Errorf("chunk 2: got %+v", r)
	}
	if _, err := os.Stat(filepath.Join(e.dir, id, ".partial", "0.part")); err != nil {
		t.Errorf("no partial file during the upload: %v", err)
	}
	r := e.put(id, 0, 8, "89")
	if *r != (ChunkResult{Offset: 10, Complete: true, MD5: md5hex("0123456789")}) {
		t.Errorf("chunk 3: got %+v", r)
	}

	if got := e.readFile(id, "data.bin"); got != "0123456789" {
		t.Errorf("content: got %q", got)
	}
	f := e.meta(id).Files[0]
	if f.Status != StatusComplete || f.MD5 != md5hex("0123456789") || f.CompletedAt == nil {
		t.Errorf("meta: got %+v", f)
	}
	if _, err := os.Stat(filepath.Join(e.dir, id, ".partial")); !os.IsNotExist(err) {
		t.Errorf("the .partial folder was not removed: %v", err)
	}
	status, err := e.store.FileStatus(id, sessionA, 0)
	if err != nil {
		t.Fatal(err)
	}
	if *status != (FileStatus{Offset: 10, Size: 10, Complete: true, MD5: md5hex("0123456789")}) {
		t.Errorf("status: got %+v", status)
	}
}

func TestFileStatusDuringUpload(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 10)).UploadID
	e.put(id, 0, 0, "0123")

	status, err := e.store.FileStatus(id, sessionA, 0)
	if err != nil {
		t.Fatal(err)
	}
	if *status != (FileStatus{Offset: 4, Size: 10}) {
		t.Errorf("got %+v", status)
	}
}

func TestWrongOffset(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 10)).UploadID
	e.put(id, 0, 0, "0123")

	_, err := e.store.WriteChunk(id, sessionA, 0, 0, strings.NewReader("0123"))
	assertOffsetError(t, err, 4)
	_, err = e.store.WriteChunk(id, sessionA, 0, 8, strings.NewReader("89"))
	assertOffsetError(t, err, 4)
}

func TestChunkAfterComplete(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 2)).UploadID
	e.put(id, 0, 0, "01")

	// a retry of the last chunk, e.g. after the response was lost
	_, err := e.store.WriteChunk(id, sessionA, 0, 0, strings.NewReader("01"))
	assertOffsetError(t, err, 2)

	r := e.put(id, 0, 2, "")
	if *r != (ChunkResult{Offset: 2, Complete: true, MD5: md5hex("01")}) {
		t.Errorf("got %+v", r)
	}
}

func TestChunkLargerThanTheFile(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 5)).UploadID
	e.put(id, 0, 0, "0123")

	_, err := e.store.WriteChunk(id, sessionA, 0, 4, strings.NewReader("45"))
	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("got %v, want ErrTooLarge", err)
	}
	r := e.put(id, 0, 4, "4")
	if !r.Complete || e.readFile(id, "data.bin") != "01234" {
		t.Errorf("got %+v and %q", r, e.readFile(id, "data.bin"))
	}
}

// failingReader returns data and then an error, like a client that disconnects.
type failingReader struct {
	data string
}

func (f *failingReader) Read(p []byte) (int, error) {
	if f.data == "" {
		return 0, errors.New("connection reset")
	}
	n := copy(p, f.data)
	f.data = f.data[n:]
	return n, nil
}

func TestReadErrorKeepsTheReceivedData(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 10)).UploadID

	r, err := e.store.WriteChunk(id, sessionA, 0, 0, &failingReader{data: "012"})
	if err == nil || err.Error() != "connection reset" {
		t.Errorf("error: got %v", err)
	}
	if r == nil || r.Offset != 3 {
		t.Fatalf("result: got %+v, want offset 3", r)
	}

	e.put(id, 0, 3, "3456")
	r = e.put(id, 0, 7, "789")
	if r.MD5 != md5hex("0123456789") || e.readFile(id, "data.bin") != "0123456789" {
		t.Errorf("got %+v and %q", r, e.readFile(id, "data.bin"))
	}
}

func TestOneChunkAtATimeForEachFile(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 8), file("b.bin", 8)).UploadID
	pr, pw := io.Pipe()
	done := make(chan error)
	go func() {
		_, err := e.store.WriteChunk(id, sessionA, 0, 0, pr)
		done <- err
	}()
	if _, err := pw.Write([]byte("01")); err != nil { // the first upload has started
		t.Fatal(err)
	}

	_, err := e.store.WriteChunk(id, sessionA, 0, 0, strings.NewReader("0123"))
	if !errors.Is(err, ErrBusy) {
		t.Errorf("same file: got %v, want ErrBusy", err)
	}
	e.put(id, 1, 0, "0123") // another file is OK

	if _, err := pw.Write([]byte("23")); err != nil {
		t.Fatal(err)
	}
	pw.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	e.put(id, 0, 4, "4567") // the file is not busy anymore
}

func TestResumeAfterRestart(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 10)).UploadID
	e.put(id, 0, 0, "0123")

	e.restart()

	status, err := e.store.FileStatus(id, sessionA, 0)
	if err != nil {
		t.Fatal(err)
	}
	if status.Offset != 4 {
		t.Errorf("offset after restart: got %d", status.Offset)
	}
	e.put(id, 0, 4, "4567")
	r := e.put(id, 0, 8, "89")
	if r.MD5 != md5hex("0123456789") {
		t.Errorf("MD5: got %q", r.MD5)
	}
}

func TestPartFileLongerThanTheOffsetIsTruncated(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID
	e.put(id, 0, 0, "0123")
	// an earlier upload wrote data, but its state was not saved
	part, err := os.OpenFile(filepath.Join(e.dir, id, ".partial", "0.part"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.WriteString("garbage")
	part.Close()

	r := e.put(id, 0, 4, "4567")

	if got := e.readFile(id, "data.bin"); got != "01234567" {
		t.Errorf("content: got %q", got)
	}
	if r.MD5 != md5hex("01234567") {
		t.Errorf("MD5: got %q", r.MD5)
	}
}

func TestPartFileShorterThanTheOffsetStartsAgain(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID
	e.put(id, 0, 0, "0123")
	if err := os.Truncate(filepath.Join(e.dir, id, ".partial", "0.part"), 2); err != nil {
		t.Fatal(err)
	}

	_, err := e.store.WriteChunk(id, sessionA, 0, 4, strings.NewReader("4567"))
	assertOffsetError(t, err, 0)

	e.put(id, 0, 0, "0123")
	r := e.put(id, 0, 4, "4567")
	if r.MD5 != md5hex("01234567") {
		t.Errorf("MD5: got %q", r.MD5)
	}
}

func TestChunkRefusedWhenDiskIsFull(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID
	e.free = minFree - 1

	_, err := e.store.WriteChunk(id, sessionA, 0, 0, strings.NewReader("0123"))
	if !errors.Is(err, ErrNoSpace) {
		t.Errorf("got %v, want ErrNoSpace", err)
	}
}

func TestLastActivityIsSavedAtMostEvery10Seconds(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 100)).UploadID
	created := e.now

	e.now = created.Add(5 * time.Second)
	e.put(id, 0, 0, "0123")
	if got := e.meta(id).LastActivityAt; !got.Equal(created) {
		t.Errorf("after 5 s: got %v, want %v", got, created)
	}

	e.now = created.Add(10 * time.Second)
	e.put(id, 0, 4, "4567")
	if got := e.meta(id).LastActivityAt; !got.Equal(e.now) {
		t.Errorf("after 10 s: got %v, want %v", got, e.now)
	}
}

// Sessions

func TestOtherSessionsCannotSeeTheSet(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID

	if _, err := e.store.WriteChunk(id, sessionB, 0, 0, strings.NewReader("0123")); !errors.Is(err, ErrNotFound) {
		t.Errorf("WriteChunk: got %v", err)
	}
	if _, err := e.store.FileStatus(id, sessionB, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("FileStatus: got %v", err)
	}
	if _, err := e.store.AddFiles(id, sessionB, e.meta(id).Form, []NewFile{file("b", 1)}); !errors.Is(err, ErrNotFound) {
		t.Errorf("AddFiles: got %v", err)
	}
}

func TestUnknownSetOrFile(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID

	for name, err := range map[string]error{
		"unknown set":          second(e.store.FileStatus("nope", sessionA, 0)),
		"unknown file":         second(e.store.FileStatus(id, sessionA, 1)),
		"negative file ID":     second(e.store.FileStatus(id, sessionA, -1)),
		"path as set":          second(e.store.FileStatus("../"+id, sessionA, 0)),
		"chunk to unknown set": second(e.store.WriteChunk("nope", sessionA, 0, 0, strings.NewReader("x"))),
		"chunk to unknown ID":  second(e.store.WriteChunk(id, sessionA, 5, 0, strings.NewReader("x"))),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: got %v, want ErrNotFound", name, err)
		}
	}
}

func second[T any](_ T, err error) error {
	return err
}

// Set lifecycle

func (e *env) state(id string) State {
	e.t.Helper()
	return e.store.sets[id].meta.State(e.now, time.Hour, 6*time.Hour)
}

func TestSetStates(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 4)).UploadID
	created := e.now

	if got := e.state(id); got != StateUploading {
		t.Errorf("after create: got %s", got)
	}
	e.now = created.Add(time.Minute)
	e.put(id, 0, 0, "0123")
	if got := e.state(id); got != StateOpen {
		t.Errorf("after complete: got %s", got)
	}
	e.now = created.Add(time.Minute + time.Hour - time.Second)
	if got := e.state(id); got != StateOpen {
		t.Errorf("just before 1 h: got %s", got)
	}
	e.now = created.Add(time.Minute + time.Hour)
	if got := e.state(id); got != StateClosed {
		t.Errorf("at 1 h: got %s", got)
	}
}

func TestIncompleteSetClosesAfter6Hours(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID
	e.put(id, 0, 0, "0123")
	created := e.now

	e.now = created.Add(6*time.Hour - time.Second)
	if got := e.state(id); got != StateUploading {
		t.Errorf("before 6 h: got %s", got)
	}
	e.now = created.Add(6 * time.Hour)
	if got := e.state(id); got != StateClosed {
		t.Errorf("at 6 h: got %s", got)
	}

	_, err := e.store.WriteChunk(id, sessionA, 0, 4, strings.NewReader("4567"))
	if !errors.Is(err, ErrClosed) {
		t.Errorf("chunk to a closed set: got %v, want ErrClosed", err)
	}
	if err := e.store.CloseIdleSets(); err != nil {
		t.Fatal(err)
	}
	if got := e.meta(id).Files[0].Status; got != StatusIncomplete {
		t.Errorf("file status: got %q, want incomplete", got)
	}
}

func TestIdleSetsAreClosedAtStartup(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID
	e.now = e.now.Add(7 * time.Hour)

	e.restart()

	if got := e.meta(id).Files[0].Status; got != StatusIncomplete {
		t.Errorf("file status: got %q, want incomplete", got)
	}
}

func TestStartupSkipsOtherFolders(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID
	for _, dir := range []string{".upload-only", "not-a-set", "broken"} {
		if err := os.Mkdir(filepath.Join(e.dir, dir), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(e.dir, "broken", "meta.json"), []byte("{"), 0o640); err != nil {
		t.Fatal(err)
	}

	e.restart()

	if _, err := e.store.FileStatus(id, sessionA, 0); err != nil {
		t.Errorf("the set is not found after restart: %v", err)
	}
}

// Adding files to a set

func TestAddFilesToOpenSet(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.txt", 2)).UploadID
	e.put(id, 0, 0, "01")
	e.now = e.now.Add(30 * time.Minute)

	upload, err := e.store.AddFiles(id, sessionA, e.meta(id).Form, []NewFile{file("a.txt", 3), file("b.txt", 3)})
	if err != nil {
		t.Fatal(err)
	}

	want := []FileUpload{{ID: 1, Name: "a (1).txt"}, {ID: 2, Name: "b.txt"}}
	if upload.UploadID != id || !equalFiles(upload.Files, want) {
		t.Errorf("got %+v, want files %+v", upload, want)
	}
	m := e.meta(id)
	if len(m.Files) != 3 || !m.LastActivityAt.Equal(e.now) {
		t.Errorf("meta: got %d files, last activity %v", len(m.Files), m.LastActivityAt)
	}
	if got := e.state(id); got != StateUploading {
		t.Errorf("state: got %s", got)
	}
}

func TestAddFilesToClosedSet(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.txt", 2)).UploadID
	e.put(id, 0, 0, "01")
	e.now = e.now.Add(time.Hour)

	_, err := e.store.AddFiles(id, sessionA, e.meta(id).Form, []NewFile{file("b.txt", 3)})
	if !errors.Is(err, ErrClosed) {
		t.Errorf("got %v, want ErrClosed", err)
	}
}

func TestAddFilesWithChangedForm(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.txt", 2)).UploadID

	_, err := e.store.AddFiles(id, sessionA, map[string]string{"name": "y", "comments": ""}, []NewFile{file("b.txt", 3)})
	if !errors.Is(err, ErrClosed) {
		t.Errorf("got %v, want ErrClosed", err)
	}
}

func TestAddFilesRefusesWhenDiskIsFull(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.txt", 2)).UploadID
	e.free = minFree + 2

	_, err := e.store.AddFiles(id, sessionA, e.meta(id).Form, []NewFile{file("b.txt", 3)})
	if !errors.Is(err, ErrNoSpace) {
		t.Errorf("got %v, want ErrNoSpace", err)
	}
	if got := len(e.meta(id).Files); got != 1 {
		t.Errorf("files in meta: got %d, want 1", got)
	}
}

func TestAddFilesRefusesTooManyFiles(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.txt", 2), file("b.txt", 2), file("c.txt", 2)).UploadID
	if err := e.store.CancelFile(id, sessionA, 2); err != nil {
		t.Fatal(err)
	}
	newFiles := func(n int) []NewFile {
		files := make([]NewFile, n)
		for i := range files {
			files[i] = file("new.txt", 1)
		}
		return files
	}

	// cancelled files count too
	_, err := e.store.AddFiles(id, sessionA, e.meta(id).Form, newFiles(maxFiles-3+1))
	var tooMany *TooManyFilesError
	if !errors.As(err, &tooMany) {
		t.Errorf("got %v, want TooManyFilesError", err)
	}
	if got := len(e.meta(id).Files); got != 3 {
		t.Errorf("files in meta: got %d, want 3", got)
	}

	// a resumed file is not a new file
	_, err = e.store.AddFiles(id, sessionA, e.meta(id).Form, append(newFiles(maxFiles-3), file("a.txt", 2)))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(e.meta(id).Files); got != maxFiles {
		t.Errorf("files in meta: got %d, want %d", got, maxFiles)
	}
}

func TestAddFilesResumesMatchingIncompleteFile(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("video.mp4", 10), file("other.mp4", 4)).UploadID
	e.put(id, 0, 0, "0123")

	// after a page reload, the user selects the same files again
	changed := file("video.mp4", 10)
	changed.LastModified = lastModified.Add(time.Second)
	upload, err := e.store.AddFiles(id, sessionA, e.meta(id).Form,
		[]NewFile{file("video.mp4", 10), file("video.mp4", 10), changed})
	if err != nil {
		t.Fatal(err)
	}

	want := []FileUpload{
		{ID: 0, Name: "video.mp4", Offset: 4}, // resumed
		{ID: 2, Name: "video (1).mp4"},        // the incomplete file was resumed already
		{ID: 3, Name: "video (2).mp4"},        // a different lastModified is a different file
	}
	if !equalFiles(upload.Files, want) {
		t.Errorf("got  %+v\nwant %+v", upload.Files, want)
	}
	r := e.put(id, 0, 4, "4567")
	if r.Offset != 8 {
		t.Errorf("continued upload: got %+v", r)
	}
}

// Cancelling files

func TestCancelFile(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 8), file("b.bin", 4)).UploadID
	e.put(id, 0, 0, "0123")
	e.put(id, 1, 0, "0123")
	e.now = e.now.Add(time.Minute)

	if err := e.store.CancelFile(id, sessionA, 0); err != nil {
		t.Fatal(err)
	}

	m := e.meta(id)
	if m.Files[0].Status != StatusCancelled {
		t.Errorf("status: got %q", m.Files[0].Status)
	}
	if !m.LastActivityAt.Equal(e.now) {
		t.Errorf("last activity: got %v", m.LastActivityAt)
	}
	if _, err := os.Stat(filepath.Join(e.dir, id, ".partial")); !os.IsNotExist(err) {
		t.Errorf("the partial data was not deleted: %v", err)
	}
	if got := e.state(id); got != StateOpen {
		t.Errorf("a cancelled file must not keep the set uploading: got %s", got)
	}
	if err := e.store.CancelFile(id, sessionA, 0); err != nil {
		t.Errorf("cancelling again: %v", err)
	}
	if _, err := e.store.WriteChunk(id, sessionA, 0, 0, strings.NewReader("0123")); !errors.Is(err, ErrCancelled) {
		t.Errorf("chunk to a cancelled file: got %v, want ErrCancelled", err)
	}
}

func TestCancelFileErrors(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 4), file("b.bin", 8)).UploadID
	e.put(id, 0, 0, "0123")

	if err := e.store.CancelFile(id, sessionA, 0); !errors.Is(err, ErrComplete) {
		t.Errorf("complete file: got %v, want ErrComplete", err)
	}
	if err := e.store.CancelFile(id, sessionB, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("other session: got %v, want ErrNotFound", err)
	}
	if err := e.store.CancelFile(id, sessionA, 9); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown file: got %v, want ErrNotFound", err)
	}

	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		_, _ = e.store.WriteChunk(id, sessionA, 1, 0, pr)
		close(done)
	}()
	_, _ = pw.Write([]byte("01"))
	if err := e.store.CancelFile(id, sessionA, 1); !errors.Is(err, ErrBusy) {
		t.Errorf("upload in progress: got %v, want ErrBusy", err)
	}
	pw.CloseWithError(errors.New("aborted"))
	<-done
	if err := e.store.CancelFile(id, sessionA, 1); err != nil {
		t.Errorf("after the upload stopped: %v", err)
	}
}

func TestCancelledFileIsNotResumed(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 8)).UploadID
	if err := e.store.CancelFile(id, sessionA, 0); err != nil {
		t.Fatal(err)
	}

	upload, err := e.store.AddFiles(id, sessionA, e.meta(id).Form, []NewFile{file("a.bin", 8)})
	if err != nil {
		t.Fatal(err)
	}
	if want := []FileUpload{{ID: 1, Name: "a (1).bin"}}; !equalFiles(upload.Files, want) {
		t.Errorf("got %+v, want %+v", upload.Files, want)
	}
}

func TestCancelIncompleteFileOfClosedSet(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 8)).UploadID
	e.put(id, 0, 0, "0123")
	e.now = e.now.Add(7 * time.Hour)
	if err := e.store.CloseIdleSets(); err != nil {
		t.Fatal(err)
	}

	if err := e.store.CancelFile(id, sessionA, 0); err != nil {
		t.Fatal(err)
	}
	if got := e.meta(id).Files[0].Status; got != StatusCancelled {
		t.Errorf("status: got %q", got)
	}
}

// Listing the sets

func TestSets(t *testing.T) {
	e := newEnv(t)
	first := e.create("x", file("a.bin", 4)).UploadID
	e.put(first, 0, 0, "0123")
	e.now = e.now.Add(time.Minute)
	second := e.create("y", file("b.bin", 8), file("c.bin", 4)).UploadID
	e.put(second, 0, 0, "0123")
	if _, err := e.store.CreateSet(CreateRequest{Page: "other", Files: []NewFile{file("d", 1)}, Client: Client{SessionHash: sessionA}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.CreateSet(CreateRequest{Page: "me", Files: []NewFile{file("e", 1)}, Client: Client{SessionHash: sessionB}}); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Minute)

	sets := e.store.Sets(sessionA, "me")

	if len(sets) != 2 || sets[0].UploadID != second || sets[1].UploadID != first {
		t.Fatalf("got %+v, want the sets %s and %s of this session and page, newest first", sets, second, first)
	}
	s := sets[0]
	if s.State != StateUploading || s.Form["name"] != "y" || !s.ClosesAt.Equal(e.now.Add(-time.Minute).Add(6*time.Hour)) {
		t.Errorf("set: got state %s, form %v, closes at %v", s.State, s.Form, s.ClosesAt)
	}
	want := []FileInfo{
		{ID: 0, OriginalName: "b.bin", Name: "b.bin", Size: 8, LastModified: lastModified, Status: StatusUploading, Offset: 4},
		{ID: 1, OriginalName: "c.bin", Name: "c.bin", Size: 4, LastModified: lastModified, Status: StatusUploading},
	}
	if len(s.Files) != len(want) {
		t.Fatalf("files: got %+v", s.Files)
	}
	for i := range want {
		got := s.Files[i]
		if got.ID != want[i].ID || got.Name != want[i].Name || got.OriginalName != want[i].OriginalName ||
			got.Size != want[i].Size || !got.LastModified.Equal(want[i].LastModified) || got.Status != want[i].Status ||
			got.Offset != want[i].Offset || got.MD5 != want[i].MD5 {
			t.Errorf("file %d\ngot  %+v\nwant %+v", i, got, want[i])
		}
	}
	old := sets[1]
	if old.State != StateOpen || !old.ClosesAt.Equal(e.now.Add(-2*time.Minute).Add(time.Hour)) {
		t.Errorf("old set: got state %s, closes at %v", old.State, old.ClosesAt)
	}
	if f := old.Files[0]; f.Status != StatusComplete || f.MD5 != md5hex("0123") || f.Offset != 4 {
		t.Errorf("complete file: got %+v", f)
	}
}

func TestSetsShowsIncompleteFilesOfClosedSetsBeforeCloseIdleSets(t *testing.T) {
	e := newEnv(t)
	e.create("x", file("a.bin", 8))
	e.now = e.now.Add(6 * time.Hour)

	sets := e.store.Sets(sessionA, "me")

	if got := sets[0].Files[0].Status; got != StatusIncomplete {
		t.Errorf("got %q, want incomplete", got)
	}
}
