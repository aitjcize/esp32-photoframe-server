package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// recordingFrame keeps what reaches a frame, and hands it to answer.
type recordingFrame struct {
	mu     sync.Mutex
	got    []*http.Request
	bodies []string
}

func newRecordingFrame(t *testing.T, answer http.HandlerFunc) (*recordingFrame, string) {
	t.Helper()
	f := &recordingFrame{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		f.mu.Lock()
		f.got = append(f.got, r)
		f.bodies = append(f.bodies, string(body))
		f.mu.Unlock()
		answer(w, r)
	}))
	t.Cleanup(srv.Close)
	return f, strings.TrimPrefix(srv.URL, "http://")
}

func framePath(d model.Device, path string) string {
	return fmt.Sprintf("/api/devices/%d/frame%s", d.ID, path)
}

func codeOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	return decodeJSON[map[string]string](t, rec)["code"]
}

func TestForwardToFrame(t *testing.T) {
	a := newTestApp(t)
	f, host := newRecordingFrame(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Set-Cookie", "a=b")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Clear-Site-Data", "*")
		w.WriteHeader(http.StatusAccepted)
		io.WriteString(w, "picture")
	})
	d, _ := a.device(model.Device{Host: host, HTTPPassword: "frame-pw"})

	rec := a.admin(http.MethodPost, framePath(d, "/api/upload?album=My+Trips%2F1&token=secret"), "bytes",
		"Cookie", "session=1", "Origin", "http://elsewhere", "Content-Type", "application/x-photo")
	assert.Equal(t, http.StatusAccepted, rec.Code)
	assert.Equal(t, "picture", rec.Body.String())
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"))
	assert.Equal(t, "sandbox", rec.Header().Get("Content-Security-Policy"))
	assert.Empty(t, rec.Header().Get("Set-Cookie"))
	assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))
	assert.Empty(t, rec.Header().Get("Clear-Site-Data"))

	require.Len(t, f.got, 1)
	got := f.got[0]
	assert.Equal(t, http.MethodPost, got.Method)
	assert.Equal(t, "/api/upload", got.URL.Path)
	assert.Equal(t, "My Trips/1", got.URL.Query().Get("album"))
	assert.False(t, got.URL.Query().Has("token"), "the login stays here")
	assert.Equal(t, "bytes", f.bodies[0])
	assert.EqualValues(t, 5, got.ContentLength, "the firmware takes no chunks")
	assert.Equal(t, "application/x-photo", got.Header.Get("Content-Type"))
	_, password, _ := got.BasicAuth()
	assert.Equal(t, "frame-pw", password)
	assert.Empty(t, got.Header.Get("Cookie"))
	assert.Empty(t, got.Header.Get("Origin"))
}

// As curl sends a large file. The body is read first, which has Go's server
// answer 100 before the frame's own status.
func TestForwardToFrameKeepsTheStatusAfterAContinue(t *testing.T) {
	a := newTestApp(t)
	_, host := newRecordingFrame(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInsufficientStorage)
	})
	d, _ := a.device(model.Device{Host: host})
	srv := httptest.NewServer(a.e)
	defer srv.Close()

	req, err := http.NewRequest(http.MethodPost, srv.URL+framePath(d, "/api/upload"), strings.NewReader("bytes"))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Expect", "100-continue")
	resp, err := http.DefaultTransport.RoundTrip(req)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusInsufficientStorage, resp.StatusCode)
}

func TestForwardToFrameSendsNoLoginToAnOpenFrame(t *testing.T) {
	a := newTestApp(t)
	f, host := newRecordingFrame(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "{}") })
	d, _ := a.device(model.Device{Host: host})

	assert.Equal(t, http.StatusOK, a.admin(http.MethodGet, framePath(d, "/api/time"), nil).Code)
	require.Len(t, f.got, 1)
	assert.Empty(t, f.got[0].Header.Get("Authorization"))
}

func TestForwardToFrameNeedsALogin(t *testing.T) {
	a := newTestApp(t)
	f, host := newRecordingFrame(t, func(w http.ResponseWriter, r *http.Request) {})
	d, token := a.device(model.Device{Host: host})

	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodGet, framePath(d, "/api/time"), nil, "").Code)
	assert.Equal(t, http.StatusForbidden, a.request(http.MethodGet, framePath(d, "/api/time"), nil, token).Code,
		"a frame's token is not the owner's login")
	assert.Empty(t, f.got)
}

func TestForwardToFrameOnlyToItsAPI(t *testing.T) {
	a := newTestApp(t)
	f, host := newRecordingFrame(t, func(w http.ResponseWriter, r *http.Request) {})
	d, _ := a.device(model.Device{Host: host})

	for _, path := range []string{"/", "/index.html", "/api/../index.html", "/api/%2e%2e/index.html", "//api/time"} {
		assert.Equal(t, http.StatusNotFound, a.admin(http.MethodGet, framePath(d, path), nil).Code, path)
	}
	assert.Equal(t, http.StatusNotFound,
		a.admin(http.MethodGet, framePath(model.Device{ID: d.ID + 7}, "/api/time"), nil).Code)
	assert.Empty(t, f.got)
}

