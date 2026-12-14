package web

import (
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/luontola/upload-only/internal/htmltest"
)

// uploadState returns the JSON that the page gives to upload.js.
func uploadStateJSON(t *testing.T, page string) string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && n.Data == "script" && slices.Contains(n.Attr, html.Attribute{Key: "id", Val: "upload-state"}) {
			return strings.TrimSpace(n.FirstChild.Data)
		}
	}
	t.Fatal("no upload-state script")
	return ""
}

// setJSON returns the data-set attribute of the set's card, and whether the card has it.
func setJSONOf(t *testing.T, page, uploadID string) (string, bool) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && slices.Contains(n.Attr, html.Attribute{Key: "data-upload-id", Val: uploadID}) {
			for _, a := range n.Attr {
				if a.Key == "data-set" {
					return a.Val, true
				}
			}
			return "", false
		}
	}
	t.Fatalf("no card for %s", uploadID)
	return "", false
}

func TestUploadPageWithOpenSet(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	a.put(id, "0", "0", "0123")
	a.now = a.now.Add(time.Minute)

	page := a.request("GET", "/me", "").body

	got := htmltest.Visualize(page)
	want := htmltest.NormalizeWhitespace("Upload to Me " +
		"# Upload to Me " +
		"## Upload set 1 " +
		"Incomplete " +
		"Upload ID: " + id + " Copy upload ID " +
		"Your name John Doe " +
		"Comments Hi " +
		"* video.mp4 40% Add this file again to continue the upload. Cancel 4 / 10 B " +
		"* empty.txt Complete MD5 d41d8cd98f00b204e9800998ecf8427e 0 B " +
		"Total: 2 files 40% Incomplete 4 / 10 B " +
		"Add more files to this set: Add files " +
		"To check the MD5 of a file on your computer, use the command " +
		"md5sum FILE (Linux), md5 FILE (macOS) or certutil -hashfile FILE MD5 (Windows). " +
		"Upload another set of files " +
		footer)
	if got != want {
		t.Errorf("page content\ngot  %q\nwant %q", got, want)
	}

	gotJSON, _ := setJSONOf(t, page, id)
	wantJSON := `{"uploadId":"` + id + `","chunkSize":4,"form":{"comments":"Hi","name":"John Doe"},` +
		`"closesInMs":21540000,"files":[` +
		`{"id":0,"name":"video.mp4","size":10,"lastModified":1764590000000,"offset":4,"status":"uploading"},` +
		`{"id":1,"name":"empty.txt","size":0,"lastModified":1764590000000,"offset":0,"status":"complete"}]}`
	if gotJSON != wantJSON {
		t.Errorf("set state\ngot  %s\nwant %s", gotJSON, wantJSON)
	}
	wantState := `{"page":"me","openDurationMs":3600000,"incompleteTimeoutMs":21600000}`
	if gotState := uploadStateJSON(t, page); gotState != wantState {
		t.Errorf("upload state\ngot  %s\nwant %s", gotState, wantState)
	}
}

