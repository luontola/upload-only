package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/luontola/upload-only/internal/config"
	"github.com/luontola/upload-only/internal/store"
)

const (
	maxJSONBytes = 1 << 20
	// maxHeaderChars limits the client information that is saved in meta.json.
	maxHeaderChars = 1000
)

type api struct {
	opts Options
}

func (a *api) routes(mux *http.ServeMux) {
	handle := func(pattern string, h func(http.ResponseWriter, *http.Request, string)) {
		mux.Handle(pattern, noCache(a.requireSession(h)))
	}
	handle("POST /api/sets", a.createSet)
	handle("POST /api/sets/{uploadId}/files", a.addFiles)
	handle("PUT /api/sets/{uploadId}/files/{id}", a.putChunk)
	handle("GET /api/sets/{uploadId}/files/{id}", a.fileStatus)
	handle("DELETE /api/sets/{uploadId}/files/{id}", a.cancelFile)
}

// requireSession gives the handler the session hash. The API does not make new sessions:
// the session cookie comes from the upload page.
func (a *api) requireSession(h func(http.ResponseWriter, *http.Request, string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := sessionFromCookie(r)
		if !ok {
			writeError(w, http.StatusForbidden, "no session", "Your session has ended. Reload the page.")
			return
		}
		h(w, r, SessionHash(id))
	})
}

type fileJSON struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	// LastModified is File.lastModified in JavaScript: milliseconds since the Unix epoch.
	LastModified int64 `json:"lastModified"`
}

func toNewFiles(files []fileJSON) []store.NewFile {
	result := make([]store.NewFile, len(files))
	for i, f := range files {
		result[i] = store.NewFile{Name: f.Name, Size: f.Size, LastModified: time.UnixMilli(f.LastModified)}
	}
	return result
}

type createSetRequest struct {
	Page  string            `json:"page"`
	Form  map[string]string `json:"form"`
	Files []fileJSON        `json:"files"`
}

func (a *api) createSet(w http.ResponseWriter, r *http.Request, sessionHash string) {
	var req createSetRequest
	if !a.readJSON(w, r, &req) {
		return
	}
	page, ok := a.opts.Pages.Page(req.Page)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid", fmt.Sprintf("Unknown page %q.", req.Page))
		return
	}
	form, err := validateForm(page, req.Form)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	upload, err := a.opts.Store.CreateSet(store.CreateRequest{
		Page:       page.Path,
		Form:       form,
		FolderName: folderName(page, form),
		Files:      toNewFiles(req.Files),
		Client: store.Client{
			IP:             a.opts.TrustedProxies.ClientIP(r),
			UserAgent:      truncate(r.UserAgent(), maxHeaderChars),
			AcceptLanguage: truncate(r.Header.Get("Accept-Language"), maxHeaderChars),
			SessionHash:    sessionHash,
		},
	})
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, upload)
}

type addFilesRequest struct {
	Form  map[string]string `json:"form"`
	Files []fileJSON        `json:"files"`
}

func (a *api) addFiles(w http.ResponseWriter, r *http.Request, sessionHash string) {
	var req addFilesRequest
	if !a.readJSON(w, r, &req) {
		return
	}
	upload, err := a.opts.Store.AddFiles(r.PathValue("uploadId"), sessionHash, req.Form, toNewFiles(req.Files))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, upload)
}

func (a *api) putChunk(w http.ResponseWriter, r *http.Request, sessionHash string) {
	fileID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, store.ErrNotFound)
		return
	}
	offset, err := strconv.ParseInt(r.Header.Get("Upload-Offset"), 10, 64)
	if err != nil || offset < 0 {
		writeError(w, http.StatusBadRequest, "invalid", "The Upload-Offset header is missing or invalid.")
		return
	}
	chunkSize := a.opts.Store.ChunkSize()
	if r.ContentLength > chunkSize {
		writeError(w, http.StatusRequestEntityTooLarge, "too large",
			fmt.Sprintf("A chunk can be at most %d bytes.", chunkSize))
		return
	}
	body := a.withReadTimeout(w, http.MaxBytesReader(w, r.Body, chunkSize))

	result, err := a.opts.Store.WriteChunk(r.PathValue("uploadId"), sessionHash, fileID, offset, body)
	var maxBytesErr *http.MaxBytesError
	switch {
	case errors.As(err, &maxBytesErr):
		writeError(w, http.StatusRequestEntityTooLarge, "too large",
			fmt.Sprintf("A chunk can be at most %d bytes.", chunkSize))
	case err != nil && result != nil:
		// Reading the body failed, e.g. the client disconnected. The data before it is saved.
		writeError(w, http.StatusBadRequest, "incomplete chunk", "The upload was interrupted.")
	case err != nil:
		writeStoreError(w, err)
	default:
		writeJSON(w, http.StatusOK, result)
	}
}

