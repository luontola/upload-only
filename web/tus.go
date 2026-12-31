package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/luontola/upload-only/internal/store"
)

// The file endpoints follow tus 1.0 (https://tus.io/protocols/resumable-upload):
// the core protocol and the termination extension. The upload URLs come from the JSON API,
// so the creation extension is not used.
//
// Additions to tus: the Upload-MD5 response header has the MD5 of a complete file,
// and the error responses have a JSON body with an error code, as in the rest of the API.
const (
	tusVersion     = "1.0.0"
	tusExtensions  = "termination"
	tusContentType = "application/offset+octet-stream"
	headerMD5      = "Upload-MD5"
)

// tus checks the Tus-Resumable header and adds it to the response.
func tus(h func(http.ResponseWriter, *http.Request, string)) func(http.ResponseWriter, *http.Request, string) {
	return func(w http.ResponseWriter, r *http.Request, sessionHash string) {
		w.Header().Set("Tus-Resumable", tusVersion)
		if r.Header.Get("Tus-Resumable") != tusVersion {
			w.Header().Set("Tus-Version", tusVersion)
			writeError(w, http.StatusPreconditionFailed, "invalid",
				fmt.Sprintf("The Tus-Resumable header must be %q.", tusVersion))
			return
		}
		h(w, r, sessionHash)
	}
}

// tusOptions is the tus discovery request.
func tusOptions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Tus-Resumable", tusVersion)
	w.Header().Set("Tus-Version", tusVersion)
	w.Header().Set("Tus-Extension", tusExtensions)
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) patchFile(w http.ResponseWriter, r *http.Request, sessionHash string) {
	fileID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, store.ErrNotFound)
		return
	}
	if r.Header.Get("Content-Type") != tusContentType {
		writeError(w, http.StatusUnsupportedMediaType, "invalid",
			fmt.Sprintf("The Content-Type header must be %q.", tusContentType))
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
		w.Header().Set("Upload-Offset", strconv.FormatInt(result.Offset, 10))
		writeError(w, http.StatusBadRequest, "incomplete chunk", "The upload was interrupted.")
	case err != nil:
		writeStoreError(w, err)
	default:
		w.Header().Set("Upload-Offset", strconv.FormatInt(result.Offset, 10))
		if result.Complete {
			w.Header().Set(headerMD5, result.MD5)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// headFile tells the offset of the file. A HEAD response has no body,
// so the errors are only status codes: 404 for an unknown file, 410 for a cancelled file.
func (a *api) headFile(w http.ResponseWriter, r *http.Request, sessionHash string) {
	fileID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	status, err := a.opts.Store.FileStatus(r.PathValue("uploadId"), sessionHash, fileID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		w.WriteHeader(http.StatusNotFound)
	case errors.Is(err, store.ErrCancelled):
		w.WriteHeader(http.StatusGone)
	case err != nil:
		writeStoreError(w, err)
	default:
		w.Header().Set("Upload-Offset", strconv.FormatInt(status.Offset, 10))
		w.Header().Set("Upload-Length", strconv.FormatInt(status.Size, 10))
		if status.Complete {
			w.Header().Set(headerMD5, status.MD5)
		}
		w.WriteHeader(http.StatusOK)
	}
}
