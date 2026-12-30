package notify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMailgunSend(t *testing.T) {
	var got *http.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		got = r
		_, _ = w.Write([]byte(`{"id": "<1@mg.example.com>", "message": "Queued. Thank you."}`))
	}))
	defer server.Close()
	m := &Mailgun{APIBase: server.URL, Domain: "mg.example.com", APIKey: "key-123"}

	err := m.Send(context.Background(), Message{From: "Upload Only <uploads@mg.example.com>", To: "a@example.com, b@example.com", Subject: "Hello", Text: "Line 1\nLine 2\n"})

	if err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodPost || got.URL.Path != "/v3/mg.example.com/messages" {
		t.Errorf("request: got %s %s", got.Method, got.URL.Path)
	}
	if user, pass, ok := got.BasicAuth(); !ok || user != "api" || pass != "key-123" {
		t.Errorf("basic auth: got %q %q %v", user, pass, ok)
	}
	for key, want := range map[string]string{
		"from":    "Upload Only <uploads@mg.example.com>",
		"to":      "a@example.com, b@example.com",
		"subject": "Hello",
		"text":    "Line 1\nLine 2\n",
	} {
		if v := got.PostForm.Get(key); v != want {
			t.Errorf("%s: got %q, want %q", key, v, want)
		}
	}
}

func TestMailgunSendError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message": "Invalid private key"}`, http.StatusUnauthorized)
	}))
	defer server.Close()
	m := &Mailgun{APIBase: server.URL, Domain: "mg.example.com", APIKey: "key-123"}

	err := m.Send(context.Background(), Message{})

	if err == nil || !strings.Contains(err.Error(), `401 Unauthorized: {"message": "Invalid private key"} (check MAILGUN_API_KEY and MAILGUN_DOMAIN, and that MAILGUN_API_BASE is the region of the domain)`) {
		t.Errorf("got %v, want the status, the response and a hint", err)
	}
	if strings.Contains(err.Error(), "key-123") {
		t.Errorf("the error has the API key: %v", err)
	}
}
