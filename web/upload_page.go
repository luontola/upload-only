package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/a-h/templ"

	"github.com/luontola/upload-only/internal/config"
	"github.com/luontola/upload-only/internal/store"
)

// The upload page has one card for each upload set. The server renders the saved state of
// the sets. upload.js renders only what the server cannot know (the state of the uploads in
// this browser tab) and the values that change many times a second (progress, speed).
// Those elements have the hx-morph-skip attribute, so that a refresh of the card with
// htmx (outerMorph) does not reset them. See "Phase 4b" in docs/plan.md.

// uploadView is what the upload page shows.
type uploadView struct {
	Page  *config.Page
	State uploadState
	Sets  []setView
	// NewSet is the card for a new set, or nil when a set accepts more files.
	NewSet *newSetView
}

// uploadState is the data that upload.js reads from the page.
type uploadState struct {
	Page                string `json:"page"`
	OpenDurationMs      int64  `json:"openDurationMs"`
	IncompleteTimeoutMs int64  `json:"incompleteTimeoutMs"`
}

// setView is the card of an upload set.
type setView struct {
	Number   int
	UploadID string
	Badge    badgeView
	Values   []fieldValue
	Files    []fileView
	// Total is nil when the set has no files that are not cancelled.
	Total *totalView
	// AcceptsFiles is true when the set is not closed: then the card has a drop zone.
	AcceptsFiles bool
	HasComplete  bool
	// JSON is the state of the set for upload.js, or "" when the set is closed.
	JSON string
}

type badgeView struct {
	Text  string
	Class string
}

type fieldValue struct {
	Label string
	Value string
}

// File kinds: how a file card is rendered.
const (
	fileComplete  = "complete"
	fileCancelled = "cancelled"
	// fileIncomplete is a file that was not complete when the set closed.
	fileIncomplete = "incomplete"
	// fileLive is a file that is not complete in a set that is not closed. upload.js can
	// upload it, so its status, progress and size are rendered by upload.js.
	fileLive = "live"
)

type fileView struct {
	UploadID string
	ID       int
	Name     string
	Kind     string
	Status   string
	MD5      string
	Size     int64
	Offset   int64
	Percent  int64
	SizeText string
}

type totalView struct {
	UploadID string
	Count    int
	Complete bool
	Status   string
	Size     int64
	Offset   int64
	Percent  int64
	SizeText string
}

// newSetView is the card for a new set.
type newSetView struct {
	Number int
	Page   *config.Page
	// Form has the values of the newest set, so that they are easy to use again.
	Form map[string]string
}

// setJSON is the state of a set that is not closed, for upload.js.
type setJSON struct {
	UploadID   string            `json:"uploadId"`
	ChunkSize  int64             `json:"chunkSize"`
	Form       map[string]string `json:"form"`
	ClosesInMs int64             `json:"closesInMs"`
	Files      []setFileJSON     `json:"files"`
}

type setFileJSON struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Size         int64  `json:"size"`
	LastModified int64  `json:"lastModified"`
	Offset       int64  `json:"offset"`
	Status       string `json:"status"`
}

const (
	textAddAgain   = "Add this file again to continue the upload."
	textIncomplete = "Incomplete"
)

func newUploadView(opts Options, page *config.Page, sessionHash string) uploadView {
	st := opts.Store
	view := uploadView{
		Page: page,
		State: uploadState{
			Page:                page.Path,
			OpenDurationMs:      st.SetOpenDuration().Milliseconds(),
			IncompleteTimeoutMs: st.IncompleteSetTimeout().Milliseconds(),
		},
	}
	sets := oldestFirst(st.Sets(sessionHash, page.Path))
	acceptsFiles := false
	for i, set := range sets {
		sv := newSetCardView(opts, page, set, i+1)
		acceptsFiles = acceptsFiles || sv.AcceptsFiles
		view.Sets = append(view.Sets, sv)
	}
	if !acceptsFiles {
		view.NewSet = newNewSetView(page, sets, len(sets)+1)
	}
	return view
}

func oldestFirst(sets []store.SetInfo) []store.SetInfo {
	sets = slices.Clone(sets)
	slices.Reverse(sets)
	return sets
}

func newNewSetView(page *config.Page, sets []store.SetInfo, number int) *newSetView {
	form := map[string]string{}
	if len(sets) > 0 {
		form = sets[len(sets)-1].Form
	}
	return &newSetView{Number: number, Page: page, Form: form}
}

