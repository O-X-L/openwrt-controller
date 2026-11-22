package httputil

import "net/http"

// UserAgent identifies this controller in its outgoing HTTP requests (e.g.
// the OpenWrt release-index fetch) so an upstream can tell it apart from other
// clients.
const UserAgent = "OpenWRT Controller (https://github.com/O-X-L/openwrt-controller)"

// NewClient returns an *http.Client that sets UserAgent on every request it
// sends (including redirects). Prefer it over http.DefaultClient for outbound
// calls, so they are all consistently identified.
func NewClient() *http.Client {
	return &http.Client{Transport: userAgentTransport{base: http.DefaultTransport}}
}

// userAgentTransport injects UserAgent into every request that passes through,
// then delegates to the shared default transport (so connection pooling is
// preserved).
type userAgentTransport struct {
	base http.RoundTripper
}

func (t userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req.Header.Set("User-Agent", UserAgent)
	return t.base.RoundTrip(req)
}
