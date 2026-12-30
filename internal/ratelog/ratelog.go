// Package ratelog logs messages that clients can cause many times, without filling the log.
package ratelog

import (
	"fmt"
	"log"
	"sync"
	"time"
)

// Interval is the shortest time from one line to the next.
const Interval = time.Minute

// Logger writes at most one line in each Interval. The next line after that tells
// how many lines were not written. Use a separate Logger for each type of message.
type Logger struct {
	logger *log.Logger
	now    func() time.Time

	mu      sync.Mutex
	last    time.Time
	skipped int
}

func New(logger *log.Logger, now func() time.Time) *Logger {
	return &Logger{logger: logger, now: now}
}

func (l *Logger) Printf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if !l.last.IsZero() && now.Sub(l.last) < Interval {
		l.skipped++
		return
	}
	message := fmt.Sprintf(format, args...)
	if l.skipped > 0 {
		message += fmt.Sprintf(" (similar warnings not logged since the last one: %d)", l.skipped)
	}
	l.logger.Print(message)
	l.last = now
	l.skipped = 0
}
