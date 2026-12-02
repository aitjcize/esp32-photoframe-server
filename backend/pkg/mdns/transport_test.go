package mdns

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTransportPrefersIPv4ForResolvedHost(t *testing.T) {
	var remote string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remote = r.RemoteAddr
		w.Write([]byte("hello"))
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	require.NoError(t, err)

	// "localhost" resolves through the system resolver; the dialer must pick
	// the IPv4 address the test server listens on.
	client := &http.Client{Transport: NewTransport()}
	resp, err := client.Get("http://localhost:" + port + "/")
	require.NoError(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	assert.Equal(t, "hello", string(body))
	assert.True(t, strings.HasPrefix(remote, "127.0.0.1:"), "remote %s", remote)
}

func TestTransportDialsLiteralIPv4(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	defer srv.Close()
	client := &http.Client{Transport: NewTransport()}
	resp, err := client.Get(srv.URL)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusTeapot, resp.StatusCode)
}

func TestTransportDialWithoutPortFallsBackToPlainDial(t *testing.T) {
	tr := NewTransport()
	// An address with no port cannot be split; the plain dialer reports the
	// missing port instead of the resolver path running.
	_, err := tr.DialContext(context.Background(), "tcp", "localhost")
	assert.ErrorContains(t, err, "missing port")
}

func TestTransportFailsForCanceledLookup(t *testing.T) {
	tr := NewTransport()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := tr.DialContext(ctx, "tcp", "photoframe.invalid:80")
	assert.Error(t, err)
}

func TestTransportFallsBackToIPv6WhenNoIPv4(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 loopback")
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("v6"))
	}))
	srv.Listener = ln
	srv.Start()
	defer srv.Close()

	// A literal IPv6 address resolves to itself, so every attempt finds no
	// IPv4 and the non-link-local IPv6 branch dials it directly.
	client := &http.Client{Transport: NewTransport()}
	resp, err := client.Get(srv.URL)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	assert.Equal(t, "v6", string(body))
}
