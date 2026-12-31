package web

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/luontola/upload-only/internal/proxy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// serveSession runs withSession and returns the response and the session ID that the handler saw.
func serveSession(t *testing.T, r *http.Request) (*httptest.ResponseRecorder, string) {
	t.Helper()
	trusted, err := proxy.Parse("10.0.0.0/8")
	require.NoError(t, err)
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
	require.NotNil(t, c, "no session cookie")
	assert.Len(t, c.Value, 22) // 16 bytes in base64url without padding
	assert.Equal(t, c.Value, seen, "session ID in context")
	type attributes struct {
		HttpOnly bool
		SameSite http.SameSite
		Path     string
		Secure   bool
		MaxAge   int
	}
	assert.Equal(t, attributes{HttpOnly: true, SameSite: http.SameSiteLaxMode, Path: "/", Secure: false, MaxAge: 7 * 24 * 60 * 60},
		attributes{HttpOnly: c.HttpOnly, SameSite: c.SameSite, Path: c.Path, Secure: c.Secure, MaxAge: c.MaxAge},
		rec.Header().Get("Set-Cookie"))
}

func TestNewSessionsAreDifferent(t *testing.T) {
	rec1, _ := serveSession(t, httptest.NewRequest(http.MethodGet, "/", nil))
	rec2, _ := serveSession(t, httptest.NewRequest(http.MethodGet, "/", nil))

	assert.NotEqual(t, sessionCookieOf(t, rec1).Value, sessionCookieOf(t, rec2).Value, "two new sessions have the same ID")
}

func TestExistingSessionIsRenewed(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "AAECAwQFBgcICQoLDA0ODw"})

	rec, seen := serveSession(t, r)

	c := sessionCookieOf(t, rec)
	require.NotNil(t, c, "no session cookie")
	assert.Equal(t, "AAECAwQFBgcICQoLDA0ODw", c.Value)
	assert.Equal(t, 7*24*60*60, c.MaxAge, "Max-Age")
	assert.Equal(t, "AAECAwQFBgcICQoLDA0ODw", seen, "session ID in context")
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
			require.NotNil(t, c, "no new cookie")
			assert.NotEqual(t, value, c.Value)
			assert.Equal(t, c.Value, seen, "session ID in context")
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
		r        *http.Request
		expected bool
	}{
		"direct TLS":                  {direct, true},
		"trusted proxy with https":    {proxied, true},
		"untrusted client with https": {forged, false},
	} {
		t.Run(name, func(t *testing.T) {
			rec, _ := serveSession(t, tt.r)
			c := sessionCookieOf(t, rec)
			require.NotNil(t, c, "no session cookie")
			assert.Equal(t, tt.expected, c.Secure, "Secure")
		})
	}
}

func TestPagesSetSessionCookie(t *testing.T) {
	for _, path := range []string{"/", "/me"} {
		t.Run(path, func(t *testing.T) {
			assert.NotNil(t, sessionCookieOf(t, get(t, path)), "no session cookie")
		})
	}
}

func TestAssetsDoNotSetSessionCookie(t *testing.T) {
	assert.Nil(t, sessionCookieOf(t, get(t, AssetsPath()+"app.js")))
}

func TestSessionHash(t *testing.T) {
	assert.Equal(t, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", SessionHash("abc")) // SHA-256 of "abc"
}
