package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/luontola/upload-only/internal/config"
)

func testPages(t *testing.T) *config.Pages {
	t.Helper()
	pages, err := config.ParsePages([]byte(`{"pages": [
		{"path": "me", "title": "Upload to Me", "fields": [
			{"name": "name", "label": "Your name", "type": "text", "required": true, "folderName": true},
			{"name": "comments", "label": "Comments", "type": "textarea"}]},
		{"path": "other", "title": "Upload <Other>"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return pages
}

func get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	NewHandler(Options{Pages: testPages(t)}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func assertContains(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("body does not contain %q:\n%s", w, body)
		}
	}
}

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
	body := get(t, "/").Body.String()

	assertContains(t, body,
		`<a href="https://github.com/luontola/upload-only">`,
		`<a href="/me">Upload to Me</a>`,
		`<a href="/other">Upload &lt;Other&gt;</a>`)
}

func TestUploadPage(t *testing.T) {
	rec := get(t, "/me")

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control: got %q, want no-store", got)
	}
	assertContains(t, rec.Body.String(),
		`<title>Upload to Me</title>`,
		`<label for="field-name">Your name</label>`,
		`<input type="text" id="field-name" name="name" maxlength="1000" required>`,
		`<textarea id="field-comments" name="comments" maxlength="1000"></textarea>`,
		`<label for="field-comments">Comments (optional)</label>`,
		`<input type="file" id="files" name="files" multiple>`,
		`Your uploads`)
}

func TestUploadPageWithoutFields(t *testing.T) {
	rec := get(t, "/other")

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}
	assertContains(t, rec.Body.String(), `<title>Upload &lt;Other&gt;</title>`)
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
			assertContains(t, rec.Body.String(), "Page not found")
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
