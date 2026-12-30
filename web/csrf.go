package web

import (
	"net/http"
	"strings"

	"github.com/luontola/upload-only/internal/proxy"
	"github.com/luontola/upload-only/internal/ratelog"
)

// maxLoggedOriginChars limits the client's header values in the log.
const maxLoggedOriginChars = 300

// sameOrigin rejects every request that can change state (all methods except GET and HEAD)
// unless its Origin header is the origin of this site. Browsers send Origin with such
// requests, also with same-origin fetch and XMLHttpRequest.
// It logs the rejected requests, because a wrong proxy configuration makes all uploads fail here.
func sameOrigin(trusted proxy.Trusted, logger *ratelog.Logger, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			origin := r.Header.Get("Origin")
			want := trusted.Origin(r)
			if origin == "" || !strings.EqualFold(origin, want) {
				logger.Printf("WARNING: request refused, Origin %q is not %q (if this is your site,"+
					" check the proxy's Host and X-Forwarded-Proto headers, and TRUSTED_PROXIES)",
					truncate(origin, maxLoggedOriginChars), truncate(want, maxLoggedOriginChars))
				http.Error(w, "Forbidden: the request is not from this site", http.StatusForbidden)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}
