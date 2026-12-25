package handler

// Bugs the TLA+ model of the config sync found (specs/sync).

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
)

// storedOf is d's stored settings, as the push paths take them.
func storedOf(d model.Device) [3]string {
	return [3]string{d.DeviceConfig, d.DeviceProcessingSettings, d.DeviceColorPalette}
}

// syncRequest runs applyConfigSync for a frame reporting ts on format 2.
func syncRequest(h *ImageHandler, d *model.Device, ts string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Config-Last-Updated", ts)
	req.Header.Set("X-Config-Format", "2")
	rec := httptest.NewRecorder()
	h.applyConfigSync(echo.New().NewContext(req, rec), d, true)
	return rec
}

// A save made while the picture was rendered is what the answer carries, not
// the row loaded when the request came in: the save's own push may already
// have reached the frame, and the older payload would undo it.
func TestApplyConfigSyncSendsTheRowAsItIsNow(t *testing.T) {
	db, id := frameAt(t, httptest.NewServer(http.NotFoundHandler()), "")
	require.NoError(t, db.Model(&model.Device{}).Where("id = ?", id).Updates(map[string]interface{}{
		"device_config": `{"device_name":"Old"}`, "config_last_updated": 100, "config_undelivered": true,
	}).Error)
	h := &ImageHandler{db: db}
	var loaded model.Device
	require.NoError(t, db.First(&loaded, id).Error)
	require.NoError(t, db.Model(&model.Device{}).Where("id = ?", id).Updates(map[string]interface{}{
		"device_config": `{"device_name":"New"}`, "config_last_updated": 200,
	}).Error)

	rec := syncRequest(h, &loaded, "50")
	assert.Contains(t, rec.Header().Get("X-Config-Payload"), `"device_name":"New"`)
}

// A push that fails after the frame applied part of it (each request stamps
// the frame) restamps the stored edit, so the next fetch sends it again
// instead of taking the frame's stamp for an edit of its own and pulling the
// older settings over it.
func TestFailedPushRestampsTheEdit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/config" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	db, id := frameAt(t, srv, "")
	old := time.Now().Unix() - 60
	require.NoError(t, db.Model(&model.Device{}).Where("id = ?", id).Updates(map[string]interface{}{
		"device_config": frameSchedules, "device_processing_settings": `{"exposure":1.5}`,
		"config_last_updated": old, "config_undelivered": true,
	}).Error)
	h := &ImageHandler{db: db}
	var d model.Device
	require.NoError(t, db.First(&d, id).Error)

	version := d.ConfigLastUpdated
	require.Error(t, h.pushIfCurrent(d, &version, storedOf(d), func(c *photoframe.Client) error {
		return h.pushStored(c, d, map[string]interface{}{"timezone": "UTC0"})
	}))
	stamped := time.Now().Unix() // the frame's stamp from the processing settings
	require.NoError(t, db.First(&d, id).Error)
	assert.GreaterOrEqual(t, d.ConfigLastUpdated, stamped-1)
	assert.Equal(t, d.ConfigLastUpdated, version, "a retry goes on at the new version")

	rec := syncRequest(h, &d, strconv.FormatInt(d.ConfigLastUpdated, 10))
	assert.Contains(t, rec.Header().Get("X-Config-Payload"), `"timezone":"UTC0"`)
	assert.Empty(t, rec.Header().Get("X-Post-Rotate-Wait-Sec"), "not pulled")
}

// A push forgets which version the frame's snapshot is of: the frame's
// config changes under it, and a fetch answered meanwhile would send only
// the schedule fields that differ from a config the frame no longer has.
func TestPushForgetsTheSnapshotVersion(t *testing.T) {
	db, id := frameAt(t, httptest.NewServer(http.NotFoundHandler()), "")
	require.NoError(t, db.Model(&model.Device{}).Where("id = ?", id).Updates(map[string]interface{}{
		"device_config": frameSchedules, "frame_config": frameSchedules, "frame_config_version": 100,
		"config_last_updated": 100,
	}).Error)
	h := &ImageHandler{db: db}
	var d model.Device
	require.NoError(t, db.First(&d, id).Error)

	version := d.ConfigLastUpdated
	require.NoError(t, h.pushIfCurrent(d, &version, storedOf(d), func(*photoframe.Client) error { return nil }))
	require.NoError(t, db.First(&d, id).Error)
	assert.Zero(t, d.FrameConfigVersion)
}

