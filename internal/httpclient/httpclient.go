// Package httpclient builds HTTP clients that identify this crawler.
package httpclient

import (
	"net"
	"net/http"
	"time"

	"github.com/freifunkMUC/freifunk-map-modern/internal/urlcheck"
)

// UserAgent is sent on every outbound request.
const UserAgent = "freifunk-map-modern/1.0"

type uaTransport struct{ base http.RoundTripper }

func (t uaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") == "" {
		req = req.Clone(req.Context())
		req.Header.Set("User-Agent", UserAgent)
	}
	return t.base.RoundTrip(req)
}

// New returns a client with the given timeout that sets the User-Agent.
// A nil base uses http.DefaultTransport.
func New(timeout time.Duration, base http.RoundTripper) *http.Client {
	if base == nil {
		base = http.DefaultTransport
	}
	return &http.Client{Timeout: timeout, Transport: uaTransport{base}}
}

// NewPublic is New for URLs that come from third parties: it connects to
// public addresses only. base may be nil. Proxies are not used, as the check
// would see the proxy's address instead of the target's.
func NewPublic(timeout time.Duration, base *http.Transport) *http.Client {
	if base == nil {
		base = http.DefaultTransport.(*http.Transport)
	}
	t := base.Clone()
	t.Proxy = nil
	// A custom DialContext turns HTTP/2 off unless forced; a cloned base may
	// still offer h2 in its TLS config.
	t.ForceAttemptHTTP2 = true
	t.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: urlcheck.DialControl}).DialContext
	return New(timeout, t)
}
