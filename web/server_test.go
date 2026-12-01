package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	NewHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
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
