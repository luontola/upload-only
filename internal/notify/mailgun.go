package notify

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/luontola/upload-only/internal/config"
)

// Message is a plain text email.
type Message struct {
	From, To, Subject, Text string
}

// Mailgun sends email with the Mailgun HTTP API.
type Mailgun struct {
	// APIBase is e.g. https://api.eu.mailgun.net, without a slash at the end.
	APIBase string
	Domain  string
	APIKey  config.Secret
	// Client is the HTTP client. The default has a timeout of 30 s.
	Client *http.Client
}

var defaultClient = &http.Client{Timeout: 30 * time.Second}

// Send sends the message. A response other than 2xx is an error.
func (m *Mailgun) Send(ctx context.Context, msg Message) error {
	form := url.Values{
		"from":    {msg.From},
		"to":      {msg.To},
		"subject": {msg.Subject},
		"text":    {msg.Text},
	}
	endpoint := m.APIBase + "/v3/" + url.PathEscape(m.Domain) + "/messages"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("mailgun: %w", err)
	}
	req.SetBasicAuth("api", string(m.APIKey))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := m.Client
	if client == nil {
		client = defaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("mailgun: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1000))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		hint := ""
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusNotFound {
			// Mailgun gives these also for a domain in the other region.
			hint = " (check MAILGUN_API_KEY and MAILGUN_DOMAIN, and that MAILGUN_API_BASE is the region of the domain)"
		}
		return fmt.Errorf("mailgun: %s: %s%s", resp.Status, strings.TrimSpace(string(body)), hint)
	}
	return nil
}
