package bytesize

import "testing"

func TestFormat(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0 B", 999: "999 B", 1000: "1.0 kB", 1500000: "1.5 MB", 999_949: "999.9 kB", 999_950: "1.0 MB",
		12_345_678_901: "12.3 GB", 5_000_000_000_000_000: "5000.0 TB",
	} {
		if got := Format(n); got != want {
			t.Errorf("Format(%d): got %q, want %q", n, got, want)
		}
	}
}

func TestFormatOf(t *testing.T) {
	for _, tc := range []struct {
		part, size int64
		want       string
	}{
		{0, 0, "0 / 0 B"},
		{4, 10, "4 / 10 B"},
		{500, 1_500_000, "0.0 / 1.5 MB"},
		{1_500_000, 1_500_000, "1.5 / 1.5 MB"},
		{2_500_000_000, 4_000_000_000, "2.5 / 4.0 GB"},
		{999_000, 999_950, "1.0 / 1.0 MB"},
	} {
		if got := FormatOf(tc.part, tc.size); got != tc.want {
			t.Errorf("FormatOf(%d, %d): got %q, want %q", tc.part, tc.size, got, tc.want)
		}
	}
}
