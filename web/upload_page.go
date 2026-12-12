package web

import (
	"fmt"
	"net/http"

	"github.com/a-h/templ"

	"github.com/luontola/upload-only/internal/config"
	"github.com/luontola/upload-only/internal/store"
)

// uploadView is what the upload page shows.
type uploadView struct {
	Page *config.Page
	// Form has the values of the newest set's form, so that they are easy to use again.
	Form map[string]string
	// InSet is true when the newest set accepts more files. Then the form is disabled,
	// and added files go to that set.
	InSet bool
	State uploadState
	Sets  []store.SetInfo
}

// uploadState is the data that upload.js reads from the page.
type uploadState struct {
	Page                string `json:"page"`
	OpenDurationMs      int64  `json:"openDurationMs"`
	IncompleteTimeoutMs int64  `json:"incompleteTimeoutMs"`
	// Set is the newest set, if it accepts more files.
	Set *currentSet `json:"set"`
}

type currentSet struct {
	UploadID   string            `json:"uploadId"`
	ChunkSize  int64             `json:"chunkSize"`
	Form       map[string]string `json:"form"`
	ClosesInMs int64             `json:"closesInMs"`
	// Files are the incomplete files, which the user can add again to continue the upload.
	Files []incompleteFile `json:"files"`
}

type incompleteFile struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Size         int64  `json:"size"`
	LastModified int64  `json:"lastModified"`
	Offset       int64  `json:"offset"`
}

func newUploadView(opts Options, page *config.Page, sessionHash string) uploadView {
	st := opts.Store
	view := uploadView{
		Page: page,
		Form: map[string]string{},
		State: uploadState{
			Page:                page.Path,
			OpenDurationMs:      st.SetOpenDuration().Milliseconds(),
			IncompleteTimeoutMs: st.IncompleteSetTimeout().Milliseconds(),
		},
		Sets: st.Sets(sessionHash, page.Path),
	}
	if len(view.Sets) == 0 {
		return view
	}
	newest := view.Sets[0]
	view.Form = newest.Form
	if newest.State == store.StateClosed {
		return view
	}
	view.InSet = true
	cs := &currentSet{
		UploadID:   newest.UploadID,
		ChunkSize:  st.ChunkSize(),
		Form:       newest.Form,
		ClosesInMs: newest.ClosesIn.Milliseconds(),
		Files:      []incompleteFile{},
	}
	for _, f := range newest.Files {
		if f.Status == store.StatusUploading {
			cs.Files = append(cs.Files, incompleteFile{
				ID: f.ID, Name: f.OriginalName, Size: f.Size, LastModified: f.LastModified.UnixMilli(), Offset: f.Offset,
			})
		}
	}
	view.State.Set = cs
	return view
}

func (opts Options) uploadPage(w http.ResponseWriter, r *http.Request) {
	page, ok := opts.Pages.Page(r.PathValue("page"))
	if !ok {
		notFound(w, r)
		return
	}
	view := newUploadView(opts, page, SessionHash(SessionID(r.Context())))
	templ.Handler(UploadPage(view)).ServeHTTP(w, r)
}

func (opts Options) yourUploadsFragment(w http.ResponseWriter, r *http.Request) {
	page, ok := opts.Pages.Page(r.PathValue("page"))
	if !ok {
		notFound(w, r)
		return
	}
	sets := opts.Store.Sets(SessionHash(SessionID(r.Context())), page.Path)
	templ.Handler(yourUploads(page.Path, sets)).ServeHTTP(w, r)
}

// formatBytes shows a size in SI units, e.g. "1.5 GB". upload.js has the same function.
func formatBytes(n int64) string {
	divisor, unit := byteUnit(n)
	return formatIn(n, divisor) + " " + unit
}

// formatBytesOf shows a part of a size, both in the unit of the size, e.g. "2.5 / 4.0 GB".
// upload.js has the same function.
func formatBytesOf(part, size int64) string {
	divisor, unit := byteUnit(size)
	return formatIn(part, divisor) + " / " + formatIn(size, divisor) + " " + unit
}

// byteUnit returns the SI unit for showing n bytes, and the number of bytes in that unit.
func byteUnit(n int64) (divisor float64, unit string) {
	if n < 1000 {
		return 1, "B"
	}
	f := float64(n)
	divisor = 1
	for _, unit := range []string{"kB", "MB", "GB", "TB"} {
		f /= 1000
		divisor *= 1000
		if f < 999.95 || unit == "TB" {
			return divisor, unit
		}
	}
	panic("unreachable")
}

func formatIn(n int64, divisor float64) string {
	if divisor == 1 {
		return fmt.Sprintf("%d", n)
	}
	return fmt.Sprintf("%.1f", float64(n)/divisor)
}

func fileStatusText(f store.FileInfo) string {
	switch f.Status {
	case store.StatusComplete:
		return "Complete"
	case store.StatusCancelled:
		return "Cancelled"
	case store.StatusIncomplete:
		return fmt.Sprintf("Incomplete (%d%%)", percent(f.Offset, f.Size))
	default:
		return fmt.Sprintf("Uploading (%d%%)", percent(f.Offset, f.Size))
	}
}

func percent(part, total int64) int64 {
	if total == 0 {
		return 100
	}
	return part * 100 / total
}
