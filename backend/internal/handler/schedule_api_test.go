package handler

import (
	"fmt"
	"image"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
)

const morningID = "0a1b2c3d"

func schedulePath(d model.Device, sid string) string {
	return fmt.Sprintf("/api/devices/%d/schedules/%s", d.ID, sid)
}

func (a *testApp) bindings(d model.Device) []model.DeviceScheduleBinding {
	a.t.Helper()
	rec := a.admin(http.MethodGet, "/api/devices", nil)
	require.Equal(a.t, http.StatusOK, rec.Code)
	for _, got := range decodeJSON[[]model.Device](a.t, rec) {
		if got.ID == d.ID {
			return got.ScheduleBindings
		}
	}
	a.t.Fatalf("device %d not listed", d.ID)
	return nil
}

func TestScheduleBindingAPI(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Hall", Source: model.SourceGallery})
	assert.Empty(t, a.bindings(d))

	rec := a.admin(http.MethodPut, schedulePath(d, morningID), map[string]any{
		"source": model.SourceFractal, "rotation_order": model.RotationNewestFirst})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := a.bindings(d)
	require.Len(t, got, 1)
	assert.Equal(t, morningID, got[0].ScheduleID)
	assert.Equal(t, model.SourceFractal, got[0].Source)
	assert.Equal(t, model.RotationNewestFirst, got[0].RotationOrder)

	for name, req := range map[string]struct {
		sid  string
		body map[string]any
	}{
		"bad id":         {"MORNING1", map[string]any{"source": model.SourceGallery}},
		"unknown source": {morningID, map[string]any{"source": "flickr"}},
		"bad order":      {morningID, map[string]any{"source": model.SourceGallery, "rotation_order": "shuffle"}},
		"bad connection": {morningID, map[string]any{"source": model.SourceImmich, "image_connection_id": 42}},
	} {
		assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPut, schedulePath(d, req.sid), req.body).Code, name)
	}
	assert.Equal(t, model.SourceFractal, a.bindings(d)[0].Source, "a refused binding changes nothing")
	assert.Equal(t, http.StatusNotFound,
		a.admin(http.MethodPut, schedulePath(model.Device{ID: 999}, morningID), map[string]any{"source": model.SourceGallery}).Code)

	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, morningID), map[string]any{"source": ""}).Code)
	assert.Empty(t, a.bindings(d), "cleared")
}

func TestScheduleBindingAPI_Collage(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Hall", Source: model.SourceGallery})
	put := func(body map[string]any) *bool {
		body["source"] = model.SourceGallery
		require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, morningID), body).Code)
		return a.bindings(d)[0].Collage
	}
	assert.Nil(t, put(map[string]any{}), "as the frame")
	on := true
	assert.Equal(t, &on, put(map[string]any{"collage": true}))
	assert.Equal(t, &on, put(map[string]any{}), "kept")
}

func TestScheduleBindingAPI_AIPrompt(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Hall", Source: model.SourceGallery})
	put := func(body map[string]any) int {
		return a.admin(http.MethodPut, schedulePath(d, morningID), body).Code
	}
	require.Equal(t, http.StatusOK, put(map[string]any{"source": model.SourceAIGeneration,
		"ai_provider": "google", "ai_model": "gemini-3-pro-image", "ai_prompt": "a lighthouse"}))
	require.Equal(t, http.StatusOK, put(map[string]any{"source": model.SourceAIGeneration}))
	got := a.bindings(d)[0]
	assert.Equal(t, []string{"google", "gemini-3-pro-image", "a lighthouse"},
		[]string{got.AIProvider, got.AIModel, got.AIPrompt}, "kept when not sent")
	assert.Equal(t, http.StatusBadRequest, put(map[string]any{"source": model.SourceAIGeneration, "ai_prompt": "a boat"}))
	require.Equal(t, http.StatusOK, put(map[string]any{"source": model.SourceAIGeneration, "ai_prompt": ""}))
	assert.Empty(t, a.bindings(d)[0].AIPrompt)
}

func TestScheduleAlbumsAPI(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Hall"})
	trips := model.Album{Source: model.SourceGallery, ExternalID: "trips", Name: "Trips", Kind: model.AlbumKindReal}
	require.NoError(t, a.db.Create(&trips).Error)
	albums := schedulePath(d, morningID) + "/albums"
	body := map[string]any{"source": model.SourceGallery, "album_ids": []uint{trips.ID}}

	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodPut, albums, body).Code, "no binding yet")
	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodGet, albums, nil).Code)

	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, morningID),
		map[string]any{"source": model.SourceGallery}).Code)
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, albums, body).Code)
	rec := a.admin(http.MethodGet, albums+"?source="+model.SourceGallery, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []any{float64(trips.ID)}, decodeJSON[map[string]any](t, rec)["album_ids"])

	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPut, albums,
		map[string]any{"source": model.SourceImmich, "album_ids": []uint{trips.ID}}).Code, "an album of another source")
	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPut, albums, map[string]any{"album_ids": []uint{}}).Code)

	// The frame's own selection is a different one.
	rec = a.admin(http.MethodGet, fmt.Sprintf("/api/devices/%d/albums", d.ID), nil)
	assert.Empty(t, decodeJSON[map[string]any](t, rec)["album_ids"])
}

