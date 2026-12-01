package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/luontola/upload-only/internal/proxy"
)

func TestSameOrigin(t *testing.T) {
	trusted, err := proxy.Parse("10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	h := sameOrigin(trusted, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))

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
	NewHandler(Options{Pages: testPages(t)}).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/me", nil))

	if rec.Code != http.StatusForbidden {
		t.Errorf("status: got %d, want 403", rec.Code)
	}
}
