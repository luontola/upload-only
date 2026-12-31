package notify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMailgunSend(t *testing.T) {
	var actual *http.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, r.ParseForm())
		actual = r
		_, _ = w.Write([]byte(`{"id": "<1@mg.example.com>", "message": "Queued. Thank you."}`))
	}))
	defer server.Close()
	m := &Mailgun{APIBase: server.URL, Domain: "mg.example.com", APIKey: "key-123"}

	err := m.Send(context.Background(), Message{From: "Upload Only <uploads@mg.example.com>", To: "a@example.com, b@example.com", Subject: "Hello", Text: "Line 1\nLine 2\n"})

	require.NoError(t, err)
	require.NotNil(t, actual, "no request")
	assert.Equal(t, "POST /v3/mg.example.com/messages", actual.Method+" "+actual.URL.Path, "request")
	user, pass, ok := actual.BasicAuth()
	assert.True(t, ok, "basic auth")
	assert.Equal(t, "api", user, "basic auth user")
	assert.Equal(t, "key-123", pass, "basic auth password")
	for key, expected := range map[string]string{
		"from":    "Upload Only <uploads@mg.example.com>",
		"to":      "a@example.com, b@example.com",
		"subject": "Hello",
		"text":    "Line 1\nLine 2\n",
	} {
		assert.Equal(t, expected, actual.PostForm.Get(key), key)
	}
}

func TestMailgunSendError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message": "Invalid private key"}`, http.StatusUnauthorized)
	}))
	defer server.Close()
	m := &Mailgun{APIBase: server.URL, Domain: "mg.example.com", APIKey: "key-123"}

	err := m.Send(context.Background(), Message{})

	require.Error(t, err)
	assert.ErrorContains(t, err, `401 Unauthorized: {"message": "Invalid private key"} (check MAILGUN_API_KEY and MAILGUN_DOMAIN, and that MAILGUN_API_BASE is the region of the domain)`,
		"expected the status, the response and a hint")
	assert.NotContains(t, err.Error(), "key-123", "the error has the API key")
}