// Each source a schedule had keeps its albums, for when it returns to it.
func TestScheduleKeepsTheAlbumsOfEachSource(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Hall"})
	path := schedulePath(d, morningID)
	picked := map[string]uint{}
	for _, source := range []string{model.SourceImmich, model.SourceSynologyPhotos} {
		conn := model.Connection{Source: source, Name: source}
		require.NoError(t, a.db.Create(&conn).Error)
		album := model.Album{Source: source, ExternalID: "x", Name: "Trips", Kind: model.AlbumKindReal,
			SyncEnabled: true, ConnectionID: &conn.ID}
		require.NoError(t, a.db.Create(&album).Error)
		picked[source] = album.ID
		require.Equal(t, http.StatusOK, a.admin(http.MethodPut, path, map[string]any{"source": source}).Code)
		require.Equal(t, http.StatusOK, a.admin(http.MethodPut, path+"/albums",
			map[string]any{"source": source, "album_ids": []uint{album.ID}}).Code)
	}
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, path, map[string]any{"source": model.SourceImmich}).Code)
	for source, id := range picked {
		rec := a.admin(http.MethodGet, path+"/albums?source="+source, nil)
		assert.Equal(t, []any{float64(id)}, decodeJSON[map[string]any](t, rec)["album_ids"], source)
	}
}

// The frame names the schedule in force; a bound one is served its own source.
func TestServeImageFollowsTheScheduleBinding(t *testing.T) {
	a := newTestApp(t)
	// The frame's own source has no photos; the schedule's renders one.
	d, tok := a.device(model.Device{Source: model.SourceGallery, Width: 40, Height: 24})
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, morningID),
		map[string]any{"source": model.SourceFractal}).Code)

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Rotation-Schedule", morningID)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, image.Rect(0, 0, 40, 24), decodePNG(t, rec.Body.Bytes()).Bounds())
	assert.Equal(t, model.SourceGallery, a.reload(d).Source, "the frame's own source is untouched")

	for _, header := range [][]string{nil, {"X-Rotation-Schedule", "ffffffff"}, {"X-Rotation-Schedule", "garbage"}} {
		rec = a.request(http.MethodGet, "/image", nil, tok, header...)
		assert.Equal(t, http.StatusNotFound, rec.Code, "%v: the frame's own (empty) gallery", header)
	}
}

func TestScheduleBindingsFollowTheFrameSchedules(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Name: "Hall"})
	for _, sid := range []string{morningID, "e4f5a6b7"} {
		require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, sid),
			map[string]any{"source": model.SourceFractal}).Code)
	}
	schedules := func(ids ...string) map[string]any {
		var list []map[string]any
		for _, id := range ids {
			list = append(list, map[string]any{"id": id, "cron": []string{"0 * *"}, "source": "url", "url": ""})
		}
		return map[string]any{"rotate_schedules": list, "auto_rotate": true}
	}

	// Older firmware reports no rotate_schedules: nothing is pruned.
	require.Equal(t, http.StatusOK, a.request(http.MethodPost, "/api/device-config/sync",
		map[string]any{"config": map[string]any{"rotate_cron": []string{"0 * *"}}}, tok).Code)
	assert.Len(t, a.bindings(d), 2)

	// The frame deleted one schedule.
	require.Equal(t, http.StatusOK, a.request(http.MethodPost, "/api/device-config/sync",
		map[string]any{"config": schedules(morningID, "e4f5a6b7")}, tok).Code)
	assert.Len(t, a.bindings(d), 2)
	require.Equal(t, http.StatusOK, a.request(http.MethodPost, "/api/device-config/sync",
		map[string]any{"config": schedules(morningID)}, tok).Code)
	got := a.bindings(d)
	require.Len(t, got, 1)
	assert.Equal(t, morningID, got[0].ScheduleID)

	// So did the owner, in this server's dialog (the frame is offline): the
	// frame runs its schedule until it has the edit.
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID),
		map[string]any{"config": schedules("12345678")}).Code)
	assert.Len(t, a.bindings(d), 1)
	require.Equal(t, http.StatusOK, a.request(http.MethodPost, "/api/device-config/sync",
		map[string]any{"config": schedules("12345678")}, tok).Code)
	assert.Empty(t, a.bindings(d))

	// And they go with the frame.
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, morningID),
		map[string]any{"source": model.SourceFractal}).Code)
	require.Equal(t, http.StatusOK, a.admin(http.MethodDelete, fmt.Sprintf("/api/devices/%d", d.ID), nil).Code)
	var n int64
	a.db.Model(&model.DeviceScheduleBinding{}).Count(&n)
	assert.Zero(t, n)
}

