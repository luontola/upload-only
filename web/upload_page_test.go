package web

import (
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/luontola/upload-only/internal/htmltest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// uploadState returns the JSON that the page gives to upload.js.
func uploadStateJSON(t *testing.T, page string) string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	require.NoError(t, err)
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && n.Data == "script" && slices.Contains(n.Attr, html.Attribute{Key: "id", Val: "upload-state"}) {
			return strings.TrimSpace(n.FirstChild.Data)
		}
	}
	require.FailNow(t, "no upload-state script")
	return ""
}

// setJSON returns the data-set attribute of the set's card, and whether the card has it.
func setJSONOf(t *testing.T, page, uploadID string) (string, bool) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	require.NoError(t, err)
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
	require.FailNow(t, "no card for "+uploadID)
	return "", false
}

func TestUploadPageWithOpenSet(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	a.patch(id, "0", "0", "0123")
	a.now = a.now.Add(time.Minute)

	page := a.request("GET", "/me", "").body

	actual := htmltest.Visualize(page)
	expected := htmltest.NormalizeWhitespace("Upload to Me " +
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
	assert.Equal(t, expected, actual)

	actualJSON, _ := setJSONOf(t, page, id)
	expectedJSON := `{"uploadId":"` + id + `","chunkSize":4,"form":{"comments":"Hi","name":"John Doe"},` +
		`"closesInMs":21540000,"files":[` +
		`{"id":0,"name":"video.mp4","size":10,"lastModified":1764590000000,"offset":4,"status":"uploading"},` +
		`{"id":1,"name":"empty.txt","size":0,"lastModified":1764590000000,"offset":0,"status":"complete"}]}`
	assert.Equal(t, expectedJSON, actualJSON, "set state")
	expectedState := `{"page":"me","openDurationMs":3600000,"incompleteTimeoutMs":21600000}`
	assert.Equal(t, expectedState, uploadStateJSON(t, page), "upload state")
}

// The elements that upload.js updates have hx-morph-skip, and ids that match only
// the same kind of element, so that a refresh with htmx morph keeps them.
func TestLiveElementsCanBeKeptByMorph(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)

	page := a.request("GET", "/me", "").body

	for _, expected := range []string{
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
		assert.Contains(t, page, expected)
	}
}

func TestUploadPageWithClosedSet(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	a.patch(id, "0", "0", "0123")
	a.now = a.now.Add(6 * time.Hour)

	page := a.request("GET", "/me", "").body

	actual := htmltest.Visualize(page)
	expected := htmltest.NormalizeWhitespace("Upload to Me " +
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
	assert.Equal(t, expected, actual)
	json, ok := setJSONOf(t, page, id)
	assert.False(t, ok, "a closed set must have no state for upload.js: actual %s", json)
}

func TestSetCardFragment(t *testing.T) {
	a := newAPITest(t)
	first, _ := a.createSet(createBody)
	a.request("DELETE", "/api/sets/"+first+"/files/0", "")
	a.now = a.now.Add(time.Second)
	second, _ := a.createSet(`{"page": "me", "form": {"name": "Jane"}, "files": [{"name": "a.bin", "size": 1500000}]}`)

	resp := a.request("GET", "/me/sets/"+first, "")

	actual := htmltest.Visualize(resp.body)
	expected := htmltest.NormalizeWhitespace("## Upload set 1 " +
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
	assert.Equal(t, expected, actual)
	assert.Contains(t, resp.body, `<li class="file cancelled" id="file-`+first+`-0"`, "the cancelled file has no class")
	assert.Contains(t, resp.body, `data-copy="Upload ID: `+first+`"`, "no copy button")

	resp = a.request("GET", "/me/sets/"+second, "")

	actual = htmltest.Visualize(resp.body)
	expected = htmltest.NormalizeWhitespace("## Upload set 2 " +
		"Incomplete " +
		"Upload ID: " + second + " Copy upload ID " +
		"Your name Jane " +
		"* a.bin 0% Add this file again to continue the upload. Cancel 0.0 / 1.5 MB " +
		"Total: 1 file 0% Incomplete 0.0 / 1.5 MB " +
		"Add more files to this set: Add files")
	assert.Equal(t, expected, actual)
}

func TestSetCardFragmentOfAnotherSession(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)

	resp := a.request("GET", "/me/sets/"+id, "", "Cookie: "+sessionCookie+"="+otherTestSession)

	assert.Equal(t, 404, resp.code)
}

func TestSetCardFragmentOfAnotherPage(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)

	assert.Equal(t, 404, a.request("GET", "/other/sets/"+id, "").code)
}

func TestNewSetFragment(t *testing.T) {
	a := newAPITest(t)
	a.createSet(createBody)
	a.now = a.now.Add(time.Second)
	a.createSet(`{"page": "me", "form": {"name": "Jane"}, "files": [{"name": "a.bin", "size": 1500000}]}`)

	resp := a.request("GET", "/me/new-set?number=3", "")

	actual := htmltest.Visualize(resp.body)
	expected := htmltest.NormalizeWhitespace("## Upload set 3 " +
		"New " +
		"Your name [Jane] " +
		"Comments (optional) [] " +
		"Drop files here, or select them: Add files")
	assert.Equal(t, expected, actual)
	assert.Contains(t, resp.body, `<article class="upload-set new-set" id="new-set-3">`)
}

func TestNewSetFragmentWithoutSets(t *testing.T) {
	a := newAPITest(t)

	resp := a.request("GET", "/me/new-set?number=1", "")

	actual := htmltest.Visualize(resp.body)
	expected := htmltest.NormalizeWhitespace("## Upload set 1 " +
		"New " +
		"Your name [] " +
		"Comments (optional) [] " +
		"Drop files here, or select them: Add files")
	assert.Equal(t, expected, actual)
}

func TestNewSetFragmentWithInvalidNumber(t *testing.T) {
	a := newAPITest(t)
	for _, number := range []string{"", "0", "x"} {
		assert.Equal(t, 400, a.request("GET", "/me/new-set?number="+number, "").code, "number %q", number)
	}
}

func TestFragmentsOfUnknownPage(t *testing.T) {
	a := newAPITest(t)
	for _, path := range []string{"/nope/sets/x", "/nope/new-set?number=1"} {
		assert.Equal(t, 404, a.request("GET", path, "").code, path)
	}
}
