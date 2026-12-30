// Package names makes user-given names safe to use as file and folder names.
package names

import (
	"fmt"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// MaxBytes is the maximum length of a name in bytes of UTF-8.
const MaxBytes = 200

// maxExtBytes is the maximum length of a file extension, including the dot.
// A longer "extension", such as in "My file.final version", is part of the name.
const maxExtBytes = 16

// FileName sanitizes a file name. The result is never empty.
func FileName(s string) string {
	s = sanitize(s)
	if s == "" {
		return "file"
	}
	s = avoidReservedName(s)
	base, ext := splitExt(s)
	return cut(base, MaxBytes-len(ext)) + ext
}

// FolderName sanitizes a name for a part of a folder name. Spaces become underscores.
// The result is empty if nothing is left.
func FolderName(s string) string {
	s = sanitize(strings.ReplaceAll(s, " ", "_"))
	return cut(s, MaxBytes)
}

// sanitize keeps Unicode letters, digits and marks, and space . - _ ( ).
// It replaces other characters with "_", collapses runs of "_",
// and trims spaces, dots and underscores at both ends.
func sanitize(s string) string {
	s = norm.NFC.String(s)
	var b strings.Builder
	prevUnderscore := false
	for _, r := range s { // invalid UTF-8 gives utf8.RuneError, which becomes "_"
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || strings.ContainsRune(" .-_()", r)) {
			r = '_'
		}
		if r == '_' && prevUnderscore {
			continue
		}
		prevUnderscore = r == '_'
		b.WriteRune(r)
	}
	return trim(b.String())
}

func trim(s string) string {
	return strings.Trim(s, " ._")
}

// reservedNames are names that Windows does not allow, with or without an extension.
var reservedNames = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}

func init() {
	for i := range 10 {
		reservedNames[fmt.Sprintf("COM%d", i)] = true
		reservedNames[fmt.Sprintf("LPT%d", i)] = true
	}
}

// avoidReservedName adds "_" after a Windows reserved name. Windows checks the part
// before the first dot, without trailing spaces, so "con.txt" and "nul .tar.gz" are reserved too.
func avoidReservedName(s string) string {
	stem, rest, hasDot := strings.Cut(s, ".")
	trimmed := strings.TrimRight(stem, " ")
	if !reservedNames[strings.ToUpper(trimmed)] {
		return s
	}
	result := trimmed + "_" + stem[len(trimmed):]
	if hasDot {
		result += "." + rest
	}
	return result
}

func splitExt(s string) (base, ext string) {
	ext = path.Ext(s)
	if ext == s || len(ext) > maxExtBytes || strings.Contains(ext, " ") {
		return s, ""
	}
	return s[:len(s)-len(ext)], ext
}

// cut shortens s to at most n bytes, at a rune boundary, and trims the end again.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.TrimRight(s[:n], " ._")
}

// Set is a set of file names in one folder. Names are compared case-insensitively,
// because the files may be copied to a case-insensitive file system.
type Set struct {
	keys map[string]bool
	// next is the next number to try for each name given to Add, so that adding many files
	// with the same name does not try all the used numbers again each time.
	next map[string]int
}

func NewSet(names ...string) *Set {
	s := &Set{keys: map[string]bool{}, next: map[string]int{}}
	for _, name := range names {
		s.keys[key(name)] = true
	}
	return s
}

func key(name string) string {
	return cases.Fold().String(norm.NFC.String(name))
}

// Has tells whether the set has the name (case-insensitively).
func (s *Set) Has(name string) bool {
	return s.keys[key(name)]
}

// Add adds a sanitized name to the set and returns it. If the set has the name already,
// it adds " (1)", " (2)" etc. before the extension.
func (s *Set) Add(name string) string {
	result := name
	base, ext := splitExt(name)
	nameKey := key(name)
	n := max(s.next[nameKey], 1)
	for ; s.Has(result); n++ {
		suffix := fmt.Sprintf(" (%d)", n)
		result = cut(base, MaxBytes-len(suffix)-len(ext)) + suffix + ext
	}
	s.next[nameKey] = n
	s.keys[key(result)] = true
	return result
}
