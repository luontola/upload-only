package ratelog

import (
	"bytes"
	"log"
	"testing"
	"time"
)

func TestLogger(t *testing.T) {
	var buf bytes.Buffer
	now := time.Date(2026, 12, 1, 15, 30, 0, 0, time.UTC)
	l := New(log.New(&buf, "", 0), func() time.Time { return now })

	l.Printf("message %d", 1)
	l.Printf("message %d", 2)
	now = now.Add(Interval - 1)
	l.Printf("message %d", 3)
	now = now.Add(1)
	l.Printf("message %d", 4)
	now = now.Add(Interval)
	l.Printf("message %d", 5)

	want := "message 1\n" +
		"message 4 (similar warnings not logged since the last one: 2)\n" +
		"message 5\n"
	if got := buf.String(); got != want {
		t.Errorf("got:\n%swant:\n%s", got, want)
	}
}
