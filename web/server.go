package web

//go:generate go tool templ generate

import (
	"cmp"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/luontola/upload-only/internal/config"
	"github.com/luontola/upload-only/internal/proxy"
	"github.com/luontola/upload-only/internal/ratelog"
	"github.com/luontola/upload-only/internal/store"
)

//go:embed static
var staticFiles embed.FS

// assetsPath is the URL prefix of the static files. It contains a hash of their content,
// so browsers can cache them forever, and a new version gets a new URL.
var assetsPath = "/assets/" + contentHash(staticFiles) + "/"

func AssetsPath() string {
	return assetsPath
}

// Options are the dependencies of the HTTP handler.
type Options struct {
	Pages          *config.Pages
	Store          *store.Store
	TrustedProxies proxy.Trusted
	// BodyReadTimeout is how long the server waits for more data of a request body,
	// e.g. a chunk from a client whose network went down. The default is 1 minute.
	BodyReadTimeout time.Duration
	// Logger is for the refused requests. The default is log.Default().
	Logger *log.Logger
}

func NewHandler(opts Options) http.Handler {
	opts.BodyReadTimeout = cmp.Or(opts.BodyReadTimeout, time.Minute)
	opts.Logger = cmp.Or(opts.Logger, log.Default())
	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET "+assetsPath, immutable(http.StripPrefix(assetsPath, http.FileServerFS(static))))
	page := func(h http.Handler) http.Handler {
		return noCache(withSession(opts.TrustedProxies, h))
	}
	mux.Handle("GET /{$}", page(templ.Handler(HomePage(opts.Pages.ListedPages()))))
	mux.Handle("GET /{page}", page(http.HandlerFunc(opts.uploadPage)))
	mux.Handle("GET /{page}/sets/{uploadID}", page(http.HandlerFunc(opts.setCardFragment)))
	mux.Handle("GET /{page}/new-set", page(http.HandlerFunc(opts.newSetFragment)))
	(&api{opts: opts}).routes(mux)
	mux.Handle("/", noCache(http.HandlerFunc(notFound)))
	return securityHeaders(sameOrigin(opts.TrustedProxies, ratelog.New(opts.Logger, time.Now), mux))
}

func notFound(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "not found", "There is no such API.")
		return
	}
	templ.Handler(NotFoundPage(), templ.WithStatus(http.StatusNotFound)).ServeHTTP(w, r)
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