func (a *api) fileStatus(w http.ResponseWriter, r *http.Request, sessionHash string) {
	fileID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, store.ErrNotFound)
		return
	}
	status, err := a.opts.Store.FileStatus(r.PathValue("uploadId"), sessionHash, fileID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (a *api) cancelFile(w http.ResponseWriter, r *http.Request, sessionHash string) {
	fileID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, store.ErrNotFound)
		return
	}
	if err := a.opts.Store.CancelFile(r.PathValue("uploadId"), sessionHash, fileID); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// validateForm checks the form values against the page's fields. The result has a value
// for every field of the page, so that two forms can be compared.
func validateForm(page *config.Page, form map[string]string) (map[string]string, error) {
	result := map[string]string{}
	for _, field := range page.Fields {
		value := form[field.Name]
		// HTML maxlength counts UTF-16 code units, so count them in the same way.
		if len(utf16.Encode([]rune(value))) > MaxFieldLength {
			return nil, fmt.Errorf("%q can be at most %d characters.", field.Label, MaxFieldLength)
		}
		if field.Required && strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("%q is required.", field.Label)
		}
		result[field.Name] = value
	}
	for name := range form {
		if _, ok := result[name]; !ok {
			return nil, fmt.Errorf("Unknown form field %q.", name)
		}
	}
	return result, nil
}

func folderName(page *config.Page, form map[string]string) string {
	for _, field := range page.Fields {
		if field.FolderName {
			return form[field.Name]
		}
	}
	return ""
}

func truncate(s string, maxChars int) string {
	for i := range s {
		if maxChars == 0 {
			return s[:i]
		}
		maxChars--
	}
	return s
}

// withReadTimeout makes each read of the body fail if no data arrives within BodyReadTimeout.
// The server has no global ReadTimeout, because a chunk can take long on a slow network,
// but a client that stops sending must not keep the file busy.
func (a *api) withReadTimeout(w http.ResponseWriter, body io.Reader) io.Reader {
	return &deadlineReader{r: body, rc: http.NewResponseController(w), timeout: a.opts.BodyReadTimeout}
}

type deadlineReader struct {
	r       io.Reader
	rc      *http.ResponseController
	timeout time.Duration
}

func (d *deadlineReader) Read(p []byte) (int, error) {
	// fails with http.ErrNotSupported e.g. in httptest.ResponseRecorder, which is OK
	_ = d.rc.SetReadDeadline(time.Now().Add(d.timeout))
	return d.r.Read(p)
}

func (a *api) readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(a.withReadTimeout(w, http.MaxBytesReader(w, r.Body, maxJSONBytes)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid", "Invalid JSON: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("Writing the response failed: %v", err)
	}
}

type errorJSON struct {
	// Error is a code for the client code, e.g. "closed" or "offset".
	Error string `json:"error"`
	// Message is for the user.
	Message string `json:"message"`
	// Offset is the current offset of the file, for the "offset" error.
	Offset *int64 `json:"offset,omitempty"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorJSON{Error: code, Message: message})
}

func writeStoreError(w http.ResponseWriter, err error) {
	var offsetErr *store.OffsetError
	var tooManyErr *store.TooManyFilesError
	switch {
	case errors.As(err, &offsetErr):
		writeJSON(w, http.StatusConflict, errorJSON{Error: "offset", Message: err.Error(), Offset: &offsetErr.Offset})
	case errors.As(err, &tooManyErr):
		writeError(w, http.StatusBadRequest, "too many files", fmt.Sprintf(
			"An upload set can have at most %d files. Put the files into a zip file, and upload it.", tooManyErr.Max))
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found", "The upload set or file was not found.")
	case errors.Is(err, store.ErrClosed):
		writeError(w, http.StatusConflict, "closed", "The upload set is closed. Upload the files to a new set.")
	case errors.Is(err, store.ErrBusy):
		writeError(w, http.StatusConflict, "busy", "This file is being uploaded already.")
	case errors.Is(err, store.ErrCancelled):
		writeError(w, http.StatusConflict, "cancelled", "The upload of this file was cancelled.")
	case errors.Is(err, store.ErrComplete):
		writeError(w, http.StatusConflict, "complete", "The file is uploaded already.")
	case errors.Is(err, store.ErrNoSpace):
		writeError(w, http.StatusInsufficientStorage, "no space",
			"The server does not have enough free disk space for these files. Try again later, or contact the site owner.")
	case errors.Is(err, store.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "too large", "The data is larger than the file.")
	case errors.Is(err, store.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid", err.Error())
	default:
		log.Printf("Internal error: %v", err)
		writeError(w, http.StatusInternalServerError, "internal", "Internal server error.")
	}
}
