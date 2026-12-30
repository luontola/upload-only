package notify

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/luontola/upload-only/internal/bytesize"
	"github.com/luontola/upload-only/internal/config"
	"github.com/luontola/upload-only/internal/store"
)

// summaryData is the content of the notification email.
type summaryData struct {
	Sets []store.SetInfo
	// Active is the number of sets that are uploading or open. They are in a later email.
	Active   int
	Pages    *config.Pages
	Location *time.Location
	Usage    store.Usage
	UsageErr error
	Free     int64
	FreeErr  error
}

func (d *summaryData) format() (subject, text string) {
	var inEmail int64
	for _, u := range d.Usage.Sets {
		if slices.ContainsFunc(d.Sets, func(s store.SetInfo) bool { return s.UploadID == u.UploadID }) {
			inEmail += u.Bytes
		}
	}
	count := plural(len(d.Sets), "new upload set", "new upload sets")
	subject = "Upload Only: " + count
	if d.UsageErr == nil {
		subject += ", " + bytesize.Format(inEmail)
	}

	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("Upload sets in this email: %d. They are closed: they accept no more files.", len(d.Sets))
	if d.Active > 0 {
		line("Still uploading or open: %s. They will be in a later email.", plural(d.Active, "upload set", "upload sets"))
	}
	line("")
	if d.FreeErr != nil {
		line("Free disk space: unknown (%v)", d.FreeErr)
	} else {
		line("Free disk space: %s", bytesize.Format(d.Free))
	}
	if d.UsageErr != nil {
		line("Disk usage: unknown (%v)", d.UsageErr)
	} else {
		line("All upload sets on disk: %s", bytesize.Format(d.Usage.Total))
		line("The upload sets in this email: %s", bytesize.Format(inEmail))
		line("")
		var partial []store.SetUsage
		for _, u := range d.Usage.Sets {
			if u.PartialBytes > 0 {
				partial = append(partial, u)
			}
		}
		if len(partial) == 0 {
			line("Incomplete data: none")
		} else {
			line("Incomplete data, in the .partial folder of the set. The app does not delete it.")
			for _, u := range partial {
				line("- %s: %s", u.UploadID, bytesize.Format(u.PartialBytes))
			}
		}
	}
	for _, s := range d.Sets {
		line("")
		line("")
		d.formatSet(&b, s)
	}
	return subject, b.String()
}

func (d *summaryData) formatSet(b *strings.Builder, s store.SetInfo) {
	line := func(format string, args ...any) { fmt.Fprintf(b, format+"\n", args...) }
	line("Upload ID: %s", s.UploadID)
	page, ok := d.Pages.Page(s.Page)
	if ok {
		line("Page: %s (/%s)", page.Title, s.Page)
	} else {
		line("Page: /%s", s.Page)
	}
	line("Created: %s", s.CreatedAt.In(d.Location).Format(time.DateTime))
	for _, f := range formFields(page, s.Form) {
		value := strings.TrimSpace(strings.ReplaceAll(f.value, "\r\n", "\n"))
		if value == "" {
			continue
		}
		if !strings.Contains(value, "\n") {
			line("%s: %s", f.label, value)
			continue
		}
		line("%s:", f.label)
		for l := range strings.Lines(value) {
			line("  %s", strings.TrimRight(l, "\n"))
		}
	}
	var size int64
	for _, f := range s.Files {
		size += f.Size
	}
	line("Files: %d, %s", len(s.Files), bytesize.Format(size))
	for _, f := range s.Files {
		line("- %s", f.Name)
		line("  %s", fileStatus(f))
		if f.OriginalName != f.Name {
			line("  Original name: %s", f.OriginalName)
		}
	}
}

func fileStatus(f store.FileInfo) string {
	switch f.Status {
	case store.StatusComplete:
		return fmt.Sprintf("%s, complete, MD5 %s", bytesize.Format(f.Size), f.MD5)
	case store.StatusCancelled:
		return fmt.Sprintf("%s, cancelled", bytesize.Format(f.Size))
	default:
		return fmt.Sprintf("%s uploaded, incomplete", bytesize.FormatOf(f.Offset, f.Size))
	}
}

type formField struct {
	label, value string
}

// formFields returns the form values in the order of the page's fields, with their labels.
// Values that the page does not have (e.g. the page config changed) come last, by name.
func formFields(page *config.Page, form map[string]string) []formField {
	var result []formField
	known := map[string]bool{}
	if page != nil {
		for _, f := range page.Fields {
			known[f.Name] = true
			if v, ok := form[f.Name]; ok {
				result = append(result, formField{f.Label, v})
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(form)) {
		if !known[name] {
			result = append(result, formField{name, form[name]})
		}
	}
	return result
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
