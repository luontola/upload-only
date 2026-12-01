package web

//go:generate go tool templ generate

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"sort"
	"strings"

	"github.com/a-h/templ"
)

//go:embed static
var staticFiles embed.FS

// assetsPath is the URL prefix of the static files. It contains a hash of their content,
// so browsers can cache them forever, and a new version gets a new URL.
var assetsPath = "/assets/" + contentHash(staticFiles) + "/"

func AssetsPath() string {
	return assetsPath
}

func NewHandler() http.Handler {
	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET "+assetsPath, immutable(http.StripPrefix(assetsPath, http.FileServerFS(static))))
	mux.Handle("GET /{$}", noCache(templ.Handler(HomePage())))
	return securityHeaders(mux)
}

func immutable(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		h.ServeHTTP(w, r)
	})
}

func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		h.ServeHTTP(w, r)
	})
}

func contentHash(fsys fs.FS) string {
	var paths []string
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		panic(err)
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, path := range paths {
		content, err := fs.ReadFile(fsys, path)
		if err != nil {
			panic(err)
		}
		h.Write([]byte(path))
		h.Write([]byte{0})
		h.Write(content)
		h.Write([]byte{0})
	}
	return strings.ToLower(hex.EncodeToString(h.Sum(nil))[:16])
}
