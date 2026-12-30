package web

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/luontola/upload-only/internal/proxy"
	"github.com/luontola/upload-only/internal/ratelog"
)

func TestSameOrigin(t *testing.T) {
	trusted, err := proxy.Parse("10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	h := sameOrigin(trusted, ratelog.New(log.New(io.Discard, "", 0), time.Now), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))

	tests := []struct {
		name, method, remoteAddr, proto, origin string
		want                                    int
	}{
		{"GET without Origin", "GET", "", "", "", 200},
		{"HEAD without Origin", "HEAD", "", "", "", 200},
		{"GET from another site", "GET", "", "", "https://evil.example", 200},
		{"POST from same origin", "POST", "", "", "http://example.com", 200},
		{"POST from same origin, upper case", "POST", "", "", "HTTP://EXAMPLE.COM", 200},
		{"PUT from same origin", "PUT", "", "", "http://example.com", 200},
		{"POST without Origin", "POST", "", "", "", 403},
		{"PUT without Origin", "PUT", "", "", "", 403},
		{"DELETE without Origin", "DELETE", "", "", "", 403},
		{"POST from another site", "POST", "", "", "https://evil.example", 403},
		{"POST from a subdomain", "POST", "", "", "http://sub.example.com", 403},
		{"POST from another port", "POST", "", "", "http://example.com:8080", 403},
		{"POST with null Origin", "POST", "", "", "null", 403},
		{"POST with https Origin to http", "POST", "", "", "https://example.com", 403},
		{"POST via HTTPS proxy", "POST", "10.0.0.1:1234", "https", "https://example.com", 200},
		{"POST via HTTPS proxy with http Origin", "POST", "10.0.0.1:1234", "https", "http://example.com", 403},
		{"POST with forged X-Forwarded-Proto", "POST", "203.0.113.1:1234", "https", "https://example.com", 403},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, "http://example.com/api/sets", nil)
			if tt.remoteAddr != "" {
				r.RemoteAddr = tt.remoteAddr
			}
			if tt.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tt.proto)
			}
			if tt.origin != "" {
				r.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, r)

			if rec.Code != tt.want {
				t.Errorf("status: got %d, want %d", rec.Code, tt.want)
			}
		})
	}
}

func TestHandlerChecksOrigin(t *testing.T) {
	rec := httptest.NewRecorder()
	NewHandler(testOptions(t)).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/me", nil))

	if rec.Code != http.StatusForbidden {
		t.Errorf("status: got %d, want 403", rec.Code)
	}
}

func TestForeignOriginIsLogged(t *testing.T) {
	post := func(origin string) string {
		var buf bytes.Buffer
		opts := testOptions(t)
		opts.Logger = log.New(&buf, "", 0)
		h := NewHandler(opts)
		for range 2 { // the second one is not logged, because it is too soon
			r := httptest.NewRequest(http.MethodPost, "http://app:8080/api/sets", nil)
			r.Header.Set("Origin", origin)
			h.ServeHTTP(httptest.NewRecorder(), r)
		}
		return buf.String()
	}
	line := func(quotedOrigin string) string {
		return `WARNING: request refused, Origin ` + quotedOrigin + ` is not "http://app:8080"` +
			` (if this is your site, check the proxy's Host and X-Forwarded-Proto headers, and TRUSTED_PROXIES)` + "\n"
	}
	tests := []struct{ name, origin, want string }{
		{"another origin", "https://upload.example.com", line(`"https://upload.example.com"`)},
		{"line break", "a\nb", line(`"a\nb"`)},
		{"very long", strings.Repeat("x", 5000), line(`"` + strings.Repeat("x", maxLoggedOriginChars) + `"`)},
		{"same origin", "http://app:8080", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := post(tt.origin); got != tt.want {
				t.Errorf("got:\n%swant:\n%s", got, tt.want)
			}
		})
	}
}
