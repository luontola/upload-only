// Package notify sends the daily notification email about the upload sets (Phase 5 in docs/plan.md).
package notify

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/luontola/upload-only/internal/config"
	"github.com/luontola/upload-only/internal/store"
)

// Sender sends an email. Mailgun is the real one.
type Sender interface {
	Send(ctx context.Context, msg Message) error
}

type Options struct {
	Store  *store.Store
	Pages  *config.Pages
	Sender Sender
	From   string
	To     string
	// Time is the time of day of the email, in the time zone of Now.
	Time config.TimeOfDay
	// Now is the clock. The default is time.Now.
	Now func() time.Time
}

const (
	// checkInterval is how often Run checks if it is time to send.
	checkInterval = time.Minute
	// retryDelay is how long to wait after a failed send.
	retryDelay = 15 * time.Minute
)

// Notifier sends one email each day at or after the time of day, if there are closed sets
// that were not in an email, and no set is active. The email waits until all uploads end.
type Notifier struct {
	opts Options
	// lastDate is the date of the last email (yyyy-mm-dd).
	lastDate string
	// retryAt is the time when a failed send can be tried again.
	retryAt time.Time
}

func New(opts Options) (*Notifier, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	state, err := opts.Store.ReadAppState()
	if err != nil {
		return nil, fmt.Errorf("read the app state: %w", err)
	}
	return &Notifier{opts: opts, lastDate: state.LastSummaryDate}, nil
}

// Run checks at once, and then every minute, until ctx is done.
func (n *Notifier) Run(ctx context.Context) {
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	for {
		if _, err := n.Check(ctx); err != nil {
			log.Printf("Daily email: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Check sends the email if it is time. It tells whether it sent the email. After a send,
// the error can tell that saving the state failed: then some sets can be in the next email again.
func (n *Notifier) Check(ctx context.Context) (sent bool, err error) {
	now := n.opts.Now()
	today := now.Format(time.DateOnly)
	if n.lastDate >= today || now.Before(n.opts.Time.On(now)) || now.Before(n.retryAt) {
		return false, nil
	}
	sets, active := n.opts.Store.Unnotified()
	if len(sets) == 0 || active {
		return false, nil
	}

	msg := n.message(sets, now)
	if err := n.opts.Sender.Send(ctx, msg); err != nil {
		n.retryAt = now.Add(retryDelay)
		return false, fmt.Errorf("send failed, trying again after %s: %w", n.retryAt.Format("15:04"), err)
	}
	log.Printf("Daily email: sent, with %s", plural(len(sets), "upload set", "upload sets"))

	n.lastDate = today
	ids := make([]string, len(sets))
	for i, s := range sets {
		ids[i] = s.UploadID
	}
	var errs []error
	if err := n.opts.Store.MarkNotified(ids, now); err != nil {
		errs = append(errs, fmt.Errorf("save the sent time in meta.json: %w", err))
	}
	if err := n.opts.Store.WriteAppState(store.AppState{LastSummaryDate: today}); err != nil {
		errs = append(errs, fmt.Errorf("save the app state: %w", err))
	}
	return true, errors.Join(errs...)
}

func (n *Notifier) message(sets []store.SetInfo, now time.Time) Message {
	d := summaryData{Sets: sets, Pages: n.opts.Pages, Location: now.Location()}
	d.Usage, d.UsageErr = n.opts.Store.DiskUsage()
	d.Free, d.FreeErr = n.opts.Store.FreeBytes()
	subject, text := d.format()
	return Message{From: n.opts.From, To: n.opts.To, Subject: subject, Text: text}
}
