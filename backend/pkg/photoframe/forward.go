package photoframe

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"time"
)

// ErrNotConnected: no connection to the frame was made, so it has not seen
// the request and it can be sent again.
var ErrNotConnected = errors.New("the frame does not answer")

const (
	forwardLookupTimeout = 3 * time.Second
	forwardDialTimeout   = 3 * time.Second
	// Formatting the storage and uploading firmware take minutes
	forwardTimeout = 5 * time.Minute
)

// forwardedHeaders are those of the frame's answer that are passed on.
var forwardedHeaders = []string{
	"Cache-Control", "Content-Disposition", "Content-Encoding", "Content-Length", "Content-Type",
	"Etag", "Last-Modified", "Retry-After",
}

// forwardTransport makes a connection per request. A kept one may be to a frame
// that has slept since: it fails late, with no telling whether the frame saw
// the request.
var forwardTransport = &http.Transport{
	DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := (&net.Dialer{Timeout: forwardDialTimeout}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, errors.Join(ErrNotConnected, err)
		}
		return conn, nil
	},
	DisableKeepAlives:  true,
	DisableCompression: true,
}

// NewForwarder is NewClientWithPassword for a client that is used for Forward.
func NewForwarder(host, password string) *Client {
	c := NewClientWithPassword(host, password)
	var transport http.RoundTripper = forwardTransport
	if password != "" {
		transport = &basicAuthTransport{base: forwardTransport, password: password}
	}
	c.httpClient = &http.Client{Transport: transport, CheckRedirect: c.httpClient.CheckRedirect}
	return c
}

// Forward has the frame answer r, at path in place of r's own, with the
// client's password and none of the caller's credentials. check sees the
// frame's answer before it is passed on, and an error from it goes to failed
// instead, as does ErrNotConnected.
func (c *Client) Forward(
	w http.ResponseWriter, r *http.Request, path string,
	check func(*http.Response) error, failed func(error),
) {
	ctx, cancel := context.WithTimeout(r.Context(), forwardTimeout)
	defer cancel()
	addr, err := c.resolveWithin(ctx, forwardLookupTimeout)
	if err != nil {
		failed(errors.Join(ErrNotConnected, err))
		return
	}
	query := r.URL.Query()
	query.Del("token")
	proxy := &httputil.ReverseProxy{
		Transport: c.httpClient.Transport,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL = &url.URL{Scheme: "http", Host: addr, Path: path, RawQuery: query.Encode()}
			p.Out.Host = ""
			// Expect: its interim answer would be taken for the final one
			for _, name := range []string{"Authorization", "Cookie", "Origin", "Referer", "Expect"} {
				p.Out.Header.Del(name)
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			// The answer comes from this server's origin now, whose cookies,
			// sharing rules and pages are not the frame's to make
			for name := range resp.Header {
				if !slices.Contains(forwardedHeaders, name) {
					resp.Header.Del(name)
				}
			}
			resp.Header.Set("Content-Security-Policy", "sandbox")
			resp.Header.Set("X-Content-Type-Options", "nosniff")
			return check(resp)
		},
		ErrorHandler: func(_ http.ResponseWriter, _ *http.Request, err error) { failed(err) },
	}
	proxy.ServeHTTP(w, r.WithContext(ctx))
}

// resolveWithin is resolveHost, which can't be cancelled, given up after d.
func (c *Client) resolveWithin(ctx context.Context, d time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	type result struct {
		addr string
		err  error
	}
	done := make(chan result, 1)
	lookup := &Client{host: c.host}
	go func() {
		addr, err := lookup.resolveHost(lookup.host)
		done <- result{addr, err}
	}()
	select {
	case r := <-done:
		return r.addr, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
