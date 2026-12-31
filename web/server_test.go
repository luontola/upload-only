package web

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/luontola/upload-only/internal/config"
	"github.com/luontola/upload-only/internal/htmltest"
	"github.com/luontola/upload-only/internal/store"
)

func testPages(t *testing.T) *config.Pages {
	t.Helper()
	pages, err := config.ParsePages([]byte(`{"pages": [
		{"path": "me", "title": "Upload to Me", "fields": [
			{"name": "name", "label": "Your name", "type": "text", "required": true, "folderName": true},
			{"name": "comments", "label": "Comments", "type": "textarea"}]},
		{"path": "other", "title": "Upload <Other>"},
		{"path": "secret", "title": "Upload to Secret", "unlisted": true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return pages
}

func testOptions(t *testing.T) Options {
	t.Helper()
	st, err := store.Open(store.Options{
		Dir:                  t.TempDir(),
		ChunkSize:            4,
		MaxFiles:             10,
		SetOpenDuration:      time.Hour,
		IncompleteSetTimeout: 6 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	return Options{Pages: testPages(t), Store: st}
}

func get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	NewHandler(testOptions(t)).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

const footer = "Powered by Upload Only"

func TestHomePage(t *testing.T) {
	rec := get(t, "/")

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control: got %q, want no-store", got)
	}
	if body := rec.Body.String(); !strings.Contains(body, AssetsPath()+"vendor/simple.css") {
		t.Errorf("page does not link to the stylesheet:\n%s", body)
	}
}

func TestHomePageListsThePages(t *testing.T) {
	got := htmltest.Visualize(get(t, "/").Body.String())

	want := htmltest.NormalizeWhitespace("Upload Only " +
		"# Upload Only " +
		"Web app for uploading large files. There is no download. " +
		"## Upload pages " +
		"* Upload to Me " +
		"* Upload <Other> " +
		footer)
	if got != want {
		t.Errorf("page content\ngot  %q\nwant %q", got, want)
	}
}

func getHomePageWithoutListedPages(t *testing.T) string {
	t.Helper()
	pages, err := config.ParsePages([]byte(`{"pages": [{"path": "secret", "title": "Secret", "unlisted": true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	opts := testOptions(t)
	opts.Pages = pages
	rec := httptest.NewRecorder()
	NewHandler(opts).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	return rec.Body.String()
}

func TestHomePageWithoutListedPages(t *testing.T) {
	got := htmltest.Visualize(getHomePageWithoutListedPages(t))
	want := htmltest.NormalizeWhitespace("Upload Only " +
		"# Upload Only " +
		"Web app for uploading large files. There is no download. " +
		footer)
	if got != want {
		t.Errorf("page content\ngot  %q\nwant %q", got, want)
	}
}

// The CSS selector main:empty hides the footer's border. It does not match if there is whitespace.
func TestEmptyMainHasNoWhitespace(t *testing.T) {
	if body := getHomePageWithoutListedPages(t); !strings.Contains(body, "<main></main>") {
		t.Errorf("main is not empty:\n%s", body)
	}
}

func TestUploadPage(t *testing.T) {
	rec := get(t, "/me")

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control: got %q, want no-store", got)
	}
	got := htmltest.Visualize(rec.Body.String())
	want := htmltest.NormalizeWhitespace("Upload to Me " +
		"# Upload to Me " +
		"## Upload set 1 " +
		"New " +
		"Your name [] " +
		"Comments (optional) [] " +
		"Drop files here, or select them: Add files " +
		"Upload another set of files " +
		footer)
	if got != want {
		t.Errorf("page content\ngot  %q\nwant %q", got, want)
	}
}

func TestOnlyUnlistedPagesAreNotIndexed(t *testing.T) {
	const noindex = `<meta name="robots" content="noindex">`
	for path, want := range map[string]bool{"/": false, "/me": false, "/secret": true} {
		if got := strings.Contains(get(t, path).Body.String(), noindex); got != want {
			t.Errorf("%s: has %s: got %v, want %v", path, noindex, got, want)
		}
	}
}

func TestUploadPageFormControls(t *testing.T) {
	got := formControls(t, get(t, "/me").Body.String())

	want := []string{
		`<input type="text" name="name" maxlength="1000" required="" value="" data-1p-ignore="" data-lpignore="true" data-bwignore=""/>`,
		`<textarea name="comments" maxlength="1000" data-1p-ignore="" data-lpignore="true" data-bwignore=""></textarea>`,
		`<button type="submit" class="upload-button" disabled="">`,
		`<input type="file" multiple=""/>`,
		`<button type="button" id="add-set">`,
		`<button type="button" class="cancel">`, // in the template of a file card
	}
	if !slices.Equal(got, want) {
		t.Errorf("form controls\ngot  %q\nwant %q", got, want)
	}
}

// formControls returns the HTML of every form control in the page,
// without the content of fieldsets and buttons.
func formControls(t *testing.T, page string) []string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	var result []string
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "input", "textarea":
			var sb strings.Builder
			if err := html.Render(&sb, n); err != nil {
				t.Fatal(err)
			}
			result = append(result, sb.String())
		case "fieldset", "button":
			shallow := &html.Node{Type: n.Type, Data: n.Data, DataAtom: n.DataAtom, Attr: n.Attr}
			var sb strings.Builder
			if err := html.Render(&sb, shallow); err != nil {
				t.Fatal(err)
			}
			result = append(result, strings.TrimSuffix(sb.String(), "</"+n.Data+">"))
		}
	}
	return result
}

func TestUploadPageWithoutFields(t *testing.T) {
	rec := get(t, "/other")

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}
	got := htmltest.Visualize(rec.Body.String())
	want := htmltest.NormalizeWhitespace("Upload <Other> " +
		"# Upload <Other> " +
		"## Upload set 1 " +
		"New " +
		"Drop files here, or select them: Add files " +
		"Upload another set of files " +
		footer)
	if got != want {
		t.Errorf("page content\ngot  %q\nwant %q", got, want)
	}
}

func TestUnknownPageIsNotFound(t *testing.T) {
	for _, path := range []string{"/nope", "/me/nope", "/assets/", "/api"} {
		t.Run(path, func(t *testing.T) {
			rec := get(t, path)

			if rec.Code != http.StatusNotFound {
				t.Errorf("status: got %d, want 404", rec.Code)
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control: got %q, want no-store", got)
			}
			got := htmltest.Visualize(rec.Body.String())
			want := htmltest.NormalizeWhitespace("Page not found " +
				"# Page not found " +
				"There is no page at this address. Go to the front page. " +
				footer)
			if got != want {
				t.Errorf("page content\ngot  %q\nwant %q", got, want)
			}
		})
	}
}

func TestAssets(t *testing.T) {
	for _, file := range []string{"app.js", "vendor/htmx.esm.js", "vendor/simple.css"} {
		t.Run(file, func(t *testing.T) {
			rec := get(t, AssetsPath()+file)

			if rec.Code != http.StatusOK {
				t.Fatalf("status: got %d, want 200", rec.Code)
			}
			if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
				t.Errorf("Cache-Control: got %q, want immutable", got)
			}
		})
	}
}

func TestAssetsWithOldPrefixAreNotFound(t *testing.T) {
	rec := get(t, "/assets/0000000000000000/app.js")

	if rec.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", rec.Code)
	}
}