// A pull doesn't read the frame while a push to it is under way (it would
// store what the push is about to replace), nor store before the push is
// done.
func TestPullWaitsForAPushInFlight(t *testing.T) {
	release := make(chan struct{})
	var pulled atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/settings/processing" && r.Method == http.MethodPost:
			<-release
		case r.URL.Path == "/api/config" && r.Method == http.MethodGet:
			pulled.Store(true)
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	db, id := frameAt(t, srv, "")
	require.NoError(t, db.Model(&model.Device{}).Where("id = ?", id).Updates(map[string]interface{}{
		"device_config": `{"device_name":"Edit"}`, "device_processing_settings": `{"exposure":1.5}`,
		"config_last_updated": 100,
	}).Error)
	h := &ImageHandler{db: db}
	var d model.Device
	require.NoError(t, db.First(&d, id).Error)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		version := d.ConfigLastUpdated
		_ = h.pushIfCurrent(d, &version, storedOf(d), func(c *photoframe.Client) error {
			return h.pushStored(c, d, map[string]interface{}{"device_name": "Edit"})
		})
	}()
	time.Sleep(100 * time.Millisecond) // the push is waiting on the frame
	h.pullDeviceConfigAsync(d, 200, false)
	time.Sleep(300 * time.Millisecond)
	assert.False(t, pulled.Load(), "read during the push")
	close(release)
	wg.Wait()
	eventually(t, pulled.Load, "pulled after the push")
}

