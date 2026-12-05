package nextcloud

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStartAndPollLogin(t *testing.T) {
	granted := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("%s %s, want POST", r.Method, r.URL.Path)
		}
		if r.UserAgent() != UserAgent {
			t.Errorf("User-Agent = %q", r.UserAgent())
		}
		switch r.URL.Path {
		case "/index.php/login/v2":
			// The endpoint Nextcloud names is ignored in favour of the base URL.
			writeJSON(w, map[string]any{
				"poll":  map[string]string{"token": "tok", "endpoint": "http://unreachable.invalid/login/v2/poll"},
				"login": "https://cloud.example.com/login/v2/flow/abc",
			})
		case "/index.php/login/v2/poll":
			_ = r.ParseForm()
			if r.PostForm.Get("token") != "tok" {
				t.Errorf("poll token = %q", r.PostForm.Get("token"))
			}
			if !granted {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			writeJSON(w, map[string]string{"server": "https://cloud.example.com", "loginName": "alice", "appPassword": "generated"})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	hc := &http.Client{Timeout: 5 * time.Second}

	flow, err := StartLogin(context.Background(), hc, srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	if flow.LoginURL != "https://cloud.example.com/login/v2/flow/abc" || flow.Token != "tok" {
		t.Fatalf("flow = %+v", flow)
	}

	creds, err := PollLogin(context.Background(), hc, srv.URL, flow.Token)
	if err != nil || creds != nil {
		t.Fatalf("pending poll: creds=%v err=%v", creds, err)
	}
	granted = true
	creds, err = PollLogin(context.Background(), hc, srv.URL, flow.Token)
	if err != nil || creds == nil || creds.LoginName != "alice" || creds.AppPassword != "generated" {
		t.Fatalf("granted poll: creds=%+v err=%v", creds, err)
	}
}

func TestStartLoginRejectsNonNextcloud(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>not nextcloud</html>"))
	}))
	defer srv.Close()
	if _, err := StartLogin(context.Background(), &http.Client{}, srv.URL); err == nil {
		t.Fatal("expected an error for a non-Nextcloud response")
	}
}

func TestRevokeAppPassword(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ := r.BasicAuth()
		if r.Method != "DELETE" || r.URL.Path != "/ocs/v2.php/core/apppassword" || user != "alice" || pass != "app-pass" {
			t.Errorf("%s %s as %s/%s", r.Method, r.URL.Path, user, pass)
		}
		called = true
	}))
	defer srv.Close()
	if err := newTestClient(srv.URL).RevokeAppPassword(); err != nil || !called {
		t.Fatalf("err=%v called=%v", err, called)
	}
}

// The dashboard opens the login page: only an http(s) URL is accepted.
func TestStartLoginRejectsANonHTTPLoginURL(t *testing.T) {
	for _, login := range []string{"javascript:alert(document.domain)", "JavaScript:alert(1)", "data:text/html,x", "/relative", "https://"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintf(w, `{"poll":{"token":"t"},"login":%q}`, login)
		}))
		if _, err := StartLogin(context.Background(), &http.Client{}, srv.URL); err == nil {
			t.Errorf("%q accepted", login)
		}
		srv.Close()
	}
}

func TestStartLoginErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "maintenance", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	if _, err := StartLogin(context.Background(), &http.Client{}, srv.URL); err == nil || !strings.Contains(err.Error(), "maintenance") {
		t.Errorf("503: %v", err)
	}
	if _, err := StartLogin(context.Background(), &http.Client{}, "http://127.0.0.1:1"); err == nil {
		t.Error("unreachable: no error")
	}
	if _, err := StartLogin(context.Background(), &http.Client{}, "://bad"); err == nil {
		t.Error("bad URL: no error")
	}
}

// A cancelled poll returns at once instead of waiting for the server.
func TestPollLoginHonorsCancellation(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := PollLogin(ctx, &http.Client{Timeout: time.Minute}, srv.URL, "tok")
		done <- err
	}()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the poll ignored cancellation")
	}
}

func TestPollLoginErrors(t *testing.T) {
	body := ""
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	for _, tc := range []struct {
		status int
		body   string
	}{{http.StatusInternalServerError, "oops"}, {http.StatusOK, "not json"}, {http.StatusOK, `{"loginName":"alice"}`}} {
		status, body = tc.status, tc.body
		if creds, err := PollLogin(context.Background(), srv.Client(), srv.URL, "t"); err == nil {
			t.Errorf("%d %q: creds %+v, no error", tc.status, tc.body, creds)
		}
	}
}