// A schedule set to the frame's storage gets its photos back when it returns
// to this server, and holds up no removal until then.
func TestScheduleOnStorageKeepsItsBinding(t *testing.T) {
	a := newTestApp(t)
	config := func(source, url string) map[string]any {
		return map[string]any{"rotate_schedules": []map[string]any{
			{"id": morningID, "cron": []string{"0 8 *"}, "source": source, "url": url, "access_token": "ours"}}}
	}
	ours := config("url", "http://example.com:9607/image")
	d, tok := a.device(model.Device{Name: "Hall"})
	sync := func(config map[string]any) {
		require.Equal(t, http.StatusOK, a.request(http.MethodPost, "/api/device-config/sync",
			map[string]any{"config": config}, tok).Code)
	}
	albums := func() any {
		rec := a.admin(http.MethodGet, schedulePath(d, morningID)+"/albums", nil)
		require.Equal(t, http.StatusOK, rec.Code)
		return decodeJSON[map[string]any](t, rec)["album_ids"]
	}
	trips, err := service.CreateGalleryAlbum(a.db, "Trips")
	require.NoError(t, err)
	sync(ours)
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, morningID),
		map[string]any{"source": model.SourceGallery, "rotation_order": model.RotationNewestFirst}).Code)
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, morningID)+"/albums",
		map[string]any{"source": model.SourceGallery, "album_ids": []uint{trips.ID}}).Code)

	sync(config("storage", ""))
	require.Len(t, a.bindings(d), 1)
	// At another address of this server, too
	for _, back := range []map[string]any{config("url", "http://192.168.1.5:9607/image"), ours} {
		sync(back)
		require.Len(t, a.bindings(d), 1)
		assert.Equal(t, model.RotationNewestFirst, a.bindings(d)[0].RotationOrder)
		assert.Equal(t, []any{float64(trips.ID)}, albums())
		users, err := service.FramesUsingAlbums(a.db, []uint{trips.ID})
		require.NoError(t, err)
		assert.Len(t, users, 1, "in use again")
		assert.NotEmpty(t, a.bindings(d)[0].URL, "of its address again")
		sync(config("storage", ""))
	}

	users, err := service.FramesUsingAlbums(a.db, []uint{trips.ID})
	require.NoError(t, err)
	assert.Empty(t, users)
	assert.Empty(t, a.bindings(d), "never widened to the whole gallery")
}

// A binding is of the URL its schedule had when bound: the schedule moved
// to another server, even at an /image path, loses it.
func TestScheduleBindingFollowsItsURL(t *testing.T) {
	a := newTestApp(t)
	ours := `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 8 *"],"source":"url","url":"http://example.com:9607/image"}]}`
	d, _ := a.device(model.Device{Name: "Hall", DeviceConfig: ours})
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, "aaaaaaaa"),
		map[string]any{"source": model.SourceFractal}).Code)
	require.Equal(t, "http://example.com:9607/image", a.bindings(d)[0].URL)

	require.NoError(t, service.PruneScheduleBindings(a.db, d.ID, ours))
	assert.Len(t, a.bindings(d), 1, "still at its URL")
	moved := `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 8 *"],"source":"url","url":"https://other.example/image"}]}`
	require.NoError(t, service.PruneScheduleBindings(a.db, d.ID, moved))
	assert.Empty(t, a.bindings(d))

	// One bound without a URL keeps to an image endpoint that gets a token,
	// without which this server knows no frame
	require.NoError(t, a.db.Create(&model.DeviceScheduleBinding{DeviceID: d.ID, ScheduleID: "aaaaaaaa",
		Source: model.SourceFractal}).Error)
	require.NoError(t, service.PruneScheduleBindings(a.db, d.ID,
		strings.Replace(moved, `"source"`, `"access_token":"t","source"`, 1)))
	assert.Len(t, a.bindings(d), 1)
	require.NoError(t, a.db.Model(&model.DeviceScheduleBinding{}).Where("device_id = ?", d.ID).Update("url", "").Error)
	require.NoError(t, service.PruneScheduleBindings(a.db, d.ID, moved))
	assert.Empty(t, a.bindings(d))
}
