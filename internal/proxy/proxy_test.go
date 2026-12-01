package proxy

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func mustParse(t *testing.T, s string) Trusted {
	t.Helper()
	trusted, err := Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return trusted
}

func TestParse(t *testing.T) {
	trusted := mustParse(t, " 10.0.0.0/8, 192.168.1.5 ,,fd00::/8, ::ffff:172.16.0.1")

	var got []string
	for _, p := range trusted {
		got = append(got, p.String())
	}
	want := "10.0.0.0/8 192.168.1.5/32 fd00::/8 172.16.0.1/32"
	if strings.Join(got, " ") != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestParseEmpty(t *testing.T) {
	if trusted := mustParse(t, ""); len(trusted) != 0 {
		t.Errorf("got %v, want empty", trusted)
	}
}

func TestParseError(t *testing.T) {
	_, err := Parse("10.0.0.0/8,localhost")
	if err == nil || !strings.Contains(err.Error(), `"localhost"`) {
		t.Errorf("got %v, want an error about localhost", err)
	}
}

func request(remoteAddr string, headers ...string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = remoteAddr
	for i := 0; i < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}
	return r
}

func TestClientIP(t *testing.T) {
	trusted := mustParse(t, "10.0.0.0/8, fd00::/8")
	tests := []struct {
		name string
		r    *http.Request
		want string
	}{
		{"direct client", request("203.0.113.1:1234"), "203.0.113.1"},
		{"direct IPv6 client", request("[2001:db8::1]:1234"), "2001:db8::1"},
		{"IPv4-mapped IPv6", request("[::ffff:203.0.113.1]:1234"), "203.0.113.1"},
		{"untrusted client sends X-Forwarded-For",
			request("203.0.113.1:1234", "X-Forwarded-For", "198.51.100.7"), "203.0.113.1"},
		{"trusted proxy without X-Forwarded-For", request("10.0.0.1:1234"), "10.0.0.1"},
		{"trusted proxy", request("10.0.0.1:1234", "X-Forwarded-For", "203.0.113.1"), "203.0.113.1"},
		{"trusted IPv6 proxy", request("[fd00::1]:1234", "X-Forwarded-For", "2001:db8::1"), "2001:db8::1"},
		{"forged addresses on the left are ignored",
			request("10.0.0.1:1234", "X-Forwarded-For", "1.2.3.4, 203.0.113.1"), "203.0.113.1"},
		{"many trusted proxies",
			request("10.0.0.1:1234", "X-Forwarded-For", "1.2.3.4, 203.0.113.1, 10.0.0.2, 10.0.0.3"), "203.0.113.1"},
		{"many X-Forwarded-For headers",
			request("10.0.0.1:1234", "X-Forwarded-For", "1.2.3.4", "X-Forwarded-For", "203.0.113.1, 10.0.0.2"), "203.0.113.1"},
		{"only trusted addresses",
			request("10.0.0.1:1234", "X-Forwarded-For", "10.0.0.3, 10.0.0.2"), "10.0.0.3"},
		{"invalid address stops the search",
			request("10.0.0.1:1234", "X-Forwarded-For", "203.0.113.1, garbage, 10.0.0.2"), "10.0.0.2"},
		{"invalid address at the end",
			request("10.0.0.1:1234", "X-Forwarded-For", "203.0.113.1, garbage"), "10.0.0.1"},
		{"RemoteAddr without port", request("203.0.113.1"), "203.0.113.1"},
		{"RemoteAddr is not an IP", request("pipe"), "pipe"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := trusted.ClientIP(tt.r); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIsHTTPSAndOrigin(t *testing.T) {
	trusted := mustParse(t, "10.0.0.0/8")
	withTLS := request("203.0.113.1:1234")
	withTLS.TLS = &tls.ConnectionState{}
	tests := []struct {
		name string
		r    *http.Request
		want bool
	}{
		{"plain HTTP", request("203.0.113.1:1234"), false},
		{"direct TLS", withTLS, true},
		{"trusted proxy says https", request("10.0.0.1:1234", "X-Forwarded-Proto", "https"), true},
		{"trusted proxy says HTTPS", request("10.0.0.1:1234", "X-Forwarded-Proto", "HTTPS"), true},
		{"trusted proxy says http", request("10.0.0.1:1234", "X-Forwarded-Proto", "http"), false},
		{"trusted proxy without header", request("10.0.0.1:1234"), false},
		{"nearest proxy wins", request("10.0.0.1:1234", "X-Forwarded-Proto", "https, http"), false},
		{"untrusted client says https", request("203.0.113.1:1234", "X-Forwarded-Proto", "https"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.r.Host = "example.com"
			if got := trusted.IsHTTPS(tt.r); got != tt.want {
				t.Errorf("IsHTTPS: got %v, want %v", got, tt.want)
			}
			wantOrigin := "http://example.com"
			if tt.want {
				wantOrigin = "https://example.com"
			}
			if got := trusted.Origin(tt.r); got != wantOrigin {
				t.Errorf("Origin: got %q, want %q", got, wantOrigin)
			}
		})
	}
}
