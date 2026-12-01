// Package proxy reads the client information that a trusted reverse proxy adds to a request.
package proxy

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// Trusted is the list of reverse proxy networks whose X-Forwarded-* headers the app trusts.
type Trusted []netip.Prefix

// Parse reads a comma-separated list of CIDRs or IP addresses. An empty string gives an empty list.
func Parse(s string) (Trusted, error) {
	var result Trusted
	for item := range strings.SplitSeq(s, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(item); err == nil {
			result = append(result, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(item)
		if err != nil {
			return nil, fmt.Errorf("%q is not a CIDR or an IP address", item)
		}
		result = append(result, netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen()))
	}
	return result, nil
}

func (t Trusted) contains(addr netip.Addr) bool {
	addr = addr.Unmap()
	for _, prefix := range t {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func remoteAddr(r *http.Request) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func (t Trusted) fromTrustedProxy(r *http.Request) bool {
	addr, ok := remoteAddr(r)
	return ok && t.contains(addr)
}

// ClientIP returns the IP address of the client. If the request comes from a trusted proxy,
// it is the right-most address in X-Forwarded-For that is not a trusted proxy.
// Addresses to the left of it can be forged by the client, so they are ignored.
func (t Trusted) ClientIP(r *http.Request) string {
	addr, ok := remoteAddr(r)
	if !ok {
		return r.RemoteAddr
	}
	if !t.contains(addr) {
		return addr.String()
	}
	var forwarded []string
	for _, header := range r.Header.Values("X-Forwarded-For") {
		forwarded = append(forwarded, strings.Split(header, ",")...)
	}
	for i := len(forwarded) - 1; i >= 0; i-- {
		next, err := netip.ParseAddr(strings.TrimSpace(forwarded[i]))
		if err != nil {
			break // a broken header: use the last address that we can trust
		}
		addr = next.Unmap()
		if !t.contains(addr) {
			break
		}
	}
	return addr.String()
}

// IsHTTPS tells whether the client used HTTPS: either TLS to this server,
// or X-Forwarded-Proto "https" from a trusted proxy.
func (t Trusted) IsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if !t.fromTrustedProxy(r) {
		return false
	}
	values := r.Header.Values("X-Forwarded-Proto")
	if len(values) == 0 {
		return false
	}
	// If there are many proxies, the right-most value is from the proxy nearest to us.
	parts := strings.Split(values[len(values)-1], ",")
	return strings.EqualFold(strings.TrimSpace(parts[len(parts)-1]), "https")
}

// Origin returns the origin (scheme://host) of the URL that the client used for the request.
func (t Trusted) Origin(r *http.Request) string {
	scheme := "http"
	if t.IsHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