// The elements that upload.js updates have hx-morph-skip, and ids that match only
// the same kind of element, so that a refresh with htmx morph keeps them.
func TestLiveElementsCanBeKeptByMorph(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)

	page := a.request("GET", "/me", "").body

	for _, want := range []string{
		`<article class="upload-set" id="set-` + id + `" data-upload-id="` + id + `" data-set=`,
		`<span class="badge incomplete" id="badge-` + id + `-incomplete" data-text="Incomplete" data-class="incomplete" hx-morph-skip>`,
		`<li class="file live" id="file-` + id + `-0" data-file-id="0">`,
		`<span class="file-progress" id="fp-` + id + `-0" hx-morph-skip>`,
		`<span class="status live" id="fs-` + id + `-0" hx-morph-skip>`,
		`<span class="rate" id="fr-` + id + `-0" hx-morph-skip>`,
		`<span class="size" id="fz-` + id + `-0" hx-morph-skip>`,
		`<li class="file complete" id="file-` + id + `-1" data-file-id="1">`,
		`<span class="file-progress" id="tp-` + id + `" hx-morph-skip>`,
		`<span class="status live" id="ts-` + id + `" data-text="Incomplete" hx-morph-skip>`,
		`<span class="rate" id="tr-` + id + `" hx-morph-skip>`,
		`<span class="size" id="tz-` + id + `" hx-morph-skip>`,
		`<div class="file-grid pending-files" id="pending-` + id + `" hx-morph-skip>`,
		`<span class="copy-status" id="copy-status-` + id + `" role="status" hx-morph-skip>`,
		`<p class="set-message" id="msg-` + id + `" role="status" hx-morph-skip hidden>`,
		`<p class="set-actions" id="actions-` + id + `" hx-morph-skip hidden>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not contain %s", want)
		}
	}
}

func TestUploadPageWithClosedSet(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	a.put(id, "0", "0", "0123")
	a.now = a.now.Add(6 * time.Hour)

	page := a.request("GET", "/me", "").body

	got := htmltest.Visualize(page)
	want := htmltest.NormalizeWhitespace("Upload to Me " +
		"# Upload to Me " +
		"## Upload set 1 " +
		"Incomplete " +
		"Upload ID: " + id + " Copy upload ID " +
		"Your name John Doe " +
		"Comments Hi " +
		"* video.mp4 40% Incomplete 4 / 10 B " +
		"* empty.txt Complete MD5 d41d8cd98f00b204e9800998ecf8427e 0 B " +
		"Total: 2 files 40% Incomplete 4 / 10 B " +
		"To check the MD5 of a file on your computer, use the command " +
		"md5sum FILE (Linux), md5 FILE (macOS) or certutil -hashfile FILE MD5 (Windows). " +
		"## Upload set 2 " +
		"New " +
		"Your name [John Doe] " +
		"Comments (optional) [Hi] " +
		"Drop files here, or select them: Add files " +
		"Upload another set of files " +
		footer)
	if got != want {
		t.Errorf("page content\ngot  %q\nwant %q", got, want)
	}
	if json, ok := setJSONOf(t, page, id); ok {
		t.Errorf("a closed set must have no state for upload.js: got %s", json)
	}
}

func TestSetCardFragment(t *testing.T) {
	a := newAPITest(t)
	first, _ := a.createSet(createBody)
	a.request("DELETE", "/api/sets/"+first+"/files/0", "")
	a.now = a.now.Add(time.Second)
	second, _ := a.createSet(`{"page": "me", "form": {"name": "Jane"}, "files": [{"name": "a.bin", "size": 1500000}]}`)

	resp := a.request("GET", "/me/sets/"+first, "")

	got := htmltest.Visualize(resp.body)
	want := htmltest.NormalizeWhitespace("## Upload set 1 " +
		"Complete " +
		"Upload ID: " + first + " Copy upload ID " +
		"Your name John Doe " +
		"Comments Hi " +
		"* video.mp4 0% Cancelled 10 B " +
		"* empty.txt Complete MD5 d41d8cd98f00b204e9800998ecf8427e 0 B " +
		"Total: 1 file Complete 0 B " +
		"Add more files to this set: Add files " +
		"To check the MD5 of a file on your computer, use the command " +
		"md5sum FILE (Linux), md5 FILE (macOS) or certutil -hashfile FILE MD5 (Windows).")
	if got != want {
		t.Errorf("first set\ngot  %q\nwant %q", got, want)
	}
	if !strings.Contains(resp.body, `<li class="file cancelled" id="file-`+first+`-0"`) {
		t.Errorf("the cancelled file has no class: %s", resp.body)
	}
	if !strings.Contains(resp.body, `data-copy="Upload ID: `+first+`"`) {
		t.Errorf("no copy button for %s", first)
	}

	resp = a.request("GET", "/me/sets/"+second, "")

	got = htmltest.Visualize(resp.body)
	want = htmltest.NormalizeWhitespace("## Upload set 2 " +
		"Incomplete " +
		"Upload ID: " + second + " Copy upload ID " +
		"Your name Jane " +
		"* a.bin 0% Add this file again to continue the upload. Cancel 0.0 / 1.5 MB " +
		"Total: 1 file 0% Incomplete 0.0 / 1.5 MB " +
		"Add more files to this set: Add files")
	if got != want {
		t.Errorf("second set\ngot  %q\nwant %q", got, want)
	}
}

func TestSetCardFragmentOfAnotherSession(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)

	resp := a.request("GET", "/me/sets/"+id, "", "Cookie: "+sessionCookie+"="+otherTestSession)

	if resp.code != 404 {
		t.Errorf("got %d", resp.code)
	}
}

func TestSetCardFragmentOfAnotherPage(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)

	if resp := a.request("GET", "/other/sets/"+id, ""); resp.code != 404 {
		t.Errorf("got %d", resp.code)
	}
}

func TestNewSetFragment(t *testing.T) {
	a := newAPITest(t)
	a.createSet(createBody)
	a.now = a.now.Add(time.Second)
	a.createSet(`{"page": "me", "form": {"name": "Jane"}, "files": [{"name": "a.bin", "size": 1500000}]}`)

	resp := a.request("GET", "/me/new-set?number=3", "")

	got := htmltest.Visualize(resp.body)
	want := htmltest.NormalizeWhitespace("## Upload set 3 " +
		"New " +
		"Your name [Jane] " +
		"Comments (optional) [] " +
		"Drop files here, or select them: Add files")
	if got != want {
		t.Errorf("new set\ngot  %q\nwant %q", got, want)
	}
	if !strings.Contains(resp.body, `<article class="upload-set new-set" id="new-set-3">`) {
		t.Errorf("card: got %.100s", resp.body)
	}
}

func TestNewSetFragmentWithoutSets(t *testing.T) {
	a := newAPITest(t)

	resp := a.request("GET", "/me/new-set?number=1", "")

	got := htmltest.Visualize(resp.body)
	want := htmltest.NormalizeWhitespace("## Upload set 1 " +
		"New " +
		"Your name [] " +
		"Comments (optional) [] " +
		"Drop files here, or select them: Add files")
	if got != want {
		t.Errorf("new set\ngot  %q\nwant %q", got, want)
	}
}

func TestNewSetFragmentWithInvalidNumber(t *testing.T) {
	a := newAPITest(t)
	for _, number := range []string{"", "0", "x"} {
		if resp := a.request("GET", "/me/new-set?number="+number, ""); resp.code != 400 {
			t.Errorf("number %q: got %d", number, resp.code)
		}
	}
}

func TestFragmentsOfUnknownPage(t *testing.T) {
	a := newAPITest(t)
	for _, path := range []string{"/nope/sets/x", "/nope/new-set?number=1"} {
		if resp := a.request("GET", path, ""); resp.code != 404 {
			t.Errorf("%s: got %d", path, resp.code)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0 B", 999: "999 B", 1000: "1.0 kB", 1500000: "1.5 MB", 999_949: "999.9 kB", 999_950: "1.0 MB",
		12_345_678_901: "12.3 GB", 5_000_000_000_000_000: "5000.0 TB",
	} {
		if got := formatBytes(n); got != want {
			t.Errorf("formatBytes(%d): got %q, want %q", n, got, want)
		}
	}
}

func TestFormatBytesOf(t *testing.T) {
	for _, tc := range []struct {
		part, size int64
		want       string
	}{
		{0, 0, "0 / 0 B"},
		{4, 10, "4 / 10 B"},
		{500, 1_500_000, "0.0 / 1.5 MB"},
		{1_500_000, 1_500_000, "1.5 / 1.5 MB"},
		{2_500_000_000, 4_000_000_000, "2.5 / 4.0 GB"},
		{999_000, 999_950, "1.0 / 1.0 MB"},
	} {
		if got := formatBytesOf(tc.part, tc.size); got != tc.want {
			t.Errorf("formatBytesOf(%d, %d): got %q, want %q", tc.part, tc.size, got, tc.want)
		}
	}
}