// A pull stores the frame's settings only all together: with its processing
// settings missing, the frame's version would be recorded and its edit to
// them never pulled.
func TestPullRetriesUntilItReadsEverything(t *testing.T) {
	var tries atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/config":
			w.Write([]byte(`{"device_name":"Frame"}`))
		case "/api/settings/processing":
			if tries.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Write([]byte(`{"exposure":2}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	db, id := frameAt(t, srv, "")
	require.NoError(t, db.Model(&model.Device{}).Where("id = ?", id).Updates(map[string]interface{}{
		"device_config": `{"device_name":"Frame"}`, "device_processing_settings": `{"exposure":1}`,
		"config_last_updated": 100,
	}).Error)
	h := &ImageHandler{db: db}
	var d model.Device
	require.NoError(t, db.First(&d, id).Error)

	h.pullDeviceConfigAsync(d, 200, false)
	eventually(t, func() bool {
		var got model.Device
		require.NoError(t, db.First(&got, id).Error)
		return got.DeviceProcessingSettings == `{"exposure":2}`
	}, "the frame's processing settings stored")
	var got model.Device
	require.NoError(t, db.First(&got, id).Error)
	assert.EqualValues(t, 200, got.ConfigLastUpdated)
}

// A schedule edit waiting to be pushed goes onto a frame that has had edits
// since the rest of it was sent: the frame's settings stay, only the
// schedules move over; the stored edit's older ones aren't sent back.
func TestPendingScheduleMovesOntoANewerFramesSettings(t *testing.T) {
	a := newTestApp(t)
	var mu sync.Mutex
	var pushedConfig map[string]any
	var pushedProcessing string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/api/config" && r.Method == http.MethodGet:
			w.Write([]byte(frameSchedules)) // timezone UTC0, set on the frame
			return
		case r.URL.Path == "/api/config":
			require.NoError(t, json.Unmarshal(body, &pushedConfig))
		case r.URL.Path == "/api/settings/processing" && r.Method == http.MethodGet:
			w.Write([]byte(`{"exposure":2}`))
			return
		case r.URL.Path == "/api/settings/processing":
			pushedProcessing = string(body)
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	const stored = `{"rotate_schedules":[{"id":"cccccccc","cron":["0 9 *"],"source":"storage","url":""}],` +
		`"timezone":"CET"}`
	_, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, Host: hostOf(srv),
		DeviceConfig: stored, DeviceProcessingSettings: `{"exposure":1}`, ConfigLastUpdated: 100,
		ConfigUndelivered: true, ScheduleEditPending: true})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "200", "X-Config-Format", "2")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, rec.Header().Get("X-Config-Payload"), "not the stored edit's older settings")
	eventually(t, func() bool { mu.Lock(); defer mu.Unlock(); return pushedConfig != nil }, "pushed")

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, "UTC0", pushedConfig["timezone"])
	schedules := pushedConfig["rotate_schedules"].([]any)
	require.Len(t, schedules, 1)
	assert.Equal(t, "cccccccc", schedules[0].(map[string]any)["id"])
	assert.JSONEq(t, `{"exposure":2}`, pushedProcessing)
}

// The same for a stored edit in the older form: a frame newer than it keeps
// its own settings (here its timezone), only the edit's source settings move
// onto its schedules.
func TestMigrationKeepsANewerFramesSettings(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t) // timezone UTC0
	const edit = `{"rotate_cron":["0 8 *","0 */6 *"],"rotation_mode":"url",` +
		`"image_url":"http://server:9607/image","timezone":"CET"}`
	_, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, Host: hostOf(f.srv),
		DeviceConfig: edit, ConfigLastUpdated: 100, ConfigUndelivered: true, ScheduleEditPending: true})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "200", "X-Config-Format", "2")
	require.Equal(t, http.StatusOK, rec.Code)
	eventually(t, func() bool { return len(f.pushes()) == 1 }, "the edit migrated and pushed")
	pushed := f.pushes()[0]
	assert.Equal(t, "UTC0", pushed["timezone"])
	for _, s := range pushed["rotate_schedules"].([]any) {
		assert.Equal(t, "http://server:9607/image", s.(map[string]any)["url"])
	}
}

// A frame posting its config doesn't replace a newer edit saved for it.
func TestFramePostKeepsANewerEdit(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{DeviceConfig: `{"device_name":"Edit"}`, ConfigLastUpdated: 200,
		ConfigUndelivered: true})
	rec := a.request(http.MethodPost, "/api/device-config/sync", map[string]any{
		"config": map[string]any{"device_name": "Frame"}, "config_last_updated": 100}, tok)
	require.Equal(t, http.StatusOK, rec.Code)
	got := a.reload(d)
	assert.Equal(t, `{"device_name":"Edit"}`, got.DeviceConfig)
	assert.EqualValues(t, 200, got.ConfigLastUpdated)
	assert.True(t, got.ConfigUndelivered)
}

// Nor while a push to it is under way: the post may carry the stamp the
// push's first request left, before a failed push restamps its edit.
func TestFramePostWaitsForAPushInFlight(t *testing.T) {
	a := newTestApp(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/settings/processing" && r.Method == http.MethodPost:
			<-release
		case r.URL.Path == "/api/config" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	old := time.Now().Unix() - 60
	d, tok := a.device(model.Device{Host: hostOf(srv), DeviceConfig: `{"device_name":"Edit"}`,
		DeviceProcessingSettings: `{"exposure":1.5}`, ConfigLastUpdated: old, ConfigUndelivered: true})
	h := a.images

	done := make(chan struct{})
	go func() {
		defer close(done)
		version := d.ConfigLastUpdated
		_ = h.pushIfCurrent(d, &version, storedOf(d), func(c *photoframe.Client) error {
			return h.pushStored(c, d, map[string]interface{}{"device_name": "Edit"})
		})
	}()
	time.Sleep(100 * time.Millisecond) // the processing settings applied, the stamp left
	posted := make(chan int)
	go func() {
		posted <- a.request(http.MethodPost, "/api/device-config/sync", map[string]any{
			"config": map[string]any{"device_name": "Frame"}, "config_last_updated": time.Now().Unix()}, tok).Code
	}()
	time.Sleep(200 * time.Millisecond)
	close(release)
	<-done
	require.Equal(t, http.StatusOK, <-posted)
	assert.Equal(t, `{"device_name":"Edit"}`, a.reload(d).DeviceConfig)
}

// "Sync from device" doesn't read the frame halfway through a push either.
func TestRefreshWaitsForAPushInFlight(t *testing.T) {
	release := make(chan struct{})
	var read atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/settings/processing" && r.Method == http.MethodPost:
			<-release
		case r.URL.Path == "/api/system-info":
			read.Store(true)
			w.Write([]byte(`{"device_name":"Hall","width":800,"height":480}`))
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	db, id := frameAt(t, srv, "")
	require.NoError(t, db.Model(&model.Device{}).Where("id = ?", id).Updates(map[string]interface{}{
		"device_config": `{"device_name":"Edit"}`, "device_processing_settings": `{"exposure":1.5}`,
		"config_last_updated": 100,
	}).Error)
	h := &ImageHandler{db: db}
	var d model.Device
	require.NoError(t, db.First(&d, id).Error)

	done := make(chan struct{})
	go func() {
		defer close(done)
		version := d.ConfigLastUpdated
		_ = h.pushIfCurrent(d, &version, storedOf(d), func(c *photoframe.Client) error {
			return h.pushStored(c, d, map[string]interface{}{"device_name": "Edit"})
		})
	}()
	time.Sleep(100 * time.Millisecond)
	refreshed := make(chan error)
	go func() {
		_, err := service.NewDeviceService(service.DeviceServiceDeps{DB: db}).RefreshDeviceFromHardware(id)
		refreshed <- err
	}()
	time.Sleep(300 * time.Millisecond)
	assert.False(t, read.Load(), "read during the push")
	close(release)
	<-done
	require.NoError(t, <-refreshed)
}

// A push stops when its processing settings were replaced, though the
// version and config stayed (a refresh from the frame keeps both).
func TestPushStopsWhenItsSettingsWereReplaced(t *testing.T) {
	db, id := frameAt(t, httptest.NewServer(http.NotFoundHandler()), "")
	require.NoError(t, db.Model(&model.Device{}).Where("id = ?", id).Updates(map[string]interface{}{
		"device_config": `{"device_name":"Frame"}`, "device_processing_settings": `{"exposure":1}`,
		"config_last_updated": 100,
	}).Error)
	h := &ImageHandler{db: db}
	var d model.Device
	require.NoError(t, db.First(&d, id).Error)
	saved := storedOf(d)
	saved[1] = `{"exposure":2}`

	version := d.ConfigLastUpdated
	err := h.pushIfCurrent(d, &version, saved, func(*photoframe.Client) error {
		t.Error("pushed")
		return nil
	})
	assert.ErrorIs(t, err, errSuperseded)
}

// A migration started by a pull doesn't keep the pull's hold on the frame's
// password: a password change queued during the pull would wait for it while
// the migration's push waited behind the change.
func TestMigrationAfterAPullLetsAPasswordChangeThrough(t *testing.T) {
	inPull := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var pushed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/config" && r.Method == http.MethodGet:
			once.Do(func() {
				close(inPull)
				<-release
			})
			w.Write([]byte(frameSchedules))
			return
		case r.URL.Path == "/api/config":
			pushed.Store(true)
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	db, id := frameAt(t, srv, "")
	require.NoError(t, db.Model(&model.Device{}).Where("id = ?", id).Updates(map[string]interface{}{
		"device_config": `{"rotate_cron":["0 8 *","0 */6 *"],"timezone":"CET"}`, "config_last_updated": 100,
		"config_undelivered": true,
	}).Error)
	h := &ImageHandler{db: db}
	var d model.Device
	require.NoError(t, db.First(&d, id).Error)

	h.pullDeviceConfigAsync(d, 50, true)
	<-inPull
	changed := make(chan struct{})
	go func() {
		defer close(changed)
		_, _ = service.NewDeviceService(service.DeviceServiceDeps{DB: db}).SetHTTPPassword(id, "")
	}()
	time.Sleep(100 * time.Millisecond) // the change waits for the pull
	close(release)
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Fatal("the password change never went through")
	}
	eventually(t, pushed.Load, "the migrated edit pushed")
}

// The same reconciliation when the fetch gets no picture: the pending
// schedules move onto the newer frame's settings, the stored edit's older
// ones aren't pushed.
func TestPendingScheduleWithoutAPictureKeepsANewerFramesSettings(t *testing.T) {
	a := newTestApp(t)
	var mu sync.Mutex
	var pushedConfig map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/api/config" && r.Method == http.MethodGet:
			w.Write([]byte(frameSchedules)) // timezone UTC0, set on the frame
			return
		case r.URL.Path == "/api/config":
			require.NoError(t, json.Unmarshal(body, &pushedConfig))
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	const stored = `{"rotate_schedules":[{"id":"cccccccc","cron":["0 9 *"],"source":"storage","url":""}],` +
		`"timezone":"CET"}`
	_, tok := a.device(model.Device{Width: 40, Height: 24, Host: hostOf(srv), // no source: no picture
		DeviceConfig: stored, ConfigLastUpdated: 100, ConfigUndelivered: true, ScheduleEditPending: true})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "200", "X-Config-Format", "2")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	eventually(t, func() bool { mu.Lock(); defer mu.Unlock(); return pushedConfig != nil }, "pushed")
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, "UTC0", pushedConfig["timezone"])
	assert.Equal(t, "cccccccc", pushedConfig["rotate_schedules"].([]any)[0].(map[string]any)["id"])
}

// Without a picture too, an undelivered edit stamped in the frame's second is
// sent again.
func TestNoPictureResendsOnASameSecondStamp(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	_, tok := a.device(model.Device{Width: 40, Height: 24, Host: hostOf(f.srv), // no source: no picture
		DeviceConfig: frameSchedules, ConfigLastUpdated: 100, ConfigUndelivered: true})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "100", "X-Config-Format", "2")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Equal(t, "20", rec.Header().Get("X-Post-Rotate-Wait-Sec"))
	eventually(t, func() bool { return len(f.pushes()) == 1 }, "pushed")
}

// The frame posting a newer config is answered with the version now stored.
func TestFramePostAnswersTheStoredVersion(t *testing.T) {
	a := newTestApp(t)
	_, tok := a.device(model.Device{DeviceConfig: `{"device_name":"Old"}`, ConfigLastUpdated: 100})
	rec := a.request(http.MethodPost, "/api/device-config/sync", map[string]any{
		"config": map[string]any{"device_name": "Frame"}, "config_last_updated": 200}, tok)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.EqualValues(t, 200, decodeJSON[map[string]any](t, rec)["config_last_updated"])
}

// An edit in the older form is moved onto the schedules by a fetch that gets
// no picture too: it may be what moves the frame off its failing source.
func TestNoPictureMigratesAnOlderFormEdit(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	_, tok := a.device(model.Device{Width: 40, Height: 24, Host: hostOf(f.srv), // no source: no picture
		DeviceConfig: `{"rotate_cron":["0 8 *","0 */6 *"],"timezone":"CET"}`, ConfigLastUpdated: 100,
		ConfigUndelivered: true})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	eventually(t, func() bool { return len(f.pushes()) == 1 }, "the edit migrated and pushed")
	assert.Equal(t, "CET", f.pushes()[0]["timezone"])
	assert.NotNil(t, f.pushes()[0]["rotate_schedules"])
}

// One pull per frame at a time: fetches keep coming while a stalled frame
// holds the first, and the rest would queue behind its lock.
func TestOnePullAtATime(t *testing.T) {
	release := make(chan struct{})
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/config" && r.Method == http.MethodGet && reads.Add(1) == 1 {
			<-release
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	db, id := frameAt(t, srv, "")
	h := &ImageHandler{db: db}
	var d model.Device
	require.NoError(t, db.First(&d, id).Error)

	h.pullDeviceConfigAsync(d, 200, false)
	eventually(t, func() bool { return reads.Load() == 1 }, "the first pull reads")
	h.pullDeviceConfigAsync(d, 200, false)
	close(release)
	time.Sleep(300 * time.Millisecond)
	assert.EqualValues(t, 1, reads.Load())
}
