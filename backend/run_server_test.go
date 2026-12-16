package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

// startServe runs runServer in the background on a free loopback port and waits
// until it accepts connections. It returns the base URL and runServer's result.
func startServe(t *testing.T, ctx context.Context, e *echo.Echo, grace time.Duration, closers ...func() error) (string, <-chan error) {
	t.Helper()
	e.HideBanner = true
	e.HidePort = true
	done := make(chan error, 1)
	go func() { done <- runServer(ctx, e, "127.0.0.1:0", grace, closers...) }()
	deadline := time.Now().Add(5 * time.Second)
	for e.ListenerAddr() == nil {
		if time.Now().After(deadline) {
			t.Fatal("server never started listening")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return "http://" + e.ListenerAddr().String(), done
}

func waitServe(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("runServer did not return after shutdown")
		return nil
	}
}

func TestRunServerStopsCleanlyWhenTheContextEnds(t *testing.T) {
	e := echo.New()
	e.GET("/ping", func(c echo.Context) error { return c.String(http.StatusOK, "pong") })
	var closed atomic.Bool
	ctx, cancel := context.WithCancel(context.Background())
	url, done := startServe(t, ctx, e, time.Second, func() error { closed.Store(true); return nil })

	resp, err := http.Get(url + "/ping")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("server not serving before shutdown: %v %v", resp, err)
	}
	resp.Body.Close()

	cancel()
	if err := waitServe(t, done); err != nil {
		t.Fatalf("a requested shutdown must return nil, got %v", err)
	}
	if !closed.Load() {
		t.Error("closers must run after the server stops")
	}
	if _, err := http.Get(url + "/ping"); err == nil {
		t.Error("server still accepts requests after shutdown")
	}
}

func TestRunServerLetsOpenRequestsFinish(t *testing.T) {
	e := echo.New()
	started := make(chan struct{})
	e.GET("/slow", func(c echo.Context) error {
		close(started)
		time.Sleep(300 * time.Millisecond)
		return c.String(http.StatusOK, "done")
	})
	ctx, cancel := context.WithCancel(context.Background())
	url, done := startServe(t, ctx, e, 5*time.Second)

	got := make(chan int, 1)
	go func() {
		resp, err := http.Get(url + "/slow")
		if err != nil {
			got <- 0
			return
		}
		resp.Body.Close()
		got <- resp.StatusCode
	}()
	<-started
	cancel()

	if code := <-got; code != http.StatusOK {
		t.Errorf("an open request must finish during shutdown, got status %d", code)
	}
	if err := waitServe(t, done); err != nil {
		t.Fatalf("shutdown with an open request: %v", err)
	}
}

func TestRunServerCutsOffARequestPastTheGracePeriod(t *testing.T) {
	e := echo.New()
	started := make(chan struct{})
	release := make(chan struct{})
	e.GET("/stuck", func(c echo.Context) error {
		close(started)
		<-release
		return nil
	})
	defer close(release)
	var closed atomic.Bool
	ctx, cancel := context.WithCancel(context.Background())
	url, done := startServe(t, ctx, e, 100*time.Millisecond,
		func() error { closed.Store(true); return nil })

	go func() {
		if resp, err := http.Get(url + "/stuck"); err == nil {
			resp.Body.Close()
		}
	}()
	<-started
	cancel()

	// Still a requested stop: exiting 1 would have systemd record a failure
	if err := waitServe(t, done); err != nil {
		t.Fatalf("a stop past the grace period must return nil, got %v", err)
	}
	if !closed.Load() {
		t.Error("closers must run after the server stops")
	}
}

func TestRunServerReportsAStartFailureAndStillCloses(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()

	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	var closed atomic.Bool
	err = runServer(context.Background(), e, busy.Addr().String(), time.Second, func() error { closed.Store(true); return nil })
	if err == nil {
		t.Fatal("a port already in use must be an error")
	}
	if !closed.Load() {
		t.Error("closers must run even when the server could not start")
	}
}

func TestRunServerReturnsACloserError(t *testing.T) {
	e := echo.New()
	boom := errors.New("database close failed")
	ctx, cancel := context.WithCancel(context.Background())
	_, done := startServe(t, ctx, e, time.Second, func() error { return boom })
	cancel()
	if err := waitServe(t, done); !errors.Is(err, boom) {
		t.Fatalf("want the closer's error, got %v", err)
	}
}
