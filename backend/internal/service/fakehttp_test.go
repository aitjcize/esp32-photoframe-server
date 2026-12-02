package service

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeHosts routes requests made through http.DefaultTransport to the fake
// servers named by host (e.g. "api.openai.com"), lets loopback through and
// fails every other host, so no test reaches a real third-party service.
func fakeHosts(t *testing.T, fakes map[string]*httptest.Server) {
	t.Helper()
	g := &hostGuard{base: http.DefaultTransport, fakes: fakes}
	http.DefaultTransport = g
	t.Cleanup(func() { http.DefaultTransport = g.base })
}

type hostGuard struct {
	base  http.RoundTripper
	fakes map[string]*httptest.Server
}

func (g *hostGuard) RoundTrip(r *http.Request) (*http.Response, error) {
	if srv, ok := g.fakes[r.URL.Host]; ok {
		u, _ := url.Parse(srv.URL)
		r2 := r.Clone(r.Context())
		r2.URL.Scheme, r2.URL.Host, r2.Host = u.Scheme, u.Host, u.Host
		return g.base.RoundTrip(r2)
	}
	if ip := net.ParseIP(r.URL.Hostname()); (ip != nil && ip.IsLoopback()) || r.URL.Hostname() == "localhost" {
		return g.base.RoundTrip(r)
	}
	return nil, fmt.Errorf("test blocked a request to %s", r.URL.Redacted())
}

func testJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil))
	return b.Bytes()
}
