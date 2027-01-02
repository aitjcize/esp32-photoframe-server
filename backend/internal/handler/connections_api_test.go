package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil))
	return b.Bytes()
}

// fakeImmich is an Immich server with one album of two photos and one
// favorite, answering only the API key "immich-key".
func fakeImmich(t *testing.T) *httptest.Server {
	t.Helper()
	return fakeImmichWith(t, func() []byte { return nil })
}

// fakeImmichWith answers photos with instead's bytes when it has any.
func fakeImmichWith(t *testing.T, instead func() []byte) *httptest.Server {
	t.Helper()
	photo, preview := jpegBytes(t, 120, 80), jpegBytes(t, 240, 160)
	asset := func(id string) map[string]any {
		return map[string]any{
			"id": id, "type": "IMAGE", "originalFileName": id + ".jpg",
			"localDateTime": "2024-05-06T07:08:09.000Z",
			"exifInfo":      map[string]any{"exifImageWidth": 120, "exifImageHeight": 80},
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "immich-key" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"message":"Invalid API key"}`))
			return
		}
		switch {
		case r.URL.Path == "/api/users/me":
			w.Write([]byte(`{"id":"u1"}`))
		case r.URL.Path == "/api/albums":
			w.Write([]byte(`[{"id":"al1","albumName":"Trip","assetCount":2}]`))
		case r.URL.Path == "/api/albums/al1":
			json.NewEncoder(w).Encode(map[string]any{
				"id": "al1", "albumName": "Trip", "assetCount": 2, "assets": []any{asset("a1"), asset("a2")},
			})
		case r.URL.Path == "/api/search/metadata":
			json.NewEncoder(w).Encode(map[string]any{"assets": map[string]any{"items": []any{asset("fav1")}, "nextPage": nil}})
		case r.URL.Query().Get("size") == "preview":
			w.Write(preview)
		case strings.HasPrefix(r.URL.Path, "/api/assets/"):
			if other := instead(); other != nil {
				w.Write(other)
				return
			}
			w.Write(photo)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (a *testApp) createConnection(body map[string]any) map[string]any {
	a.t.Helper()
	rec := a.admin(http.MethodPost, "/api/connections", body)
	require.Equal(a.t, http.StatusCreated, rec.Code, rec.Body.String())
	return decodeJSON[map[string]any](a.t, rec)
}

func idOf(v map[string]any) uint { return uint(v["id"].(float64)) }

func TestImmichConnectionEndToEnd(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	immich := fakeImmich(t)

	conn := a.createConnection(map[string]any{
		"source": model.SourceImmich,
		"config": map[string]any{"url": immich.URL + "/", "api_key": "immich-key", "memory_mode": "bogus"},
	})
	id := idOf(conn)
	assert.Equal(t, "Immich", conn["name"], "defaults to the source's name")
	assert.Equal(t, true, conn["connected"])
	cfg := conn["config"].(map[string]any)
	assert.Equal(t, immich.URL, cfg["url"], "the trailing slash is trimmed")
	assert.Equal(t, true, cfg["has_api_key"])
	assert.Equal(t, "all", cfg["memory_mode"], "unknown memory modes become all")
	assert.Equal(t, float64(60), cfg["auto_sync_interval_minutes"])
	body, _ := json.Marshal(conn)
	assert.NotContains(t, string(body), "immich-key", "the key never leaves the server")

	base := fmt.Sprintf("/api/connections/%d", id)
	rec := a.admin(http.MethodPost, base+"/test", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = a.admin(http.MethodGet, base+"/remote-albums", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `[{"id":"al1","albumName":"Trip","assetCount":2}]`, rec.Body.String())

	rec = a.admin(http.MethodPost, base+"/sync-albums", map[string]any{"album_ids": []string{"al1"}, "favorites": true})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = a.admin(http.MethodGet, fmt.Sprintf("/api/albums?connection_id=%d&synced=true", id), nil)
	albums := decodeJSON[[]model.Album](t, rec)
	var names []string
	for _, al := range albums {
		names = append(names, al.Name)
	}
	assert.ElementsMatch(t, []string{"Trip", "Favorites"}, names)

	rec = a.admin(http.MethodPost, base+"/sync", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	count := func() float64 {
		rec := a.admin(http.MethodGet, base+"/count", nil)
		require.Equal(t, http.StatusOK, rec.Code)
		return decodeJSON[map[string]any](t, rec)["count"].(float64)
	}
	eventually(t, func() bool { return count() == 3 }, "three photos imported")
	// It still has to finish once the last photo is in
	var state map[string]any
	eventually(t, func() bool {
		rec := a.admin(http.MethodGet, base+"/sync-status", nil)
		require.Equal(t, http.StatusOK, rec.Code)
		state = decodeJSON[map[string]any](t, rec)
		return state["running"] == false
	}, "the sync ends")
	assert.Equal(t, map[string]any{"running": false, "last_error": ""}, state)

	// The gallery proxies an Immich thumbnail.
	var img model.Image
	require.NoError(t, a.db.Where("source = ? AND external_id = ?", model.SourceImmich, "a1").First(&img).Error)
	rec = a.admin(http.MethodGet, fmt.Sprintf("/api/gallery/thumbnail/%d", img.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "image/jpeg", rec.Header().Get("Content-Type"))
	assert.Equal(t, 120, jpegWidth(t, rec.Body.Bytes()))
	rec = a.admin(http.MethodGet, fmt.Sprintf("/api/gallery/thumbnail/%d?size=large", img.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, 240, jpegWidth(t, rec.Body.Bytes()))

	// A frame bound to the connection is served one of its photos.
	_, tok := a.device(model.Device{Source: model.SourceImmich, ImageConnectionID: &id, Width: 64, Height: 40})
	rec = a.request(http.MethodGet, "/image", nil, tok)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, image.Rect(0, 0, 64, 40), decodePNG(t, rec.Body.Bytes()).Bounds())

	// A frame drawing from it blocks deleting the connection.
	rec = a.admin(http.MethodDelete, base, nil)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())

	rec = a.admin(http.MethodPost, base+"/clear", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, float64(0), count())
}

// Clients keep a thumbnail for a day, so what isn't one must not pass as one.
func TestAThumbnailIsNeverSomethingElse(t *testing.T) {
	a := newTestApp(t)
	var other []byte
	im := fakeImmichWith(t, func() []byte { return other })
	id := idOf(a.createConnection(map[string]any{
		"source": model.SourceImmich, "config": map[string]any{"url": im.URL, "api_key": "immich-key"},
	}))
	img := model.Image{Source: model.SourceImmich, ExternalID: "a1", ConnectionID: &id}
	require.NoError(t, a.db.Create(&img).Error)
	path := fmt.Sprintf("/api/gallery/thumbnail/%d", img.ID)

	for _, body := range []string{`{"success":false}`, "<html>login</html>"} {
		other = []byte(body)
		rec := a.admin(http.MethodGet, path, nil)
		assert.Equal(t, http.StatusBadGateway, rec.Code)
		assert.Empty(t, rec.Header().Get("Cache-Control"))
	}
	other = nil
	rec := a.admin(http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Header().Get("Cache-Control"), "max-age")
}

func TestImmichConnectionRejectsABadKey(t *testing.T) {
	a := newTestApp(t)
	immich := fakeImmich(t)
	id := idOf(a.createConnection(map[string]any{
		"source": model.SourceImmich, "name": "Wrong",
		"config": map[string]any{"url": immich.URL, "api_key": "nope"},
	}))
	rec := a.admin(http.MethodPost, fmt.Sprintf("/api/connections/%d/test", id), nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	rec = a.admin(http.MethodGet, fmt.Sprintf("/api/connections/%d/remote-albums", id), nil)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestConnectionUpdateKeepsSecretsUnlessTheServerMoves(t *testing.T) {
	a := newTestApp(t)
	id := idOf(a.createConnection(map[string]any{
		"source": model.SourceImmich, "name": "NAS",
		"config": map[string]any{"url": "http://nas:2283", "api_key": "k1", "auto_sync_interval_minutes": "15"},
	}))
	path := fmt.Sprintf("/api/connections/%d", id)
	stored := func() model.ImmichConfig {
		c, err := a.conns.Store().Get(id)
		require.NoError(t, err)
		return c.ImmichConfig()
	}
	assert.Equal(t, 15, stored().AutoSyncIntervalMinutes, "numeric strings are accepted")

	// Rename and toggle without resending the key: it stays.
	rec := a.admin(http.MethodPut, path, map[string]any{
		"name": "Home NAS", "enabled": false,
		"config": map[string]any{"api_key": "", "auto_sync_enabled": "true", "memory_mode": "latest"},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeJSON[map[string]any](t, rec)
	assert.Equal(t, "Home NAS", got["name"])
	assert.Equal(t, false, got["enabled"])
	assert.Equal(t, "k1", stored().APIKey)
	assert.True(t, stored().AutoSyncEnabled)
	assert.Equal(t, "latest", stored().MemoryMode)

	// The same server on another path keeps it too.
	rec = a.admin(http.MethodPut, path, map[string]any{"config": map[string]any{"url": "http://NAS:2283/immich"}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "k1", stored().APIKey)

	// Another server needs the key again.
	rec = a.admin(http.MethodPut, path, map[string]any{"config": map[string]any{"url": "http://evil:2283"}})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "enter the API key again")
	assert.Equal(t, "http://NAS:2283/immich", stored().URL, "a refused edit changes nothing")

	rec = a.admin(http.MethodPut, path, map[string]any{"config": map[string]any{"url": "http://other:2283", "api_key": "k2"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "k2", stored().APIKey)
}

func TestConnectionCRUDErrors(t *testing.T) {
	a := newTestApp(t)
	cases := []struct {
		name   string
		method string
		path   string
		body   any
		want   int
	}{
		{"unknown source", http.MethodPost, "/api/connections", map[string]any{"source": "flickr"}, http.StatusBadRequest},
		{"malformed create", http.MethodPost, "/api/connections", "{", http.StatusBadRequest},
		{"bad id", http.MethodGet, "/api/connections/abc", nil, http.StatusBadRequest},
		{"zero id", http.MethodGet, "/api/connections/0", nil, http.StatusBadRequest},
		{"missing", http.MethodGet, "/api/connections/999", nil, http.StatusNotFound},
		{"update missing", http.MethodPut, "/api/connections/999", map[string]any{"name": "x"}, http.StatusNotFound},
		{"delete missing", http.MethodDelete, "/api/connections/999", nil, http.StatusNotFound},
		{"delete bad id", http.MethodDelete, "/api/connections/x", nil, http.StatusBadRequest},
		{"sync missing", http.MethodPost, "/api/connections/999/sync", nil, http.StatusNotFound},
		{"count bad id", http.MethodGet, "/api/connections/x/count", nil, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, a.admin(tc.method, tc.path, tc.body).Code)
		})
	}
}

func TestListConnectionsFiltersBySourceAndRedacts(t *testing.T) {
	a := newTestApp(t)
	a.createConnection(map[string]any{"source": model.SourceSynologyPhotos, "config": map[string]any{"url": "https://nas:5001", "account": "me", "password": "  spaced pw  ", "skip_cert": true}})
	a.createConnection(map[string]any{"source": model.SourceUnsplash, "config": map[string]any{"api_key": "unsplash-secret", "randomize_results": true}})
	a.createConnection(map[string]any{"source": model.SourceGooglePhotos, "config": map[string]any{"anything": "ignored"}})

	rec := a.admin(http.MethodGet, "/api/connections", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	for _, secret := range []string{"spaced pw", "unsplash-secret"} {
		assert.NotContains(t, rec.Body.String(), secret)
	}
	all := decodeJSON[[]map[string]any](t, rec)
	require.Len(t, all, 3)
	bySource := map[string]map[string]any{}
	for _, c := range all {
		bySource[c["source"].(string)] = c
	}
	syno := bySource[model.SourceSynologyPhotos]
	assert.Equal(t, "Synology Photos", syno["name"])
	assert.Equal(t, false, syno["connected"], "no DSM session yet")
	assert.Equal(t, map[string]any{
		"url": "https://nas:5001", "account": "me", "has_password": true, "skip_cert": true,
		"auto_sync_enabled": false, "auto_sync_interval_minutes": float64(60),
	}, syno["config"])
	assert.Equal(t, true, bySource[model.SourceUnsplash]["connected"])
	assert.Equal(t, true, bySource[model.SourceUnsplash]["config"].(map[string]any)["randomize_results"])
	assert.Equal(t, map[string]any{"email": ""}, bySource[model.SourceGooglePhotos]["config"])
	assert.Equal(t, false, bySource[model.SourceGooglePhotos]["connected"])

	// The stored Synology password keeps its spaces.
	var row model.Connection
	require.NoError(t, a.db.Where("source = ?", model.SourceSynologyPhotos).First(&row).Error)
	assert.Equal(t, "  spaced pw  ", row.SynologyConfig().Password)

	rec = a.admin(http.MethodGet, "/api/connections?source=unsplash", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, decodeJSON[[]map[string]any](t, rec), 1)

	rec = a.admin(http.MethodGet, fmt.Sprintf("/api/connections/%d", row.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "me", decodeJSON[map[string]any](t, rec)["config"].(map[string]any)["account"])
}

// fakeDSM is a Synology DSM answering the account "me" with password "pw";
// the account "2fa" also needs the one-time code 123456.
type fakeDSM struct {
	srv     *httptest.Server
	mu      sync.Mutex
	logouts int
}

func newFakeDSM(t *testing.T) *fakeDSM {
	t.Helper()
	d := &fakeDSM{}
	photo := jpegBytes(t, 90, 60)
	d.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		q := r.Form
		switch {
		case r.URL.Path == "/webapi/auth.cgi" && q.Get("method") == "login":
			switch {
			case q.Get("passwd") != "pw":
				w.Write([]byte(`{"success":false,"error":{"code":400}}`))
			case q.Get("account") == "2fa" && q.Get("otp_code") != "123456":
				w.Write([]byte(`{"success":false,"error":{"code":403}}`))
			default:
				http.SetCookie(w, &http.Cookie{Name: "id", Value: "sid-1"})
				w.Write([]byte(`{"success":true,"data":{"sid":"sid-1","synotoken":"tok-1"}}`))
			}
		case r.URL.Path == "/webapi/auth.cgi":
			d.mu.Lock()
			d.logouts++
			d.mu.Unlock()
			w.Write([]byte(`{"success":true}`))
		case q.Get("api") == "SYNO.Foto.Browse.Album":
			w.Write([]byte(`{"success":true,"data":{"list":[{"id":5,"name":"Trip","passphrase":"link-pp"}]}}`))
		case q.Get("api") == "SYNO.Foto.Sharing.Misc":
			w.Write([]byte(`{"success":true,"data":{"list":[{"id":9,"name":"Shared","passphrase":"pp9"}]}}`))
		case q.Get("api") == "SYNO.Foto.Browse.Folder" && q.Get("id") == "":
			w.Write([]byte(`{"success":true,"data":{"list":[{"id":40,"name":"/2024","parent":1}]}}`))
		case q.Get("api") == "SYNO.Foto.Browse.Folder":
			w.Write([]byte(`{"success":true,"data":{"list":[]}}`))
		case q.Get("api") == "SYNO.Foto.Browse.Item":
			w.Write([]byte(`{"success":true,"data":{"list":[{"id":101,"filename":"a.jpg","type":"photo","time":1700000000,"additional":{"thumbnail":{"cache_key":"101_1"},"resolution":{"width":90,"height":60}}}]}}`))
		case q.Get("api") == `"SYNO.Foto.Thumbnail"`, q.Get("api") == "SYNO.Foto.Download":
			w.Write(photo)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(d.srv.Close)
	return d
}

func TestSynologyConnectionLoginAlbumsAndLogout(t *testing.T) {
	a := newTestApp(t)
	dsm := newFakeDSM(t)
	id := idOf(a.createConnection(map[string]any{
		"source": model.SourceSynologyPhotos,
		"config": map[string]any{"url": dsm.srv.URL, "account": "me", "password": "pw"},
	}))
	base := fmt.Sprintf("/api/connections/%d", id)

	rec := a.admin(http.MethodPost, base+"/test", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, true, decodeJSON[map[string]any](t, rec)["connected"], "the DSM session is stored")

	rec = a.admin(http.MethodGet, base+"/remote-albums", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	albums := decodeJSON[[]map[string]any](t, rec)
	require.Len(t, albums, 2)
	assert.Equal(t, "Trip", albums[0]["name"])
	assert.Equal(t, "", albums[0]["passphrase"], "an owned album's link passphrase is dropped")
	assert.Equal(t, "Shared", albums[1]["name"])
	assert.Equal(t, true, albums[1]["shared_with_me"])

	rec = a.admin(http.MethodPost, base+"/sync-albums", map[string]any{"album_ids": []string{"5", "9"}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var shared model.Album
	require.NoError(t, a.db.Where("connection_id = ? AND external_id = ?", id, "9").First(&shared).Error)
	assert.Equal(t, "Shared", shared.Name)
	assert.Equal(t, "pp9", shared.SharePassphrase)

	// Folders are listed by the id they are picked by, and picked with All
	rec = a.admin(http.MethodGet, base+"/remote-folders", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []map[string]any{{"id": "folder:40", "name": "/2024"}}, decodeJSON[[]map[string]any](t, rec))
	rec = a.admin(http.MethodPost, base+"/sync-albums", map[string]any{"album_ids": []string{"5", "folder:40"}, "all": true})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var enabled []model.Album
	require.NoError(t, a.db.Where("connection_id = ? AND sync_enabled = ?", id, true).Order("external_id").Find(&enabled).Error)
	require.Len(t, enabled, 3)
	assert.Equal(t, []string{"5", "__all__", "folder:40"}, []string{enabled[0].ExternalID, enabled[1].ExternalID, enabled[2].ExternalID})
	assert.Equal(t, "/2024", enabled[2].Name)
	assert.Equal(t, model.AlbumKindFolder, enabled[2].Kind)

	rec = a.admin(http.MethodPost, base+"/logout", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = a.admin(http.MethodGet, base, nil)
	assert.Equal(t, false, decodeJSON[map[string]any](t, rec)["connected"])
	dsm.mu.Lock()
	assert.Equal(t, 1, dsm.logouts)
	dsm.mu.Unlock()
}

func TestSynologyConnectionTwoFactorAndBadPassword(t *testing.T) {
	a := newTestApp(t)
	dsm := newFakeDSM(t)
	twoFA := idOf(a.createConnection(map[string]any{
		"source": model.SourceSynologyPhotos, "name": "2FA",
		"config": map[string]any{"url": dsm.srv.URL, "account": "2fa", "password": "pw"},
	}))
	path := fmt.Sprintf("/api/connections/%d/test", twoFA)

	rec := a.admin(http.MethodPost, path, nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "code: 403", "DSM asks for the one-time code")

	rec = a.admin(http.MethodPost, path, map[string]string{"otp_code": "000000"})
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	rec = a.admin(http.MethodPost, path, map[string]string{"otp_code": "123456"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, true, decodeJSON[map[string]any](t, rec)["connected"])

	// Changing the password drops the stored session so the next use logs in afresh.
	rec = a.admin(http.MethodPut, fmt.Sprintf("/api/connections/%d", twoFA), map[string]any{"config": map[string]any{"password": "new"}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, false, decodeJSON[map[string]any](t, rec)["connected"])

	wrong := idOf(a.createConnection(map[string]any{
		"source": model.SourceSynologyPhotos, "name": "Wrong",
		"config": map[string]any{"url": dsm.srv.URL, "account": "me", "password": "nope"},
	}))
	rec = a.admin(http.MethodPost, fmt.Sprintf("/api/connections/%d/test", wrong), nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "code: 400")
	rec = a.admin(http.MethodGet, fmt.Sprintf("/api/connections/%d/remote-albums", wrong), nil)
	assert.NotEqual(t, http.StatusOK, rec.Code)
}

func TestSynologyPhotosSyncAndThumbnail(t *testing.T) {
	a := newTestApp(t)
	dsm := newFakeDSM(t)
	id := idOf(a.createConnection(map[string]any{
		"source": model.SourceSynologyPhotos,
		"config": map[string]any{"url": dsm.srv.URL, "account": "me", "password": "pw"},
	}))
	base := fmt.Sprintf("/api/connections/%d", id)
	require.Equal(t, http.StatusOK, a.admin(http.MethodPost, base+"/sync-albums", map[string]any{"album_ids": []string{"5"}}).Code)
	require.Equal(t, http.StatusOK, a.admin(http.MethodPost, base+"/sync", nil).Code)
	eventually(t, func() bool {
		rec := a.admin(http.MethodGet, base+"/count", nil)
		return decodeJSON[map[string]any](t, rec)["count"] == float64(1)
	}, "the album's photo imported")

	var img model.Image
	require.NoError(t, a.db.Where("source = ?", model.SourceSynologyPhotos).First(&img).Error)
	assert.Equal(t, "101", img.ExternalID)
	rec := a.admin(http.MethodGet, fmt.Sprintf("/api/gallery/thumbnail/%d", img.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	_, err := jpeg.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	assert.NoError(t, err)
}

func TestConnectionActionsRefuseTheWrongSource(t *testing.T) {
	a := newTestApp(t)
	google := idOf(a.createConnection(map[string]any{"source": model.SourceGooglePhotos}))
	immich := idOf(a.createConnection(map[string]any{"source": model.SourceImmich, "config": map[string]any{"url": "http://127.0.0.1:1", "api_key": "k"}}))
	cal := idOf(a.createConnection(map[string]any{"source": model.SourceGoogleCalendar}))

	cases := []struct {
		name, method, path string
		want               int
		msg                string
	}{
		{"test a google account", http.MethodPost, fmt.Sprintf("/api/connections/%d/test", google), http.StatusBadRequest, "authorised through /google/login"},
		{"google remote albums", http.MethodGet, fmt.Sprintf("/api/connections/%d/remote-albums", google), http.StatusBadRequest, "unsupported source"},
		{"immich remote folders", http.MethodGet, fmt.Sprintf("/api/connections/%d/remote-folders", immich), http.StatusBadRequest, "only Synology connections have folders"},
		{"logout immich", http.MethodPost, fmt.Sprintf("/api/connections/%d/logout", immich), http.StatusBadRequest, "only Synology, Nextcloud and Google"},
		{"topics of immich", http.MethodGet, fmt.Sprintf("/api/connections/%d/topics", immich), http.StatusBadRequest, "not an Unsplash or Pexels connection"},
		{"picker on immich", http.MethodGet, fmt.Sprintf("/api/connections/%d/google/picker/session", immich), http.StatusBadRequest, "not a Google Photos connection"},
		{"picker on calendar", http.MethodGet, fmt.Sprintf("/api/connections/%d/google/picker/poll/s1", cal), http.StatusBadRequest, "not a Google Photos connection"},
		{"google login on immich", http.MethodGet, fmt.Sprintf("/api/connections/%d/google/login", immich), http.StatusBadRequest, "not a Google connection"},
		{"calendars of photos account", http.MethodGet, fmt.Sprintf("/api/connections/%d/calendars", google), http.StatusBadRequest, "not a Google Calendar connection"},
		{"calendars before sign-in", http.MethodGet, fmt.Sprintf("/api/connections/%d/calendars", cal), http.StatusBadRequest, ""},
		{"picker progress unknown", http.MethodGet, fmt.Sprintf("/api/connections/%d/google/picker/progress/nope", google), http.StatusNotFound, "session not found"},
		{"topics missing", http.MethodGet, "/api/connections/999/topics", http.StatusNotFound, "connection not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := a.admin(tc.method, tc.path, nil)
			assert.Equal(t, tc.want, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), tc.msg)
		})
	}
}

func TestGoogleLoginNeedsOAuthCredentialsThenRedirectsBack(t *testing.T) {
	a := newTestApp(t)
	id := idOf(a.createConnection(map[string]any{"source": model.SourceGooglePhotos}))
	path := fmt.Sprintf("/api/connections/%d/google/login", id)

	rec := a.admin(http.MethodGet, path, nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "no OAuth app configured")

	require.NoError(t, a.settings.Set("google_client_id", "cid"))
	require.NoError(t, a.settings.Set("google_client_secret", "csecret"))
	rec = a.admin(http.MethodGet, path, nil, "X-Forwarded-Proto", "https")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	u := decodeJSON[map[string]string](t, rec)["url"]
	assert.Contains(t, u, "client_id=cid")
	assert.Contains(t, u, "redirect_uri=https%3A%2F%2Fexample.com%2Fapi%2Fauth%2Fgoogle%2Fcallback")

	// The callback is public but only completes a sign-in it issued.
	rec = a.request(http.MethodGet, "/api/auth/google/callback?state=x", nil, "")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "code is required")
	rec = a.request(http.MethodGet, "/api/auth/google/callback?code=c&state=forged", nil, "")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "expired")
}

func TestTopicConnectionTopics(t *testing.T) {
	a := newTestApp(t)
	id := idOf(a.createConnection(map[string]any{"source": model.SourcePexels, "config": map[string]any{"api_key": "pk"}}))
	path := fmt.Sprintf("/api/connections/%d/topics", id)

	rec := a.admin(http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"topics":[]}`, rec.Body.String())

	rec = a.admin(http.MethodPost, path, map[string]any{"topics": []string{"ocean", "forest"}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.ElementsMatch(t, []string{"ocean", "forest"}, decodeJSON[map[string][]string](t, rec)["topics"])

	rec = a.admin(http.MethodPost, path, map[string]any{"topics": []string{"ocean"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []string{"ocean"}, decodeJSON[map[string][]string](t, rec)["topics"])

	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPost, path, "{").Code)
}

func TestTopicConnectionSearchesThroughAFakeAPI(t *testing.T) {
	a := newTestApp(t)
	img := jpegBytes(t, 64, 40)
	var api *httptest.Server
	api = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search/photos":
			assert.Equal(t, "Client-ID uk", r.Header.Get("Authorization"))
			fmt.Fprintf(w, `{"total":1,"results":[{"id":"u1","width":64,"height":40,"urls":{"raw":"%s/raw/u1?x=1"},"user":{"name":"Ann"}}]}`, api.URL)
		case strings.HasPrefix(r.URL.Path, "/raw/"):
			w.Write(img)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	blockExternalHTTP(t, map[string]*httptest.Server{"api.unsplash.com": api})

	id := idOf(a.createConnection(map[string]any{"source": model.SourceUnsplash, "config": map[string]any{"api_key": "uk"}}))
	base := fmt.Sprintf("/api/connections/%d", id)
	rec := a.admin(http.MethodPost, base+"/test", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	require.Equal(t, http.StatusOK, a.admin(http.MethodPost, base+"/topics", map[string]any{"topics": []string{"lake"}}).Code)
	require.Equal(t, http.StatusOK, a.admin(http.MethodPost, base+"/sync", nil).Code)
	eventually(t, func() bool {
		rec := a.admin(http.MethodGet, base+"/count", nil)
		return decodeJSON[map[string]any](t, rec)["count"] == float64(1)
	}, "the topic's photo imported")

	var photo model.Image
	require.NoError(t, a.db.Where("source = ?", model.SourceUnsplash).First(&photo).Error)
	assert.Equal(t, "Photo by Ann on Unsplash", photo.Caption)
	assert.True(t, strings.HasPrefix(photo.FilePath, api.URL+"/raw/u1"))
}
