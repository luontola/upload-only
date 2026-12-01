package web

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/luontola/upload-only/internal/proxy"
)

// serveSession runs withSession and returns the response and the session ID that the handler saw.
func serveSession(t *testing.T, r *http.Request) (*httptest.ResponseRecorder, string) {
	t.Helper()
	trusted, err := proxy.Parse("10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	var seen string
	h := withSession(trusted, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = SessionID(r.Context())
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec, seen
}

func sessionCookieOf(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	return nil
}

func TestNewSession(t *testing.T) {
	rec, seen := serveSession(t, httptest.NewRequest(http.MethodGet, "/", nil))

	c := sessionCookieOf(t, rec)
	if c == nil {
		t.Fatal("no session cookie")
	}
	if len(c.Value) != 22 { // 16 bytes in base64url without padding
		t.Errorf("value: got %q, want 22 characters", c.Value)
	}
	if seen != c.Value {
		t.Errorf("session ID in context: got %q, want %q", seen, c.Value)
	}
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Secure {
		t.Errorf("cookie attributes: got %q", rec.Header().Get("Set-Cookie"))
	}
	if c.MaxAge != 7*24*60*60 {
		t.Errorf("Max-Age: got %d, want 7 days: %q", c.MaxAge, rec.Header().Get("Set-Cookie"))
	}
}

func TestNewSessionsAreDifferent(t *testing.T) {
	rec1, _ := serveSession(t, httptest.NewRequest(http.MethodGet, "/", nil))
	rec2, _ := serveSession(t, httptest.NewRequest(http.MethodGet, "/", nil))

	if sessionCookieOf(t, rec1).Value == sessionCookieOf(t, rec2).Value {
		t.Error("two new sessions have the same ID")
	}
}

func TestExistingSessionIsRenewed(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "AAECAwQFBgcICQoLDA0ODw"})

	rec, seen := serveSession(t, r)

	c := sessionCookieOf(t, rec)
	if c == nil || c.Value != "AAECAwQFBgcICQoLDA0ODw" || c.MaxAge != 7*24*60*60 {
		t.Errorf("the cookie was not renewed with the same ID: %q", rec.Header().Get("Set-Cookie"))
	}
	if seen != "AAECAwQFBgcICQoLDA0ODw" {
		t.Errorf("session ID in context: got %q", seen)
	}
}

func TestInvalidSessionCookieIsReplaced(t *testing.T) {
	for _, value := range []string{
		"",
		"short",
		"AAECAwQFBgcICQoLDA0ODwAA", // 18 bytes
		"AAECAwQFBgcICQoLDA0OD!",   // invalid character
		"AAECAwQFBgcICQoLDA0ODx",   // not canonical: the unused bits are not zero
		"AAECAwQFBgcICQoLDA0ODw==", // padding
	} {
		t.Run(value, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: value})

			rec, seen := serveSession(t, r)

			c := sessionCookieOf(t, rec)
			if c == nil {
				t.Fatal("no new cookie")
			}
			if c.Value == value || seen != c.Value {
				t.Errorf("got cookie %q and session ID %q", c.Value, seen)
			}
		})
	}
}

func TestSessionCookieIsSecureOverHTTPS(t *testing.T) {
	direct := httptest.NewRequest(http.MethodGet, "/", nil)
	direct.TLS = &tls.ConnectionState{}
	proxied := httptest.NewRequest(http.MethodGet, "/", nil)
	proxied.RemoteAddr = "10.0.0.1:1234"
	proxied.Header.Set("X-Forwarded-Proto", "https")
	forged := httptest.NewRequest(http.MethodGet, "/", nil)
	forged.RemoteAddr = "203.0.113.1:1234"
	forged.Header.Set("X-Forwarded-Proto", "https")

	for name, tt := range map[string]struct {
		r    *http.Request
		want bool
	}{
		"direct TLS":                  {direct, true},
		"trusted proxy with https":    {proxied, true},
		"untrusted client with https": {forged, false},
	} {
		t.Run(name, func(t *testing.T) {
			rec, _ := serveSession(t, tt.r)
			if got := sessionCookieOf(t, rec).Secure; got != tt.want {
				t.Errorf("Secure: got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPagesSetSessionCookie(t *testing.T) {
	for _, path := range []string{"/", "/me"} {
		t.Run(path, func(t *testing.T) {
			if sessionCookieOf(t, get(t, path)) == nil {
				t.Error("no session cookie")
			}
		})
	}
}

func TestAssetsDoNotSetSessionCookie(t *testing.T) {
	if c := sessionCookieOf(t, get(t, AssetsPath()+"app.js")); c != nil {
		t.Errorf("got a session cookie: %v", c)
	}
}

func TestSessionHash(t *testing.T) {
	want := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" // SHA-256 of "abc"
	if got := SessionHash("abc"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
