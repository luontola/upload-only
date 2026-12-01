package web

import (
	"strconv"

	"github.com/luontola/upload-only/internal/config"
)

const githubURL = "https://github.com/luontola/upload-only"

// MaxFieldLength is the maximum number of characters in a form field.
const MaxFieldLength = 1000

var maxFieldLengthAttr = strconv.Itoa(MaxFieldLength)

func fieldID(f config.Field) string {
	return "field-" + f.Name
}

func fieldLabel(f config.Field) string {
	if f.Required {
		return f.Label
	}
	return f.Label + " (optional)"
}