func newSetCardView(opts Options, page *config.Page, set store.SetInfo, number int) setView {
	closed := set.State == store.StateClosed
	sv := setView{
		Number:       number,
		UploadID:     set.UploadID,
		AcceptsFiles: !closed,
	}
	for _, field := range page.Fields {
		if value := set.Form[field.Name]; value != "" {
			sv.Values = append(sv.Values, fieldValue{Label: field.Label, Value: value})
		}
	}
	total := totalView{UploadID: set.UploadID, Complete: true}
	for _, f := range set.Files {
		fv := fileView{UploadID: set.UploadID, ID: f.ID, Name: f.Name, MD5: f.MD5, Size: f.Size, Offset: f.Offset}
		switch {
		case f.Status == store.StatusComplete:
			fv.Kind = fileComplete
			fv.Offset = f.Size
			fv.SizeText = formatBytes(f.Size)
			sv.HasComplete = true
		case f.Status == store.StatusCancelled:
			fv.Kind = fileCancelled
			fv.Status = "Cancelled"
			fv.SizeText = formatBytes(f.Size)
		case closed:
			fv.Kind = fileIncomplete
			fv.Status = textIncomplete
			fv.SizeText = formatBytesOf(f.Offset, f.Size)
		default:
			fv.Kind = fileLive
			fv.Status = textAddAgain
			fv.SizeText = formatBytesOf(f.Offset, f.Size)
		}
		fv.Percent = percent(fv.Offset, f.Size)
		sv.Files = append(sv.Files, fv)
		if fv.Kind != fileCancelled {
			total.Count++
			total.Size += f.Size
			total.Offset += fv.Offset
			total.Complete = total.Complete && fv.Kind == fileComplete
		}
	}
	switch {
	case total.Count == 0:
		sv.Badge = badgeView{Text: "Cancelled", Class: "incomplete"}
	case total.Complete:
		sv.Badge = badgeView{Text: "Complete", Class: "complete"}
	default:
		sv.Badge = badgeView{Text: textIncomplete, Class: "incomplete"}
	}
	if total.Count > 0 {
		total.Percent = percent(total.Offset, total.Size)
		if total.Complete {
			total.SizeText = formatBytes(total.Size)
		} else {
			total.Status = textIncomplete
			total.SizeText = formatBytesOf(total.Offset, total.Size)
		}
		sv.Total = &total
	}
	if !closed {
		sv.JSON = toJSON(newSetJSON(opts, set))
	}
	return sv
}

func newSetJSON(opts Options, set store.SetInfo) setJSON {
	sj := setJSON{
		UploadID:   set.UploadID,
		ChunkSize:  opts.Store.ChunkSize(),
		Form:       set.Form,
		ClosesInMs: set.ClosesIn.Milliseconds(),
		Files:      []setFileJSON{},
	}
	for _, f := range set.Files {
		sj.Files = append(sj.Files, setFileJSON{
			ID: f.ID, Name: f.OriginalName, Size: f.Size, LastModified: f.LastModified.UnixMilli(),
			Offset: f.Offset, Status: f.Status,
		})
	}
	return sj
}

func toJSON(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(data)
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

// setCardFragment returns the card of one upload set, for refreshing it with htmx.
func (opts Options) setCardFragment(w http.ResponseWriter, r *http.Request) {
	page, ok := opts.Pages.Page(r.PathValue("page"))
	if !ok {
		notFound(w, r)
		return
	}
	sets := oldestFirst(opts.Store.Sets(SessionHash(SessionID(r.Context())), page.Path))
	i := slices.IndexFunc(sets, func(s store.SetInfo) bool { return s.UploadID == r.PathValue("uploadID") })
	if i < 0 {
		notFound(w, r)
		return
	}
	templ.Handler(setCard(newSetCardView(opts, page, sets[i], i+1))).ServeHTTP(w, r)
}

// newSetFragment returns the card for a new set. The number query parameter is
// the number of the card on the page.
func (opts Options) newSetFragment(w http.ResponseWriter, r *http.Request) {
	page, ok := opts.Pages.Page(r.PathValue("page"))
	if !ok {
		notFound(w, r)
		return
	}
	number, err := strconv.Atoi(r.URL.Query().Get("number"))
	if err != nil || number < 1 {
		http.Error(w, "invalid number", http.StatusBadRequest)
		return
	}
	sets := oldestFirst(opts.Store.Sets(SessionHash(SessionID(r.Context())), page.Path))
	templ.Handler(newSetCard(*newNewSetView(page, sets, number))).ServeHTTP(w, r)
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

// percent is rounded down, so that 100% means complete. upload.js has the same function.
func percent(part, total int64) int64 {
	if total == 0 {
		return 100
	}
	return part * 100 / total
}
