package web

import (
	"net/http"
	"strings"

	"github.com/luontola/upload-only/internal/proxy"
)

// sameOrigin rejects every request that can change state (all methods except GET and HEAD)
// unless its Origin header is the origin of this site. Browsers send Origin with such
// requests, also with same-origin fetch and XMLHttpRequest.
func sameOrigin(trusted proxy.Trusted, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			origin := r.Header.Get("Origin")
			if origin == "" || !strings.EqualFold(origin, trusted.Origin(r)) {
				http.Error(w, "Forbidden: the request is not from this site", http.StatusForbidden)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}
