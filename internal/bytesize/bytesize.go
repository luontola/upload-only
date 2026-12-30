// Package bytesize shows sizes in SI units, e.g. "1.5 GB". web/static/upload.js has the same functions.
package bytesize

import "fmt"

// Format shows a size, e.g. "1.5 GB".
func Format(n int64) string {
	divisor, unit := byteUnit(n)
	return formatIn(n, divisor) + " " + unit
}

// FormatOf shows a part of a size, both in the unit of the size, e.g. "2.5 / 4.0 GB".
func FormatOf(part, size int64) string {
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
