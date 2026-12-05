package handler

import (
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// fakeNextcloud is a Nextcloud with the Memories app: Login Flow v2 hands
// out a new app password for alice each time access is granted, and the
// Memories API holds one album "alice/Trip" with one photo (file 11).
type fakeNextcloud struct {
	t   *testing.T
	srv *httptest.Server

	mu       sync.Mutex
	loginURL string          // what the flow returns as the login page
	granted  bool            // the user granted access in the browser
	issued   int             // app passwords handed out
	valid    map[string]bool // app passwords not revoked
	revoked  []string
	preview  []byte
	ctype    string // preview Content-Type header
}

func newFakeNextcloud(t *testing.T) *fakeNextcloud {
	t.Helper()
	f := &fakeNextcloud{t: t, valid: map[string]bool{}, preview: jpegBytes(t, 32, 24), ctype: "image/jpeg"}
	photo := jpegBytes(t, 120, 80)
	const api = "/index.php/apps/memories/api"
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.URL.Path {
		case "/index.php/login/v2":
			login := f.loginURL
			if login == "" {
				login = f.srv.URL + "/login/v2/flow/abc"
			}
			fmt.Fprintf(w, `{"poll":{"token":"tok","endpoint":"http://unreachable/poll"},"login":%q}`, login)
			return
		case "/index.php/login/v2/poll":
			if !f.granted || r.FormValue("token") != "tok" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			f.granted = false
			f.issued++
			pw := fmt.Sprintf("app-pw-%d", f.issued)
			f.valid[pw] = true
			fmt.Fprintf(w, `{"server":%q,"loginName":"alice","appPassword":%q}`, f.srv.URL, pw)
			return
		}
		user, pass, _ := r.BasicAuth()
		if user != "alice" || !f.valid[pass] {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/ocs/v2.php/core/apppassword" && r.Method == http.MethodDelete:
			delete(f.valid, pass)
			f.revoked = append(f.revoked, pass)
		case r.URL.Path == "/ocs/v2.php/cloud/user":
			w.Write([]byte(`{"ocs":{"data":{"id":"alice"}}}`))
		case r.URL.Path == api+"/clusters/albums":
			w.Write([]byte(`[{"album_id":1,"cluster_id":"alice/Trip","name":"Trip","user":"alice","count":1}]`))
		case r.URL.Path == api+"/days":
			w.Write([]byte(`[{"dayid":19000,"count":1}]`))
		case strings.HasPrefix(r.URL.Path, api+"/days/"):
			w.Write([]byte(`[{"fileid":11,"basename":"a.jpg","mimetype":"image/jpeg","dayid":19000,"w":120,"h":80}]`))
		case strings.HasPrefix(r.URL.Path, api+"/image/preview/"):
			w.Header().Set("Content-Type", f.ctype)
			w.Write(f.preview)
		case strings.HasPrefix(r.URL.Path, api+"/image/decodable/"):
			w.Write(photo)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeNextcloud) setPreview(b []byte, ctype string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.preview, f.ctype = b, ctype
}

// signedIn stores credentials the fake accepts, as a finished login would.
func (a *testApp) nextcloudSignedIn(f *fakeNextcloud, id uint) string {
	a.t.Helper()
	f.mu.Lock()
	f.issued++
	pw := fmt.Sprintf("app-pw-%d", f.issued)
	f.valid[pw] = true
	f.mu.Unlock()
	c, err := a.conns.Store().Get(id)
	require.NoError(a.t, err)
	cfg := c.NextcloudConfig()
	cfg.Username, cfg.AppPassword = "alice", pw
	require.NoError(a.t, c.EncodeConfig(cfg))
	require.NoError(a.t, a.conns.Store().Update(&c))
	a.conns.Updated(id)
	return pw
}

// nextcloudWithPhoto is a signed-in connection with the album synced.
func (a *testApp) nextcloudWithPhoto(f *fakeNextcloud) (uint, model.Image) {
	a.t.Helper()
	id := idOf(a.createConnection(map[string]any{
		"source": model.SourceNextcloudMemories, "config": map[string]any{"url": f.srv.URL},
	}))
	a.nextcloudSignedIn(f, id)
	base := fmt.Sprintf("/api/connections/%d", id)
	rec := a.admin(http.MethodPost, base+"/sync-albums", map[string]any{"album_ids": []string{"1"}})
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	rec = a.admin(http.MethodPost, base+"/sync", nil)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	var img model.Image
	eventually(a.t, func() bool {
		var n int64
		a.db.Model(&model.Image{}).Where("source = ? AND external_id = ?", model.SourceNextcloudMemories, "11").Count(&n)
		return n == 1
	}, "the photo is synced")
	require.NoError(a.t, a.db.Where("source = ? AND external_id = ?", model.SourceNextcloudMemories, "11").First(&img).Error)
	return id, img
}

// The gallery serves a Nextcloud preview from the dashboard's origin only
// when it is an image: an HTML answer would run as the dashboard.
func TestNextcloudThumbnailIsServedOnlyAsAnImage(t *testing.T) {
	a := newTestApp(t)
	f := newFakeNextcloud(t)
	_, img := a.nextcloudWithPhoto(f)
	path := fmt.Sprintf("/api/gallery/thumbnail/%d", img.ID)

	rec := a.admin(http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "image/jpeg", rec.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))

	f.setPreview([]byte("<html><script>alert(localStorage.token)</script></html>"), "image/jpeg")
	rec = a.admin(http.MethodGet, path, nil)
	assert.Equal(t, http.StatusBadGateway, rec.Code)
	assert.NotContains(t, rec.Body.String(), "<script>")
	assert.NotContains(t, rec.Header().Get("Content-Type"), "text/html")

	f.setPreview(nil, "image/jpeg")
	f.mu.Lock()
	f.valid = map[string]bool{} // credentials revoked on the Nextcloud
	f.mu.Unlock()
	rec = a.admin(http.MethodGet, path, nil)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

// A login page the dashboard would open as script is refused.
func TestNextcloudLoginRefusesAJavascriptLoginURL(t *testing.T) {
	a := newTestApp(t)
	f := newFakeNextcloud(t)
	f.loginURL = "javascript:fetch('//evil/'+localStorage.token)"
	id := idOf(a.createConnection(map[string]any{
		"source": model.SourceNextcloudMemories, "config": map[string]any{"url": f.srv.URL},
	}))
	path := fmt.Sprintf("/api/connections/%d/nextcloud/login", id)
	rec := a.admin(http.MethodPost, path, nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.NotContains(t, rec.Body.String(), "javascript:")
	rec = a.admin(http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"state":"idle"}`, rec.Body.String())
}

func (f *fakeNextcloud) revokedList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.revoked...)
}

// Moving the connection to another URL or deleting it revokes the app
// password on the Nextcloud that issued it.
func TestNextcloudAppPasswordsAreRevokedWhenDropped(t *testing.T) {
	a := newTestApp(t)
	f := newFakeNextcloud(t)
	create := func() (uint, string) {
		id := idOf(a.createConnection(map[string]any{
			"source": model.SourceNextcloudMemories, "config": map[string]any{"url": f.srv.URL},
		}))
		return id, a.nextcloudSignedIn(f, id)
	}

	id, pw := create()
	rec := a.admin(http.MethodPut, fmt.Sprintf("/api/connections/%d", id), map[string]any{
		"config": map[string]any{"url": "http://127.0.0.1:1/nextcloud"},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	eventually(t, func() bool { return len(f.revokedList()) == 1 }, "revoked after the URL change")
	assert.Equal(t, []string{pw}, f.revokedList())

	// A rename keeps the credentials.
	id, pw = create()
	rec = a.admin(http.MethodPut, fmt.Sprintf("/api/connections/%d", id), map[string]any{
		"name": "Family", "config": map[string]any{"url": f.srv.URL + "/", "auto_sync_enabled": true},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, true, decodeJSON[map[string]any](t, rec)["connected"])

	rec = a.admin(http.MethodDelete, fmt.Sprintf("/api/connections/%d", id), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	eventually(t, func() bool { return len(f.revokedList()) == 2 }, "revoked after the delete")
	assert.Equal(t, pw, f.revokedList()[1])
}

func (f *fakeNextcloud) grant() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.granted = true
}

// The whole life of a Nextcloud connection over the API: sign-in through
// the login flow, albums, sync, serving and pushing a photo, sign-out.
func TestNextcloudConnectionEndToEnd(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	f := newFakeNextcloud(t)

	// Credentials can't be set through the API, only by the login flow.
	conn := a.createConnection(map[string]any{
		"source": model.SourceNextcloudMemories,
		"config": map[string]any{"url": f.srv.URL + "/", "username": "mallory", "app_password": "planted", "memory_mode": "bogus"},
	})
	id := idOf(conn)
	assert.Equal(t, "Nextcloud Memories", conn["name"])
	assert.Equal(t, false, conn["connected"])
	cfg := conn["config"].(map[string]any)
	assert.Equal(t, f.srv.URL, cfg["url"])
	assert.Equal(t, "", cfg["username"])
	assert.Equal(t, false, cfg["has_app_password"])
	assert.Equal(t, "all", cfg["memory_mode"])

	base := fmt.Sprintf("/api/connections/%d", id)
	rec := a.admin(http.MethodGet, base+"/nextcloud/login", nil)
	assert.JSONEq(t, `{"state":"idle"}`, rec.Body.String())
	rec = a.admin(http.MethodPost, base+"/nextcloud/login", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, f.srv.URL+"/login/v2/flow/abc", decodeJSON[map[string]string](t, rec)["login_url"])
	rec = a.admin(http.MethodGet, base+"/nextcloud/login", nil)
	assert.Equal(t, "pending", decodeJSON[map[string]any](t, rec)["state"])

	f.grant()
	eventually(t, func() bool {
		rec := a.admin(http.MethodGet, base+"/nextcloud/login", nil)
		return decodeJSON[map[string]any](t, rec)["state"] == "done"
	}, "the login flow completes")
	rec = a.admin(http.MethodGet, base, nil)
	got := decodeJSON[map[string]any](t, rec)
	assert.Equal(t, true, got["connected"])
	assert.Equal(t, "alice", got["config"].(map[string]any)["username"])
	assert.NotContains(t, rec.Body.String(), "app-pw-", "the app password never leaves the server")

	rec = a.admin(http.MethodPost, base+"/test", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = a.admin(http.MethodGet, base+"/remote-albums", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `[{"id":"1","name":"Trip","owner":"alice","count":1,"shared_with_me":false}]`, rec.Body.String())

	rec = a.admin(http.MethodPost, base+"/sync-albums", map[string]any{"album_ids": []string{"1"}, "favorites": true})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = a.admin(http.MethodPost, base+"/sync", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	count := func() float64 {
		rec := a.admin(http.MethodGet, base+"/count", nil)
		return decodeJSON[map[string]any](t, rec)["count"].(float64)
	}
	eventually(t, func() bool { return count() == 1 }, "the photo is imported once")
	eventually(t, func() bool {
		rec := a.admin(http.MethodGet, base+"/sync-status", nil)
		return decodeJSON[map[string]any](t, rec)["running"] == false
	}, "the sync finishes")

	// Dated by its day, a local date shown as is wherever the frame is.
	var img model.Image
	require.NoError(t, a.db.Where("source = ? AND external_id = ?", model.SourceNextcloudMemories, "11").First(&img).Error)
	require.NotNil(t, img.PhotoTakenAt)
	assert.Equal(t, "2022-01-08", img.PhotoTakenAt.UTC().Format("2006-01-02"))
	assert.True(t, img.PhotoDateLocal)

	// Synced, the connection can't move to another server.
	rec = a.admin(http.MethodPut, base, map[string]any{"config": map[string]any{"url": "https://other.example"}})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "add a new connection")

	// A frame bound to the connection is served its photo, and can be
	// pushed it.
	frame := newFakeFrame(t, `{"device_name":"F","width":64,"height":40,"version":"2.20.0"}`)
	d, tok := a.device(model.Device{Host: hostOf(frame.srv), Source: model.SourceNextcloudMemories, ImageConnectionID: &id, Width: 64, Height: 40, ShowPhotoDate: true})
	rec = a.request(http.MethodGet, "/image", nil, tok)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, image.Rect(0, 0, 64, 40), decodePNG(t, rec.Body.Bytes()).Bounds())
	rec = a.admin(http.MethodPost, fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": img.ID})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, frame.pushed(), 1)

	// The album the frame is limited to can't be deselected.
	rec = a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/albums", d.ID), map[string]any{"source": model.SourceNextcloudMemories, "album_ids": []uint{albumID(t, a, id, "1")}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = a.admin(http.MethodPost, base+"/sync-albums", map[string]any{"favorites": true})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())

	// Signing out revokes the app password and forgets it.
	rec = a.admin(http.MethodPost, base+"/logout", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []string{"app-pw-1"}, f.revokedList())
	rec = a.admin(http.MethodGet, base, nil)
	assert.Equal(t, false, decodeJSON[map[string]any](t, rec)["connected"])
	rec = a.admin(http.MethodGet, base+"/remote-albums", nil)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	rec = a.admin(http.MethodPost, base+"/test", nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func albumID(t *testing.T, a *testApp, connID uint, ext string) uint {
	t.Helper()
	var al model.Album
	require.NoError(t, a.db.Where("connection_id = ? AND external_id = ?", connID, ext).First(&al).Error)
	return al.ID
}

// Credentials the Nextcloud no longer accepts read as 401 for the picker.
func TestNextcloudRemoteAlbumsReportsRevokedCredentials(t *testing.T) {
	a := newTestApp(t)
	f := newFakeNextcloud(t)
	id := idOf(a.createConnection(map[string]any{
		"source": model.SourceNextcloudMemories, "config": map[string]any{"url": f.srv.URL},
	}))
	a.nextcloudSignedIn(f, id)
	f.mu.Lock()
	f.valid = map[string]bool{}
	f.mu.Unlock()
	rec := a.admin(http.MethodGet, fmt.Sprintf("/api/connections/%d/remote-albums", id), nil)
	assert.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	rec = a.admin(http.MethodPost, fmt.Sprintf("/api/connections/%d/test", id), nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "invalid username or app password")
}

func TestNextcloudLoginRoutesRefuseOtherConnections(t *testing.T) {
	a := newTestApp(t)
	immich := idOf(a.createConnection(map[string]any{"source": model.SourceImmich, "config": map[string]any{"url": "http://127.0.0.1:1", "api_key": "k"}}))
	blank := idOf(a.createConnection(map[string]any{"source": model.SourceNextcloudMemories}))
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		rec := a.admin(method, fmt.Sprintf("/api/connections/%d/nextcloud/login", immich), nil)
		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Contains(t, rec.Body.String(), "not a Nextcloud Memories connection")
		rec = a.admin(method, "/api/connections/999/nextcloud/login", nil)
		assert.Equal(t, http.StatusNotFound, rec.Code)
	}
	rec := a.admin(http.MethodPost, fmt.Sprintf("/api/connections/%d/nextcloud/login", blank), nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "enter the Nextcloud URL first")
}
