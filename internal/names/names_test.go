package names

import (
	"strings"
	"testing"
	"time"
)

func TestFileName(t *testing.T) {
	tests := []struct {
		name, input, want string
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
			got := FileName(tt.input)
			if got != tt.want {
				t.Errorf("FileName(%q)\ngot  %q\nwant %q", tt.input, got, tt.want)
			}
			if len(got) > MaxBytes {
				t.Errorf("too long: %d bytes", len(got))
			}
		})
	}
}

func TestFolderName(t *testing.T) {
	tests := []struct {
		name, input, want string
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
			if got := FolderName(tt.input); got != tt.want {
				t.Errorf("FolderName(%q)\ngot  %q\nwant %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestSetAdd(t *testing.T) {
	s := NewSet("meta.json")
	add := func(name, want string) {
		t.Helper()
		if got := s.Add(name); got != want {
			t.Errorf("Add(%q): got %q, want %q", name, got, want)
		}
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
	var got string
	for range 20_000 {
		got = s.Add("file")
	}
	if got != "file (19999)" {
		t.Errorf("last: got %q", got)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("too slow: %v", elapsed)
	}
	// A number that was used by an explicit name is skipped.
	s = NewSet("a (2).txt")
	for _, want := range []string{"a.txt", "a (1).txt", "a (3).txt"} {
		if got := s.Add("a.txt"); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestSetAddLongName(t *testing.T) {
	s := NewSet()
	long := strings.Repeat("a", 196) + ".txt"

	if got := s.Add(long); got != long {
		t.Errorf("first: got %q", got)
	}
	got := s.Add(long)
	if want := strings.Repeat("a", 192) + " (1).txt"; got != want {
		t.Errorf("second: got %q, want %q", got, want)
	}
	if len(got) > MaxBytes {
		t.Errorf("too long: %d bytes", len(got))
	}
}

func TestSetHas(t *testing.T) {
	s := NewSet("Video.MP4")
	if !s.Has("video.mp4") {
		t.Error("Has is not case-insensitive")
	}
	if s.Has("other.mp4") {
		t.Error("Has finds a name that is not in the set")
	}
}
