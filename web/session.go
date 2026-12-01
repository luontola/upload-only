package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"

	"github.com/luontola/upload-only/internal/proxy"
)

const sessionCookie = "upload_only_session"

var sessionEncoding = base64.RawURLEncoding.Strict()

type sessionKey struct{}

// withSession makes sure that the client has a session cookie, and puts the session ID
// in the request context. The cookie is a session cookie: it has no expiry time.
func withSession(trusted proxy.Trusted, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := sessionFromCookie(r)
		if !ok {
			id = newSessionID()
			http.SetCookie(w, &http.Cookie{
				Name:     sessionCookie,
				Value:    id,
				Path:     "/",
				HttpOnly: true,
				Secure:   trusted.IsHTTPS(r),
				SameSite: http.SameSiteLaxMode,
			})
		}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, id)))
	})
}

func sessionFromCookie(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return "", false
	}
	raw, err := sessionEncoding.DecodeString(cookie.Value)
	if err != nil || len(raw) != 16 {
		return "", false
	}
	return cookie.Value, true
}

func newSessionID() string {
	raw := make([]byte, 16) // 128 bits
	_, _ = rand.Read(raw)   // never returns an error
	return sessionEncoding.EncodeToString(raw)
}

// SessionID returns the session ID from the request context, or "" if there is none.
func SessionID(ctx context.Context) string {
	id, _ := ctx.Value(sessionKey{}).(string)
	return id
}

// SessionHash is the form of the session ID that is saved to disk. The raw ID is never saved.
func SessionHash(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}