// Neither may look like the caller's login having ended.
func TestForwardToFrameRefusals(t *testing.T) {
	a := newTestApp(t)
	status := http.StatusUnauthorized
	_, host := newRecordingFrame(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(status)
		io.WriteString(w, "its words")
	})
	d, _ := a.device(model.Device{Host: host, HTTPPassword: "old"})

	rec := a.admin(http.MethodGet, framePath(d, "/api/config"), nil)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, frameAuthRequiredCode, codeOf(t, rec))
	assert.True(t, a.reload(d).AuthRequired)
	rec = a.admin(http.MethodPatch, framePath(d, "/api/config"), `{"http_password":"new"}`)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, frameAuthRequiredCode, codeOf(t, rec))

	for _, status = range []int{http.StatusTooManyRequests, http.StatusNotFound, http.StatusServiceUnavailable} {
		rec = a.admin(http.MethodGet, framePath(d, "/api/config"), nil)
		assert.Equal(t, status, rec.Code)
		assert.Equal(t, "30", rec.Header().Get("Retry-After"))
		assert.Equal(t, "its words", rec.Body.String())
	}
}

func TestForwardToFrameTellsUnreachableFromUnanswered(t *testing.T) {
	a := newTestApp(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	gone := l.Addr().String()
	l.Close()
	d, _ := a.device(model.Device{Host: gone})
	rec := a.admin(http.MethodPost, framePath(d, "/api/rotate"), nil)
	assert.Equal(t, http.StatusBadGateway, rec.Code)
	assert.Equal(t, frameUnreachableCode, codeOf(t, rec))
	rec = a.admin(http.MethodPatch, framePath(d, "/api/config"), `{"http_password":"new"}`)
	assert.Equal(t, http.StatusBadGateway, rec.Code)
	assert.Equal(t, frameUnreachableCode, codeOf(t, rec), "the app wakes the frame and tries again")
	assert.Empty(t, a.reload(d).HTTPPassword)

	_, host := newRecordingFrame(t, func(w http.ResponseWriter, r *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
	})
	d, _ = a.device(model.Device{Host: host})
	rec = a.admin(http.MethodPost, framePath(d, "/api/rotate"), nil)
	assert.Equal(t, http.StatusBadGateway, rec.Code)
	assert.Equal(t, frameNoAnswerCode, codeOf(t, rec), "the frame may have done it")

	d, _ = a.device(model.Device{})
	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodGet, framePath(d, "/api/time"), nil).Code)
}

// A change of the password waits for the requests that go out with it, and
// every other request to the frame for that change.
func TestForwardToFrameHoldsThePasswordOnlyWhileItIsUsed(t *testing.T) {
	a := newTestApp(t)
	arrived, finished := make(chan struct{}), make(chan struct{})
	finish := sync.OnceFunc(func() { close(finished) })
	_, host := newRecordingFrame(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/upload" {
			return // The check of a password that is stored
		}
		w.(http.Flusher).Flush()
		close(arrived)
		<-finished
	})
	d, _ := a.device(model.Device{Host: host})
	srv := httptest.NewServer(a.e)
	defer srv.Close()

	free := func(during string) {
		t.Helper()
		done := make(chan error, 1)
		go func() {
			_, err := a.devices.deviceService.SetHTTPPassword(d.ID, "")
			done <- err
		}()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Fatal("the password is held while " + during)
		}
	}

	// A phone that sends its request slowly
	body, slow := io.Pipe()
	defer slow.Close()
	defer finish()
	req, err := http.NewRequest(http.MethodPost, srv.URL+framePath(d, "/api/upload"), body)
	require.NoError(t, err)
	req.ContentLength = 5
	req.Header.Set("Authorization", "Bearer "+a.token)
	answered := make(chan error, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		answered <- err
	}()
	_, err = io.WriteString(slow, "by")
	require.NoError(t, err)
	free("the phone sends")
	_, err = io.WriteString(slow, "tes")
	require.NoError(t, err)
	slow.Close()
	<-arrived
	free("the answer is passed on")
	finish()
	require.NoError(t, <-answered)
}

// The server would be locked out of a frame whose password changed through it
// without its knowing.
func TestForwardedPasswordChangeIsLearned(t *testing.T) {
	a := newTestApp(t)
	password := "old"
	f, host := newRecordingFrame(t, func(w http.ResponseWriter, r *http.Request) {
		if _, given, _ := r.BasicAuth(); given != password {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPatch {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if to, ok := body["http_password"].(string); ok {
				password = to
			}
		}
		fmt.Fprintf(w, `{"http_auth_enabled":%v}`, password != "")
	})
	d, _ := a.device(model.Device{Host: host, HTTPPassword: "old"})

	rec := a.admin(http.MethodPatch, framePath(d, "/api/config"), map[string]any{"http_password": "new"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "new", password)
	assert.Equal(t, "new", a.reload(d).HTTPPassword)
	assert.Equal(t, http.StatusOK, a.admin(http.MethodGet, framePath(d, "/api/config"), nil).Code)

	sent := len(f.got)
	for _, body := range []string{
		`{"http_password":"x","device_name":"y"}`, `{"HTTP_PASSWORD":"x","device_name":"y"}`,
		`{"http_password":7}`, `{"http_password":null}`,
	} {
		assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPatch, framePath(d, "/api/config"), body).Code, body)
	}
	assert.Len(t, f.got, sent)

	rec = a.admin(http.MethodPatch, framePath(d, "/api/config"), `{"device_name":"Hall"}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, `{"device_name":"Hall"}`, f.bodies[len(f.bodies)-1], "other settings go to the frame as they are")
}
