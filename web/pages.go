package web

import (
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/luontola/upload-only/internal/config"
)

const githubURL = "https://github.com/luontola/upload-only"

// MaxFieldLength is the maximum number of characters in a form field.
const MaxFieldLength = 1000

var maxFieldLengthAttr = strconv.Itoa(MaxFieldLength)

func fieldLabel(f config.Field) string {
	if f.Required {
		return f.Label
	}
	return f.Label + " (optional)"
}

// Element ids. The cards are refreshed with htmx (outerMorph), which matches the elements
// by their ids. The elements that upload.js updates (hx-morph-skip) have an id, so that
// morph keeps them only while the server renders the same kind of element.

func setElemID(uploadID string) string {
	return "set-" + uploadID
}

func fileElemID(uploadID string, fileID int) string {
	return "file-" + uploadID + "-" + strconv.Itoa(fileID)
}

func liveElemID(prefix string, f fileView) string {
	return prefix + "-" + f.UploadID + "-" + strconv.Itoa(f.ID)
}

// badgeElemID changes when the server's badge changes, so that morph replaces the badge
// that upload.js may have changed.
func badgeElemID(set setView) string {
	return "badge-" + set.UploadID + "-" + strings.ToLower(set.Badge.Text)
}

func setAttrs(set setView) templ.Attributes {
	if set.JSON == "" {
		return templ.Attributes{}
	}
	return templ.Attributes{"data-set": set.JSON}
}

func progressMax(size int64) string {
	return strconv.FormatInt(max(size, 1), 10)
}

func percentText(p int64) string {
	return strconv.FormatInt(p, 10) + "%"
}

func totalText(count int) string {
	if count == 1 {
		return "Total: 1 file"
	}
	return "Total: " + strconv.Itoa(count) + " files"
}
