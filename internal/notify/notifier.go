// Package notify sends the notification email about the upload sets (Phase 5 in docs/plan.md).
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
	// MinInterval is the shortest time from one email to the next.
	MinInterval time.Duration
	// Now is the clock. The default is time.Now.
	Now func() time.Time
}

const (
	// checkInterval is how often Run checks if it is time to send.
	checkInterval = time.Minute
	// retryDelay is how long to wait after a failed send.
	retryDelay = 15 * time.Minute
)

// Notifier sends an email when there are closed sets that were not in an email, and the last
// email was at least MinInterval ago. It does not wait for the active (uploading or open) sets:
// they are in a later email, when they are closed. So uploads all the time cannot stop the email.
type Notifier struct {
	opts Options
	// lastSentAt is the time of the last email, or zero.
	lastSentAt time.Time
	// retryAt is the time when a failed send can be tried again.
	retryAt time.Time
}

// validate finds the options that a caller forgot to set, or set to an invalid value.
func (o *Options) validate() error {
	var errs []error
	if o.Store == nil {
		errs = append(errs, errors.New("Store is nil"))
	}
	if o.Pages == nil {
		errs = append(errs, errors.New("Pages is nil"))
	}
	if o.Sender == nil {
		errs = append(errs, errors.New("Sender is nil"))
	}
	if o.From == "" {
		errs = append(errs, errors.New("From is empty"))
	}
	if o.To == "" {
		errs = append(errs, errors.New("To is empty"))
	}
	if o.MinInterval <= 0 {
		errs = append(errs, fmt.Errorf("MinInterval must be > 0, got %s", o.MinInterval))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("notify options: %w", err)
	}
	return nil
}

func New(opts Options) (*Notifier, error) {
	if err := opts.validate(); err != nil {
		return nil, err
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	state, err := opts.Store.ReadAppState()
	if err != nil {
		return nil, fmt.Errorf("read the app state: %w", err)
	}
	return &Notifier{opts: opts, lastSentAt: state.LastSentAt}, nil
}

// Run checks at once, and then every minute, until ctx is done.
func (n *Notifier) Run(ctx context.Context) {
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	for {
		if _, err := n.Check(ctx); err != nil {
			log.Printf("Email: %v", err)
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
	if now.Before(n.lastSentAt.Add(n.opts.MinInterval)) || now.Before(n.retryAt) {
		return false, nil
	}
	sets, active := n.opts.Store.Unnotified()
	if len(sets) == 0 {
		return false, nil
	}

	msg := n.message(sets, active, now)
	if err := n.opts.Sender.Send(ctx, msg); err != nil {
		n.retryAt = now.Add(retryDelay)
		return false, fmt.Errorf("send failed, trying again after %s: %w", n.retryAt.Format("15:04"), err)
	}
	log.Printf("Email: sent, with %s", plural(len(sets), "upload set", "upload sets"))

	n.lastSentAt = now
	ids := make([]string, len(sets))
	for i, s := range sets {
		ids[i] = s.UploadID
	}
	var errs []error
	if err := n.opts.Store.MarkNotified(ids, now); err != nil {
		errs = append(errs, fmt.Errorf("save the sent time in meta.json: %w", err))
	}
	if err := n.opts.Store.WriteAppState(store.AppState{LastSentAt: now}); err != nil {
		errs = append(errs, fmt.Errorf("save the app state: %w", err))
	}
	return true, errors.Join(errs...)
}

func (n *Notifier) message(sets []store.SetInfo, active int, now time.Time) Message {
	d := summaryData{Sets: sets, Active: active, Pages: n.opts.Pages, Location: now.Location()}
	d.Usage, d.UsageErr = n.opts.Store.DiskUsage()
	d.Free, d.FreeErr = n.opts.Store.FreeBytes()
	subject, text := d.format()
	return Message{From: n.opts.From, To: n.opts.To, Subject: subject, Text: text}
}
