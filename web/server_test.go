package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/luontola/upload-only/internal/config"
	"github.com/luontola/upload-only/internal/htmltest"
	"github.com/luontola/upload-only/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testPages(t *testing.T) *config.Pages {
	t.Helper()
	pages, err := config.ParsePages([]byte(`{"pages": [
		{"path": "me", "title": "Upload to Me", "fields": [
			{"name": "name", "label": "Your name", "type": "text", "required": true, "folderName": true},
			{"name": "comments", "label": "Comments", "type": "textarea"}]},
		{"path": "other", "title": "Upload <Other>"},
		{"path": "secret", "title": "Upload to Secret", "unlisted": true}]}`))
	require.NoError(t, err)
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
	require.NoError(t, err)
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

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"), "Cache-Control")
	assert.Contains(t, rec.Body.String(), AssetsPath()+"vendor/simple.css", "page does not link to the stylesheet")
}

func TestHomePageListsThePages(t *testing.T) {
	actual := htmltest.Visualize(get(t, "/").Body.String())

	expected := htmltest.NormalizeWhitespace("Upload Only " +
		"# Upload Only " +
		"Web app for uploading large files. There is no download. " +
		"## Upload pages " +
		"* Upload to Me " +
		"* Upload <Other> " +
		footer)
	assert.Equal(t, expected, actual)
}

func getHomePageWithoutListedPages(t *testing.T) string {
	t.Helper()
	pages, err := config.ParsePages([]byte(`{"pages": [{"path": "secret", "title": "Secret", "unlisted": true}]}`))
	require.NoError(t, err)
	opts := testOptions(t)
	opts.Pages = pages
	rec := httptest.NewRecorder()
	NewHandler(opts).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	return rec.Body.String()
}

func TestHomePageWithoutListedPages(t *testing.T) {
	actual := htmltest.Visualize(getHomePageWithoutListedPages(t))
	expected := htmltest.NormalizeWhitespace("Upload Only " +
		"# Upload Only " +
		"Web app for uploading large files. There is no download. " +
		footer)
	assert.Equal(t, expected, actual)
}

// The CSS selector main:empty hides the footer's border. It does not match if there is whitespace.
func TestEmptyMainHasNoWhitespace(t *testing.T) {
	assert.Contains(t, getHomePageWithoutListedPages(t), "<main></main>")
}

func TestUploadPage(t *testing.T) {
	rec := get(t, "/me")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"), "Cache-Control")
	actual := htmltest.Visualize(rec.Body.String())
	expected := htmltest.NormalizeWhitespace("Upload to Me " +
		"# Upload to Me " +
		"## Upload set 1 " +
		"New " +
		"Your name [] " +
		"Comments (optional) [] " +
		"Drop files here, or select them: Add files " +
		"Upload another set of files " +
		footer)
	assert.Equal(t, expected, actual)
}

func TestOnlyUnlistedPagesAreNotIndexed(t *testing.T) {
	const noindex = `<meta name="robots" content="noindex">`
	for path, expected := range map[string]bool{"/": false, "/me": false, "/secret": true} {
		assert.Equal(t, expected, strings.Contains(get(t, path).Body.String(), noindex), "%s: has noindex", path)
	}
}

func TestUploadPageFormControls(t *testing.T) {
	actual := formControls(t, get(t, "/me").Body.String())

	expected := []string{
		`<input type="text" name="name" maxlength="1000" required="" value="" data-1p-ignore="" data-lpignore="true" data-bwignore=""/>`,
		`<textarea name="comments" maxlength="1000" data-1p-ignore="" data-lpignore="true" data-bwignore=""></textarea>`,
		`<button type="submit" class="upload-button" disabled="">`,
		`<input type="file" multiple=""/>`,
		`<button type="button" id="add-set">`,
		`<button type="button" class="cancel">`, // in the template of a file card
	}
	assert.Equal(t, expected, actual)
}

// formControls returns the HTML of every form control in the page,
// without the content of fieldsets and buttons.
func formControls(t *testing.T, page string) []string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	require.NoError(t, err)
	var result []string
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "input", "textarea":
			var sb strings.Builder
			require.NoError(t, html.Render(&sb, n))
			result = append(result, sb.String())
		case "fieldset", "button":
			shallow := &html.Node{Type: n.Type, Data: n.Data, DataAtom: n.DataAtom, Attr: n.Attr}
			var sb strings.Builder
			require.NoError(t, html.Render(&sb, shallow))
			result = append(result, strings.TrimSuffix(sb.String(), "</"+n.Data+">"))
		}
	}
	return result
}

func TestUploadPageWithoutFields(t *testing.T) {
	rec := get(t, "/other")

	require.Equal(t, http.StatusOK, rec.Code)
	actual := htmltest.Visualize(rec.Body.String())
	expected := htmltest.NormalizeWhitespace("Upload <Other> " +
		"# Upload <Other> " +
		"## Upload set 1 " +
		"New " +
		"Drop files here, or select them: Add files " +
		"Upload another set of files " +
		footer)
	assert.Equal(t, expected, actual)
}

func TestUnknownPageIsNotFound(t *testing.T) {
	for _, path := range []string{"/nope", "/me/nope", "/assets/", "/api"} {
		t.Run(path, func(t *testing.T) {
			rec := get(t, path)

			assert.Equal(t, http.StatusNotFound, rec.Code)
			assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"), "Cache-Control")
			actual := htmltest.Visualize(rec.Body.String())
			expected := htmltest.NormalizeWhitespace("Page not found " +
				"# Page not found " +
				"There is no page at this address. Go to the front page. " +
				footer)
			assert.Equal(t, expected, actual)
		})
	}
}

func TestAssets(t *testing.T) {
	for _, file := range []string{"app.js", "vendor/htmx.esm.js", "vendor/simple.css"} {
		t.Run(file, func(t *testing.T) {
			rec := get(t, AssetsPath()+file)

			require.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, rec.Header().Get("Cache-Control"), "immutable", "Cache-Control")
		})
	}
}

func TestAssetsWithOldPrefixAreNotFound(t *testing.T) {
	rec := get(t, "/assets/0000000000000000/app.js")

	assert.Equal(t, http.StatusNotFound, rec.Code)
}
