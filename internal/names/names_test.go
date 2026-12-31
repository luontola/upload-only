package names

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestFileName(t *testing.T) {
	tests := []struct {
		name, input, expected string
	}{
		{"plain", "video1.mp4", "video1.mp4"},
		{"spaces and parentheses are kept", "my video (1).mp4", "my video (1).mp4"},
		{"unicode letters", "Ångström résumé.pdf", "Ångström résumé.pdf"},
		{"CJK", "日本語.txt", "日本語.txt"},
		{"combining marks that have no precomposed form", "मराठी.txt", "मराठी.txt"},
		{"NFD is normalized to NFC", "a\u0308iti.txt", "\u00e4iti.txt"},
		{"path traversal", "../../etc/passwd", "etc_passwd"},
		{"windows path traversal", `..\..\windows\system32.dll`, "windows_system32.dll"},
		{"absolute path", "/abs/path.txt", "abs_path.txt"},
		{"NUL", "a\x00b.txt", "a_b.txt"},
		{"control characters", "tab\there\nnew.txt", "tab_here_new.txt"},
		{"invalid UTF-8", "a\xffb.txt", "a_b.txt"},
		{"right-to-left override", "\u202egnp.exe", "gnp.exe"},
		{"emoji", "😀 smile.png", "smile.png"},
		{"other punctuation", `a:b?c*d"e<f>g|h.txt`, "a_b_c_d_e_f_g_h.txt"},
		{"runs of underscores are collapsed", "a___b**c.txt", "a_b_c.txt"},
		{"leading dot", ".htaccess", "htaccess"},
		{"trailing dot", "file.", "file"},
		{"spaces at the ends", "  name.txt  ", "name.txt"},
		{"only dots", "...", "file"},
		{"only dot dot", "..", "file"},
		{"empty", "", "file"},
		{"only replaced characters", "???", "file"},
		{"reserved name", "CON", "CON_"},
		{"reserved name with extension", "con.txt", "con_.txt"},
		{"reserved name with many extensions", "Lpt9.tar.gz", "Lpt9_.tar.gz"},
		{"reserved name with space before the dot", "nul .txt", "nul_ .txt"},
		{"not a reserved name", "CONSOLE.txt", "CONSOLE.txt"},
		{"not a reserved name: COM10", "COM10.txt", "COM10.txt"},
		{"long name keeps the extension", strings.Repeat("a", 300) + ".mp4", strings.Repeat("a", 196) + ".mp4"},
		{"long name is cut at a rune boundary", strings.Repeat("ä", 150) + ".txt", strings.Repeat("ä", 98) + ".txt"},
		{"long name is trimmed after the cut", strings.Repeat("a", 195) + " " + strings.Repeat("b", 100) + ".txt", strings.Repeat("a", 195) + ".txt"},
		{"long extension is not an extension", strings.Repeat("a", 300) + ".verylongextension123", strings.Repeat("a", 200)},
		{"name of exactly 200 bytes", strings.Repeat("a", 196) + ".txt", strings.Repeat("a", 196) + ".txt"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual := FileName(tt.input)
			assert.Equal(t, tt.expected, actual, "FileName(%q)", tt.input)
			assert.LessOrEqual(t, len(actual), MaxBytes, "length in bytes")
		})
	}
}

func TestFolderName(t *testing.T) {
	tests := []struct {
		name, input, expected string
	}{
		{"plain", "luontola", "luontola"},
		{"spaces become underscores", "John Doe", "John_Doe"},
		{"many spaces", "  John   Doe  ", "John_Doe"},
		{"unicode", "Äiti Ölander", "Äiti_Ölander"},
		{"path traversal", "../x", "x"},
		{"dots are kept inside", "john.doe", "john.doe"},
		{"empty", "", ""},
		{"only replaced characters", "!!!", ""},
		{"reserved names are no problem inside an upload ID", "CON", "CON"},
		{"long", strings.Repeat("a", 300), strings.Repeat("a", 200)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, FolderName(tt.input), "FolderName(%q)", tt.input)
		})
	}
}

func TestSetAdd(t *testing.T) {
	s := NewSet("meta.json")
	add := func(name, expected string) {
		t.Helper()
		assert.Equal(t, expected, s.Add(name), "Add(%q)", name)
	}

	add("a.txt", "a.txt")
	add("a.txt", "a (1).txt")
	add("a.txt", "a (2).txt")
	add("A.TXT", "A (3).TXT") // case-insensitive
	add("a (1).txt", "a (1) (1).txt")
	add("b.txt", "b.txt")
	add("meta.json", "meta (1).json")
	add("META.JSON", "META (2).JSON")
	add("noext", "noext")
	add("noext", "noext (1)")
	add("ß.txt", "ß.txt")
	add("SS.txt", "SS (1).txt") // full case folding: ß = ss
}

func TestSetAddManySameNames(t *testing.T) {
	// Each Add must not try all the used numbers again: then 20 000 names would take a minute.
	s := NewSet()
	start := time.Now()
	var actual string
	for range 20_000 {
		actual = s.Add("file")
	}
	assert.Equal(t, "file (19999)", actual, "last")
	assert.LessOrEqual(t, time.Since(start), 5*time.Second, "too slow")
	// A number that was used by an explicit name is skipped.
	s = NewSet("a (2).txt")
	for _, expected := range []string{"a.txt", "a (1).txt", "a (3).txt"} {
		assert.Equal(t, expected, s.Add("a.txt"))
	}
}

func TestSetAddLongName(t *testing.T) {
	s := NewSet()
	long := strings.Repeat("a", 196) + ".txt"

	assert.Equal(t, long, s.Add(long), "first")
	actual := s.Add(long)
	assert.Equal(t, strings.Repeat("a", 192)+" (1).txt", actual, "second")
	assert.LessOrEqual(t, len(actual), MaxBytes, "length in bytes")
}

func TestSetHas(t *testing.T) {
	s := NewSet("Video.MP4")
	assert.True(t, s.Has("video.mp4"), "Has is not case-insensitive")
	assert.False(t, s.Has("other.mp4"), "Has finds a name that is not in the set")
}
