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

func TestUploadPageWithOpenSet(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	a.put(id, "0", "0", "0123")
	a.now = a.now.Add(time.Minute)

	page := a.request("GET", "/me", "").body

	got := htmltest.Visualize(page)
	want := htmltest.NormalizeWhitespace("Upload to Me " +
		"# Upload to Me " +
		"Your name [John Doe] " +
		"Comments (optional) [Hi] " +
		"Drop files here, or select them: [files] " +
		"New upload " +
		"## Your uploads " +
		"Upload ID: " + id + " Copy upload ID " +
		"File Size Status MD5 " +
		"video.mp4 10 B Uploading (40%) " +
		"empty.txt 0 B Complete d41d8cd98f00b204e9800998ecf8427e " +
		"To check the MD5 of a file on your computer, use the command " +
		"md5sum FILE (Linux), md5 FILE (macOS) or certutil -hashfile FILE MD5 (Windows). " +
		footer)
	if got != want {
		t.Errorf("page content\ngot  %q\nwant %q", got, want)
	}

	controls := formControls(t, page)
	if controls[0] != `<fieldset id="form-fields" disabled="">` {
		t.Errorf("the form fields are not disabled: %q", controls[0])
	}
	if !slices.Contains(controls, `<button type="button" id="upload-button" disabled="" hidden="">`) {
		t.Errorf("the Upload button is not hidden: %q", controls)
	}

	gotJSON := uploadStateJSON(t, page)
	wantJSON := `{"page":"me","openDurationMs":3600000,"incompleteTimeoutMs":21600000,"set":{` +
		`"uploadId":"` + id + `","chunkSize":4,"form":{"comments":"Hi","name":"John Doe"},` +
		`"closesInMs":21540000,` +
		`"files":[{"id":0,"name":"video.mp4","size":10,"lastModified":1764590000000,"offset":4}]}}`
	if gotJSON != wantJSON {
		t.Errorf("upload state\ngot  %s\nwant %s", gotJSON, wantJSON)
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
		"Your name [John Doe] " +
		"Comments (optional) [Hi] " +
		"Drop files here, or select them: [files] " +
		"Upload " +
		"New upload " +
		"## Your uploads " +
		"Upload ID: " + id + " Copy upload ID " +
		"File Size Status MD5 " +
		"video.mp4 10 B Incomplete (40%) " +
		"empty.txt 0 B Complete d41d8cd98f00b204e9800998ecf8427e " +
		"To check the MD5 of a file on your computer, use the command " +
		"md5sum FILE (Linux), md5 FILE (macOS) or certutil -hashfile FILE MD5 (Windows). " +
		footer)
	if got != want {
		t.Errorf("page content\ngot  %q\nwant %q", got, want)
	}
	if controls := formControls(t, page); controls[0] != `<fieldset id="form-fields">` {
		t.Errorf("the form fields are disabled: %q", controls[0])
	}
	wantJSON := `{"page":"me","openDurationMs":3600000,"incompleteTimeoutMs":21600000,"set":null}`
	if gotJSON := uploadStateJSON(t, page); gotJSON != wantJSON {
		t.Errorf("upload state\ngot  %s\nwant %s", gotJSON, wantJSON)
	}
}

func TestYourUploadsFragment(t *testing.T) {
	a := newAPITest(t)
	first, _ := a.createSet(createBody)
	a.now = a.now.Add(time.Second)
	second, _ := a.createSet(`{"page": "me", "form": {"name": "Jane"}, "files": [{"name": "a.bin", "size": 1500000}]}`)
	a.request("DELETE", "/api/sets/"+first+"/files/0", "")

	resp := a.request("GET", "/me/sets", "")

	got := htmltest.Visualize(resp.body)
	want := htmltest.NormalizeWhitespace("## Your uploads " +
		"Upload ID: " + second + " Copy upload ID " +
		"File Size Status MD5 " +
		"a.bin 1.5 MB Uploading (0%) " +
		"Upload ID: " + first + " Copy upload ID " +
		"File Size Status MD5 " +
		"video.mp4 10 B Cancelled " +
		"empty.txt 0 B Complete d41d8cd98f00b204e9800998ecf8427e " +
		"To check the MD5 of a file on your computer, use the command " +
		"md5sum FILE (Linux), md5 FILE (macOS) or certutil -hashfile FILE MD5 (Windows).")
	if got != want {
		t.Errorf("fragment\ngot  %q\nwant %q", got, want)
	}
	if !strings.HasPrefix(resp.body, `<section id="your-uploads" hx-get="/me/sets" hx-trigger="uploads-changed from:body" hx-swap="outerHTML">`) {
		t.Errorf("htmx attributes: got %.150s", resp.body)
	}
	if !strings.Contains(resp.body, `<tr class="cancelled"><td>video.mp4</td>`) {
		t.Errorf("the cancelled file has no class: %s", resp.body)
	}
	if !strings.Contains(resp.body, `data-copy="Upload ID: `+first+`"`) {
		t.Errorf("no copy button for %s", first)
	}
}

func TestYourUploadsFragmentOfUnknownPage(t *testing.T) {
	a := newAPITest(t)
	if resp := a.request("GET", "/nope/sets", ""); resp.code != 404 {
		t.Errorf("got %d", resp.code)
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
