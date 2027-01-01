package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"gorm.io/gorm"
)

const frameSchedules = `{"rotate_schedules":[` +
	`{"id":"aaaaaaaa","cron":["0 8 *"],"source":"url","url":""},` +
	`{"id":"bbbbbbbb","cron":["0 */6 *"],"source":"storage","url":""}],` +
	`"rotate_cron":["0 8 *","0 */6 *"],"timezone":"UTC0"}`

// scheduleFrame is a frame with rotate_schedules that records the config
// pushed to it.
type scheduleFrame struct {
	srv      *httptest.Server
	mu       sync.Mutex
	pushed   []map[string]any
	palettes []string
}

func newScheduleFrame(t *testing.T) *scheduleFrame {
	t.Helper()
	f := &scheduleFrame{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/config" && r.Method == http.MethodGet:
			w.Write([]byte(frameSchedules))
		case r.URL.Path == "/api/config":
			body, _ := io.ReadAll(r.Body)
			var cfg map[string]any
			require.NoError(t, json.Unmarshal(body, &cfg))
			f.mu.Lock()
			f.pushed = append(f.pushed, cfg)
			f.mu.Unlock()
			w.Write([]byte(`{"status":"success"}`))
		case r.URL.Path == "/api/settings/palette" && r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			f.mu.Lock()
			f.palettes = append(f.palettes, string(body))
			f.mu.Unlock()
			w.Write([]byte(`{}`))
		case r.URL.Path == "/api/settings/processing" || r.URL.Path == "/api/settings/palette":
			w.Write([]byte(`{}`))
		case r.URL.Path == "/api/system-info":
			w.Write([]byte(`{"device_name":"Hall","width":800,"height":480}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *scheduleFrame) pushes() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.pushed...)
}

func payloadConfig(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	raw := rec.Header().Get("X-Config-Payload")
	require.NotEmpty(t, raw)
	var payload struct {
		Config map[string]any `json:"config"`
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &payload))
	return payload.Config
}

// A frame with rotate_schedules that can't be reached gets the rest of the
// edit, never a schedule in the form it refuses.
func TestConfigSyncLeavesTheOldScheduleFormOutForNewFirmware(t *testing.T) {
	a := newTestApp(t)
	_, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24,
		DeviceConfig: `{"rotate_cron":["0 8 *"],"rotate_interval":3600,"timezone":"CET",` +
			`"rotation_mode":"url","sd_rotation_mode":"random","image_url":"http://x/image","access_token":"t",` +
			`"http_header_key":"K","http_header_value":"V","save_downloaded_images":true}`, ConfigLastUpdated: 100})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, map[string]any{"timezone": "CET"}, payloadConfig(t, rec))
	assert.Empty(t, rec.Header().Get("X-Post-Rotate-Wait-Sec"))

	// Older firmware still gets it all.
	rec = a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50")
	assert.Contains(t, payloadConfig(t, rec), "rotate_cron")
	assert.Equal(t, "http://x/image", payloadConfig(t, rec)["image_url"])
}

// Next to rotate_schedules, rotate_cron is always its rules (firmware rolled
// back to one without schedules runs them) and never a stale one.
func TestConfigSyncSendsRotateCronAsTheSchedulesRules(t *testing.T) {
	a := newTestApp(t)
	_, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24,
		DeviceConfig: `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 9 *"],"source":"url","url":"http://x/image"}],` +
			`"rotate_cron":["0 8 *"],"rotate_interval":60,"rotation_mode":"url","image_url":"http://x/image",` +
			`"access_token":"t","save_downloaded_images":true}`, ConfigLastUpdated: 100})

	for _, format := range []string{"2", ""} {
		rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", format)
		cfg := payloadConfig(t, rec)
		assert.Contains(t, cfg, "rotate_schedules", format)
		if format == "2" {
			assert.NotContains(t, cfg, "rotate_cron", "ignored by it, so not sent")
		} else {
			assert.Equal(t, []any{"0 9 *"}, cfg["rotate_cron"])
		}
		// Nor the device-wide source settings the frame reports
		for _, k := range []string{"rotate_interval", "rotation_mode", "image_url", "access_token", "save_downloaded_images"} {
			assert.NotContains(t, cfg, k, format)
		}
	}
}

// New firmware on a frame the server knows in the older form: its schedules
// are pulled, nothing pushed.
func TestConfigSyncPullsTheSchedulesOfNewFirmware(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, Host: hostOf(f.srv),
		DeviceConfig: `{"rotate_cron":["0 8 *","0 */6 *"]}`, ConfigLastUpdated: 100})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "100", "X-Config-Format", "2")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, rec.Header().Get("X-Config-Payload"))
	assert.Equal(t, "20", rec.Header().Get("X-Post-Rotate-Wait-Sec"))
	eventually(t, func() bool { return a.reload(d).DeviceConfig == frameSchedules }, "the frame's config stored")
	assert.Empty(t, f.pushes())

	// From then on it's an ordinary frame.
	rec = a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "100", "X-Config-Format", "2")
	assert.Empty(t, rec.Header().Get("X-Post-Rotate-Wait-Sec"))
}

// A frame left without a source (what it drew from was removed while an
// edit moving it off waited) still gets the edit: pushed while it stays up.
func TestConfigSyncPushesAnEditToAFrameWithoutASource(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	const edit = `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 8 *"],"source":"storage"}]}`
	d, tok := a.device(model.Device{Width: 40, Height: 24, Host: hostOf(f.srv),
		DeviceConfig: edit, DeviceColorPalette: `{"black":{"r":1,"g":2,"b":3}}`,
		ConfigLastUpdated: 200, ConfigUndelivered: true})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "100", "X-Config-Format", "2")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Equal(t, "20", rec.Header().Get("X-Post-Rotate-Wait-Sec"))
	eventually(t, func() bool { return len(f.pushes()) == 1 }, "the edit pushed")
	assert.Equal(t, []any{map[string]any{"id": "aaaaaaaa", "cron": []any{"0 8 *"}, "source": "storage"}},
		f.pushes()[0]["rotate_schedules"])
	f.mu.Lock()
	assert.Equal(t, []string{`{"black":{"r":1,"g":2,"b":3}}`}, f.palettes, "the palette goes along")
	f.mu.Unlock()
	eventually(t, func() bool { return !a.reload(d).ConfigUndelivered }, "delivered")

	// A frame that has it is only refused
	rec = a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "200", "X-Config-Format", "2")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Empty(t, rec.Header().Get("X-Post-Rotate-Wait-Sec"))
}

// A frame whose pool has no photos left (its album removed while an edit
// moving it off waited) still gets the edit.
func TestConfigSyncPushesAnEditWhenThePoolIsEmpty(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	const edit = `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 8 *"],"source":"storage"}]}`
	_, tok := a.device(model.Device{Source: model.SourceGallery, Width: 40, Height: 24, Host: hostOf(f.srv),
		DeviceConfig: edit, ConfigLastUpdated: 200, ConfigUndelivered: true})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "100", "X-Config-Format", "2")
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, "20", rec.Header().Get("X-Post-Rotate-Wait-Sec"))
	eventually(t, func() bool { return len(f.pushes()) == 1 }, "the edit pushed")
}

// An edit the frame hasn't had, made in the older form, is moved onto the
// frame's schedules, its device-wide source settings into each, and pushed.
func TestConfigSyncMovesAnUndeliveredEditOntoTheSchedules(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, Host: hostOf(f.srv),
		DeviceConfig: `{"rotate_cron":["0 */6 *","15 9 *"],"timezone":"CET","rotation_mode":"url",` +
			`"image_url":"http://server:9607/image","access_token":"tok"}`,
		ConfigLastUpdated: 100, ConfigUndelivered: true})
	// The first schedule lost its rule but takes the new one: its binding stays
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, "aaaaaaaa"),
		map[string]any{"source": model.SourceFractal}).Code)

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	require.Equal(t, http.StatusOK, rec.Code)
	// The rest of the edit goes along right away
	assert.Equal(t, map[string]any{"timezone": "CET"}, payloadConfig(t, rec))
	eventually(t, func() bool { return len(f.pushes()) == 1 }, "the migrated edit pushed")

	pushed := f.pushes()[0]
	assert.Equal(t, "CET", pushed["timezone"])
	assert.Equal(t, []any{"15 9 *", "0 */6 *"}, pushed["rotate_cron"], "the schedules' rules")
	for _, k := range []string{"rotation_mode", "image_url", "access_token"} {
		assert.NotContains(t, pushed, k)
	}
	// As the firmware carries rules: the new one to the first schedule
	each := map[string]any{"source": "url", "url": "http://server:9607/image", "access_token": "tok", "manage_config": true}
	with := func(id, rule string) map[string]any {
		m := map[string]any{"id": id, "cron": []any{rule}}
		for k, v := range each {
			m[k] = v
		}
		return m
	}
	assert.Equal(t, []any{with("aaaaaaaa", "15 9 *"), with("bbbbbbbb", "0 */6 *")}, pushed["rotate_schedules"])

	eventually(t, func() bool { return !a.reload(d).ConfigUndelivered }, "delivered")
	got := a.reload(d)
	assert.Greater(t, got.ConfigLastUpdated, int64(100), "newer than what the frame has")
	assert.False(t, got.ScheduleEditPending)
	assert.Contains(t, got.DeviceConfig, `"rotate_schedules"`)
	assert.NotContains(t, got.DeviceConfig, `"rotate_cron"`)
	assert.NotContains(t, got.DeviceConfig, `"image_url"`)
	assert.Len(t, a.bindings(d), 1)
}

// The frame applying the rest of an edit advances its timestamp; the edit's
// schedule still waits to be migrated, not overwritten by the next pull.
func TestConfigSyncKeepsTheScheduleEditAFrameGotWithoutIt(t *testing.T) {
	a := newTestApp(t)
	const edit = `{"rotate_cron":["0 8 *","0 */6 *"],"rotation_mode":"url","image_url":"http://server:9607/image","timezone":"CET"}`
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24,
		DeviceConfig: edit, ConfigLastUpdated: 100, ConfigUndelivered: true})

	// No pull this time (no host), but the rest of the edit is sent
	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	assert.Equal(t, map[string]any{"timezone": "CET"}, payloadConfig(t, rec))
	require.True(t, a.reload(d).ScheduleEditPending)

	// It applied that: its timestamp is the newer one now
	f := newScheduleFrame(t)
	require.NoError(t, a.db.Model(&d).Update("host", hostOf(f.srv)).Error)
	rec = a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "200", "X-Config-Format", "2")
	assert.Equal(t, "20", rec.Header().Get("X-Post-Rotate-Wait-Sec"))
	eventually(t, func() bool { return len(f.pushes()) == 1 }, "the edit migrated and pushed")
	schedules := f.pushes()[0]["rotate_schedules"].([]any)
	require.Len(t, schedules, 2)
	for _, s := range schedules {
		assert.Equal(t, "http://server:9607/image", s.(map[string]any)["url"])
	}
	eventually(t, func() bool { return !a.reload(d).ConfigUndelivered }, "delivered")
	got := a.reload(d)
	assert.False(t, got.ScheduleEditPending)
	assert.NotEqual(t, frameSchedules, got.DeviceConfig)
	assert.Contains(t, got.DeviceConfig, "http://server:9607/image")

	// A new save starts over
	require.NoError(t, a.db.Model(&d).Updates(map[string]any{"device_config": edit, "schedule_edit_pending": true}).Error)
	rec = a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID), map[string]any{
		"config": map[string]any{"timezone": "UTC0"}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.False(t, a.reload(d).ScheduleEditPending)
}

// A save to a frame with rotate_schedules sends rotate_cron as their rules.
func TestUpdateDeviceConfigSendsRotateCronAsTheSchedulesRules(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	d, _ := a.device(model.Device{Host: hostOf(f.srv), DeviceConfig: frameSchedules})
	rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID), map[string]any{
		"config": map[string]any{
			"rotate_schedules": []any{map[string]any{"id": "aaaaaaaa", "cron": []any{"0 9 *"}, "source": "storage"}},
			"rotate_cron":      []any{"0 8 *"},
			"rotation_mode":    "url",
			"image_url":        "http://x",
		},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, f.pushes(), 1)
	assert.Equal(t, []any{"0 9 *"}, f.pushes()[0]["rotate_cron"])
	assert.Contains(t, f.pushes()[0], "rotate_schedules")
	assert.NotContains(t, f.pushes()[0], "rotation_mode")
	assert.NotContains(t, f.pushes()[0], "image_url")
}

// A schedule that fetches from this server carries the frame's device token
// and lets the server manage the frame; the fields an edit leaves out keep
// the stored values, and other URLs, even at an /image path, get neither.
func TestUpdateDeviceConfigGivesServerSchedulesTheToken(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	d, _ := a.device(model.Device{Host: hostOf(f.srv), DeviceConfig: `{"rotate_schedules":[` +
		`{"id":"aaaaaaaa","cron":["0 8 *"],"source":"url","url":"https://other/pic","access_token":"theirs",` +
		`"http_header_key":"K","http_header_value":"V","manage_config":false,"future":1},` +
		`{"id":"bbbbbbbb","cron":["0 9 *"],"source":"storage","order":"sequential"}]}`})
	rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID), map[string]any{
		"config": map[string]any{"rotate_schedules": []any{
			map[string]any{"id": "aaaaaaaa", "cron": []any{"0 8 *"}},
			map[string]any{"id": "bbbbbbbb", "cron": []any{"0 9 *"}, "source": "url",
				"url": "http://example.com:9607/image", "manage_config": false},
			map[string]any{"id": "cccccccc", "cron": []any{"0 10 *"}, "source": "url",
				"url": "https://other.example/image", "manage_config": false},
		}}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, f.pushes(), 1)
	schedules := f.pushes()[0]["rotate_schedules"].([]any)
	assert.Equal(t, map[string]any{"id": "cccccccc", "cron": []any{"0 10 *"}, "source": "url",
		"url": "https://other.example/image", "manage_config": false}, schedules[2])
	other, ours := schedules[0].(map[string]any), schedules[1].(map[string]any)
	assert.Equal(t, map[string]any{"id": "aaaaaaaa", "cron": []any{"0 8 *"}, "source": "url",
		"url": "https://other/pic", "access_token": "theirs", "http_header_key": "K", "http_header_value": "V",
		"manage_config": false, "future": 1.0}, other)
	assert.NotEmpty(t, ours["access_token"])
	assert.Equal(t, true, ours["manage_config"])
	assert.Equal(t, "sequential", ours["order"])
	assert.Contains(t, a.reload(d).DeviceConfig, ours["access_token"].(string))

	// Moved to another server, it takes neither the token nor the management
	rec = a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID), map[string]any{
		"config": map[string]any{"rotate_schedules": []any{
			map[string]any{"id": "bbbbbbbb", "cron": []any{"0 9 *"}, "source": "url",
				"url": "https://other.example/image", "access_token": ours["access_token"], "manage_config": true},
		}}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	moved := f.pushes()[1]["rotate_schedules"].([]any)[0].(map[string]any)
	assert.Equal(t, "", moved["access_token"])
	assert.Equal(t, false, moved["manage_config"])
}

// A frame at a host the server can't use is kept awake for a pull once, not
// on every wake, and gets the rest of an edit meanwhile.
func TestConfigSyncTriesAnUnreachableFrameOnlyNowAndThen(t *testing.T) {
	a := newTestApp(t)
	_, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, Host: "127.0.0.1:1",
		DeviceConfig: `{"rotate_cron":["0 8 *"],"timezone":"CET"}`, ConfigLastUpdated: 100, ConfigUndelivered: true})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	assert.Equal(t, "20", rec.Header().Get("X-Post-Rotate-Wait-Sec"))
	assert.Equal(t, map[string]any{"timezone": "CET"}, payloadConfig(t, rec))

	rec = a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	assert.Empty(t, rec.Header().Get("X-Post-Rotate-Wait-Sec"), "not again so soon")
	assert.Equal(t, map[string]any{"timezone": "CET"}, payloadConfig(t, rec))
}

// What a frame without a reachable host was sent is confirmed once it reports
// it; the stored schedule stays in the older form.
func TestConfigSyncConfirmsWhatARemoteFrameWasSent(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24,
		DeviceConfig: `{"rotate_cron":["0 8 *"],"timezone":"CET"}`, ConfigLastUpdated: 100, ConfigUndelivered: true})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	assert.Equal(t, map[string]any{"timezone": "CET"}, payloadConfig(t, rec))
	assert.True(t, a.reload(d).ConfigUndelivered)

	rec = a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "100", "X-Config-Format", "2")
	assert.Empty(t, rec.Header().Get("X-Config-Payload"))
	got := a.reload(d)
	assert.False(t, got.ConfigUndelivered)
	assert.JSONEq(t, `{"rotate_cron":["0 8 *"],"timezone":"CET"}`, got.DeviceConfig)
}

// savingFrame is a frame with rotate_schedules whose config is saved on the
// dashboard while the server pulls it.
func savingFrame(t *testing.T, a *testApp, d *model.Device, saved string) *scheduleFrame {
	t.Helper()
	f := newScheduleFrame(t)
	inner := f.srv.Config.Handler
	f.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/config" && r.Method == http.MethodGet {
			require.NoError(t, a.db.Model(&model.Device{}).Where("id = ?", d.ID).Updates(map[string]any{
				"device_config": saved, "config_last_updated": 300, "config_undelivered": true}).Error)
		}
		inner.ServeHTTP(w, r)
	})
	return f
}

// A pull never overwrites a save made while it waited for the frame.
func TestConfigSyncPullKeepsASaveMadeMeanwhile(t *testing.T) {
	const saved = `{"rotate_cron":["0 9 *"],"timezone":"Asia/Taipei"}`
	for name, tc := range map[string]struct {
		stored, reported, format string
	}{
		"frame newer":          {`{"rotate_cron":["0 8 *"]}`, "200", ""},
		"new firmware":         {`{"rotate_cron":["0 8 *"]}`, "100", "2"},
		"new firmware, edited": {`{"rotate_cron":["0 8 *"]}`, "50", "2"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newTestApp(t)
			d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24,
				DeviceConfig: tc.stored, ConfigLastUpdated: 100})
			f := savingFrame(t, a, &d, saved)
			require.NoError(t, a.db.Model(&d).Update("host", hostOf(f.srv)).Error)

			rec := a.request(http.MethodGet, "/image", nil, tok,
				"X-Config-Last-Updated", tc.reported, "X-Config-Format", tc.format)
			require.Equal(t, "20", rec.Header().Get("X-Post-Rotate-Wait-Sec"))
			eventually(t, func() bool { return a.reload(d).ConfigLastUpdated == 300 }, "saved")
			time.Sleep(300 * time.Millisecond) // the pull's store, had it gone through
			got := a.reload(d)
			assert.Equal(t, saved, got.DeviceConfig)
			assert.EqualValues(t, 300, got.ConfigLastUpdated)
			assert.True(t, got.ConfigUndelivered)
			assert.Empty(t, f.pushes(), "nothing migrated over the save")
		})
	}
}

// The frame's config replacing an undelivered edit, whether the frame posts
// it or "Sync from device" fetches it, drops the bindings of the schedules
// only that edit had: they would never show, yet keep sources in use.
func TestFramesConfigDropsTheDiscardedEditsBindings(t *testing.T) {
	pending := `{"rotate_schedules":[{"id":"cccccccc","cron":["0 9 *"],"source":"url","url":""}]}`
	ids := func(a *testApp, d model.Device) []string {
		var out []string
		for _, b := range a.bindings(d) {
			out = append(out, b.ScheduleID)
		}
		return out
	}
	setup := func(t *testing.T, host string) (*testApp, model.Device, string) {
		a := newTestApp(t)
		d, tok := a.device(model.Device{Name: "Hall", Host: host, DeviceConfig: pending,
			ConfigUndelivered: true, ConfigLastUpdated: 100})
		for _, sid := range []string{"aaaaaaaa", "cccccccc"} {
			require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, sid),
				map[string]any{"source": model.SourceFractal}).Code)
		}
		return a, d, tok
	}

	t.Run("posted by the frame", func(t *testing.T) {
		a, d, tok := setup(t, "")
		require.Equal(t, http.StatusOK, a.request(http.MethodPost, "/api/device-config/sync",
			map[string]any{"config": json.RawMessage(frameSchedules)}, tok).Code)
		assert.Equal(t, []string{"aaaaaaaa"}, ids(a, d))
	})
	t.Run("sync from device", func(t *testing.T) {
		f := newScheduleFrame(t)
		a, d, _ := setup(t, hostOf(f.srv))
		rec := a.admin(http.MethodPost, fmt.Sprintf("/api/devices/%d/refresh", d.ID), nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		got := a.reload(d)
		assert.Equal(t, frameSchedules, got.DeviceConfig)
		assert.False(t, got.ConfigUndelivered)
		assert.Equal(t, []string{"aaaaaaaa"}, ids(a, d))
	})
}

// A dialog opened before the migration saves rotate_cron alone; the next wake
// moves it back onto the frame's schedules, ids and bindings intact.
func TestConfigSyncHealsAStaleRotateCronSave(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24,
		Host: "127.0.0.1:1", DeviceConfig: frameSchedules, ConfigLastUpdated: 100})
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, "aaaaaaaa"),
		map[string]any{"source": model.SourceGallery}).Code)

	rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID), map[string]any{
		"config": map[string]any{"rotate_cron": []string{"0 8 *", "0 */6 *"}, "timezone": "CET"}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	stale := a.reload(d)
	require.True(t, stale.ConfigUndelivered)
	require.NotContains(t, stale.DeviceConfig, "rotate_schedules")

	f := newScheduleFrame(t)
	require.NoError(t, a.db.Model(&d).Update("host", hostOf(f.srv)).Error)
	a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "100", "X-Config-Format", "2")
	eventually(t, func() bool { return len(f.pushes()) == 1 }, "healed and pushed")

	schedules := f.pushes()[0]["rotate_schedules"].([]any)
	require.Len(t, schedules, 2)
	assert.Equal(t, "aaaaaaaa", schedules[0].(map[string]any)["id"])
	assert.Equal(t, "bbbbbbbb", schedules[1].(map[string]any)["id"])
	assert.Equal(t, "CET", f.pushes()[0]["timezone"])
	got := a.reload(d)
	assert.Contains(t, got.DeviceConfig, `"rotate_schedules"`)
	require.Len(t, a.bindings(d), 1)
	assert.Equal(t, "aaaaaaaa", a.bindings(d)[0].ScheduleID)
}

// A format-2 frame's payload carries only the schedule fields that differ
// from what it reported: never a token it has; nothing when all match.
func TestConfigSyncSendsOnlyTheScheduleChanges(t *testing.T) {
	a := newTestApp(t)
	frame := `{"rotate_schedules":[` +
		`{"id":"aaaaaaaa","cron":["0 8 *"],"source":"url","url":"http://s/image","access_token":"long-token","manage_config":true},` +
		`{"id":"bbbbbbbb","cron":["0 */6 *"],"source":"storage","order":"random"}],"timezone":"UTC0"}`
	edited := `{"rotate_schedules":[` +
		`{"id":"aaaaaaaa","cron":["0 9 *"],"source":"url","url":"http://s/image","access_token":"long-token","manage_config":true},` +
		`{"id":"bbbbbbbb","cron":["0 */6 *"],"source":"storage","order":"sequential"}],"timezone":"CET"}`
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24,
		DeviceConfig: edited, FrameConfig: frame, FrameConfigVersion: 50, ConfigLastUpdated: 100})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	cfg := payloadConfig(t, rec)
	assert.Equal(t, []any{
		map[string]any{"id": "aaaaaaaa", "cron": []any{"0 9 *"}},
		map[string]any{"id": "bbbbbbbb", "cron": []any{"0 */6 *"}, "order": "sequential"},
	}, cfg["rotate_schedules"])
	assert.NotContains(t, rec.Header().Get("X-Config-Payload"), "long-token")

	// Schedules the frame has already: none sent
	require.NoError(t, a.db.Model(&d).Update("frame_config", edited).Error)
	rec = a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	assert.Equal(t, map[string]any{"timezone": "CET"}, payloadConfig(t, rec))

	// A schedule left out, or a frame not known: every schedule is sent
	require.NoError(t, a.db.Model(&d).Update("frame_config", `{"rotate_schedules":[`+
		`{"id":"aaaaaaaa","cron":["0 9 *"]},{"id":"bbbbbbbb","cron":["0 */6 *"]},{"id":"cccccccc","cron":["0 1 *"]}]}`).Error)
	rec = a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	assert.Len(t, payloadConfig(t, rec)["rotate_schedules"], 2)
}

// A snapshot older than what the frame reports may miss an edit it got since:
// every setting is sent then, the token too.
func TestConfigSyncSendsFullSchedulesOverAStaleSnapshot(t *testing.T) {
	a := newTestApp(t)
	// The snapshot is from before the frame got save_downloaded_images on
	snapshot := `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 8 *"],"source":"url",` +
		`"url":"http://s/image","access_token":"long-token","save_downloaded_images":false}]}`
	edited := `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 8 *"],"source":"url",` +
		`"url":"http://s/image","access_token":"long-token","save_downloaded_images":false}]}`
	_, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24,
		DeviceConfig: edited, FrameConfig: snapshot, FrameConfigVersion: 40, ConfigLastUpdated: 100})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "60", "X-Config-Format", "2")
	assert.Equal(t, []any{map[string]any{"id": "aaaaaaaa", "cron": []any{"0 8 *"}, "source": "url",
		"url": "http://s/image", "access_token": "long-token", "save_downloaded_images": false}},
		payloadConfig(t, rec)["rotate_schedules"])
}

// bigSchedules is a schedule edit whose payload is over the frame's buffer.
func bigSchedules() string {
	var b strings.Builder
	b.WriteString(`{"timezone":"CET","rotate_schedules":[`)
	for i := 0; i < 7; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"id":"0000000%d","cron":["0 %d *"],"source":"url","url":"https://x/%s","access_token":"%s"}`,
			i, i, strings.Repeat("u", 250), strings.Repeat("t", 1000))
	}
	b.WriteString("]}")
	return b.String()
}

// A schedule edit too large for the payload: the rest goes in it, the
// schedules are pushed straight to the frame, which stays up for it.
func TestConfigSyncPushesSchedulesTooLargeForThePayload(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, Host: hostOf(f.srv),
		DeviceConfig: bigSchedules(), ConfigLastUpdated: 100, ConfigUndelivered: true})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.LessOrEqual(t, len(rec.Header().Get("X-Config-Payload")), maxConfigPayload)
	assert.Equal(t, map[string]any{"timezone": "CET"}, payloadConfig(t, rec))
	assert.Equal(t, "20", rec.Header().Get("X-Post-Rotate-Wait-Sec"))
	eventually(t, func() bool { return len(f.pushes()) == 1 }, "pushed directly")
	assert.Len(t, f.pushes()[0]["rotate_schedules"], 7)
	eventually(t, func() bool { return !a.reload(d).ConfigUndelivered }, "delivered")
	got := a.reload(d)
	assert.False(t, got.ScheduleEditPending)
	assert.Equal(t, got.DeviceConfig, got.FrameConfig)
}

// Without a push, the schedules stay pending though the frame applied the
// rest and reports a newer config: never confirmed, nor pulled over.
func TestConfigSyncKeepsSchedulesTooLargeForThePayloadPending(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24,
		DeviceConfig: bigSchedules(), ConfigLastUpdated: 100, ConfigUndelivered: true})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	assert.Equal(t, map[string]any{"timezone": "CET"}, payloadConfig(t, rec))
	require.True(t, a.reload(d).ScheduleEditPending)

	for _, ts := range []string{"100", "200"} {
		rec = a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", ts, "X-Config-Format", "2")
		assert.Equal(t, map[string]any{"timezone": "CET"}, payloadConfig(t, rec), ts)
		got := a.reload(d)
		assert.True(t, got.ScheduleEditPending, ts)
		assert.True(t, got.ConfigUndelivered, ts)
		assert.Equal(t, bigSchedules(), got.DeviceConfig, ts)
	}
}

// A migrated edit is newer than what the frame reported, even with the
// frame's clock ahead of the server's.
func TestConfigSyncMigratedEditIsNewerThanTheFrame(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, Host: hostOf(f.srv),
		DeviceConfig: `{"rotate_cron":["0 8 *"],"timezone":"CET"}`, ConfigLastUpdated: 100,
		ConfigUndelivered: true, ScheduleEditPending: true})
	ahead := time.Now().Unix() + 3600

	a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", fmt.Sprint(ahead), "X-Config-Format", "2")
	eventually(t, func() bool { return len(f.pushes()) == 1 }, "migrated and pushed")
	eventually(t, func() bool { return !a.reload(d).ConfigUndelivered }, "delivered")
	assert.Greater(t, a.reload(d).ConfigLastUpdated, ahead)
}

// A schedule replaced while the frame sleeps keeps its binding until the
// frame has the edit: a fetch that got it but failed to apply it still names
// the old schedule, and is still served from it. (A remote frame, which
// confirms an edit by reporting its version.)
func TestScheduleBindingOutlivesAnUndeliveredEdit(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Width: 40, Height: 24,
		DeviceConfig: frameSchedules, FrameConfig: frameSchedules})
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, "aaaaaaaa"),
		map[string]any{"source": model.SourceFractal}).Code)

	rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID), map[string]any{
		"config": map[string]any{"rotate_schedules": []any{
			map[string]any{"id": "cccccccc", "cron": []any{"0 9 *"}, "source": "storage"}}}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// The frame (no photo source of its own) asks for the old schedule, twice
	for i := 0; i < 2; i++ {
		rec = a.request(http.MethodGet, "/image", nil, tok, "X-Rotation-Schedule", "aaaaaaaa",
			"X-Config-Last-Updated", "50", "X-Config-Format", "2")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, "cccccccc", payloadConfig(t, rec)["rotate_schedules"].([]any)[0].(map[string]any)["id"])
		assert.Len(t, a.bindings(d), 1)
	}

	// Once it reports the edit, the old schedule's binding goes
	version := a.reload(d).ConfigLastUpdated
	rec = a.request(http.MethodGet, "/image", nil, tok, "X-Rotation-Schedule", "aaaaaaaa",
		"X-Config-Last-Updated", fmt.Sprint(version), "X-Config-Format", "2")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, a.bindings(d))
}

// What a frame keeps only until its edit arrives never holds up a removal:
// the removal takes along what of it refers to the album, and nothing else.
// What the stored config uses still holds the album, and the refusal
// releases nothing.
func TestRetainedBindingsDontBlockARemoval(t *testing.T) {
	a := newTestApp(t)
	// The stored edit moved aaaaaaaa to storage and dropped bbbbbbbb
	edited := `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 8 *"],"source":"storage"},` +
		`{"id":"cccccccc","cron":["0 9 *"],"source":"url","url":"http://example.com:9607/image","access_token":"t"}]}`
	d, _ := a.device(model.Device{Name: "Hall", Source: model.SourceGallery, DeviceConfig: frameSchedules})
	for _, sid := range []string{"aaaaaaaa", "bbbbbbbb", "cccccccc"} {
		require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, sid),
			map[string]any{"source": model.SourceGallery}).Code)
	}
	require.NoError(t, a.db.Model(&d).Update("device_config", edited).Error)
	trips, err := service.CreateGalleryAlbum(a.db, "Trips")
	require.NoError(t, err)
	pets, err := service.CreateGalleryAlbum(a.db, "Pets")
	require.NoError(t, err)
	pick := func(sid string, album model.Album) {
		require.NoError(t, a.db.Create(&model.DeviceScheduleAlbumMapping{DeviceID: d.ID, ScheduleID: sid,
			AlbumID: album.ID}).Error)
	}
	pick("aaaaaaaa", trips)
	pick("bbbbbbbb", pets) // retained, but never picked Trips
	pick("cccccccc", trips)
	ids := func() []string {
		var out []string
		for _, b := range a.bindings(d) {
			out = append(out, b.ScheduleID)
		}
		return out
	}

	// cccccccc, in the stored config on this server, still uses the album
	users, err := service.FramesUsingAlbums(a.db, []uint{trips.ID})
	require.NoError(t, err)
	require.Len(t, users, 1)
	assert.Equal(t, []string{"aaaaaaaa", "bbbbbbbb", "cccccccc"}, ids(), "refused: nothing released")
	// The frame's own source didn't pick Trips: it stays
	assert.Equal(t, model.SourceGallery, a.reload(d).Source)

	// Moved off this server too, nothing holds the album; the frame's own
	// source, on Trips and used by no stored schedule, goes with it
	require.NoError(t, a.db.Create(&model.DeviceAlbumMapping{DeviceID: d.ID, AlbumID: trips.ID}).Error)
	require.NoError(t, a.db.Model(&d).Update("device_config",
		`{"rotate_schedules":[{"id":"cccccccc","cron":["0 9 *"],"source":"storage"}]}`).Error)
	users, err = service.FramesUsingAlbums(a.db, []uint{trips.ID})
	require.NoError(t, err)
	assert.Empty(t, users)
	assert.Equal(t, []string{"bbbbbbbb"}, ids())
	assert.Equal(t, "", a.reload(d).Source)
}

// A direct push retried after a newer save stops rather than send the frame
// the older config.
func TestConfigSyncDirectPushStopsWhenSuperseded(t *testing.T) {
	a := newTestApp(t)
	var posts atomic.Int32
	var d model.Device
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/config" && r.Method == http.MethodPost {
			if posts.Add(1) == 1 {
				// A dashboard save lands while the push fails
				require.NoError(t, a.db.Model(&model.Device{}).Where("id = ?", d.ID).Updates(map[string]any{
					"device_config": `{"timezone":"UTC0"}`, "config_last_updated": 300}).Error)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Write([]byte(`{"status":"success"}`))
			return
		}
		w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	var tok string
	d, tok = a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, Host: hostOf(srv),
		DeviceConfig: bigSchedules(), ConfigLastUpdated: 100, ConfigUndelivered: true})

	a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	eventually(t, func() bool { return posts.Load() == 1 }, "first push")
	time.Sleep(3 * time.Second) // past the retry
	assert.EqualValues(t, 1, posts.Load())
	assert.Equal(t, `{"timezone":"UTC0"}`, a.reload(d).DeviceConfig)
}

// What serves the frame stays until it has the edit: a schedule moved off
// this server keeps its binding, and the frame its photo source, until the
// frame reports the edit; then both go.
func TestServingStateGoesOnlyOnDelivery(t *testing.T) {
	a := newTestApp(t)
	frame := `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 8 *"],"source":"url","url":"http://example.com:9607/image"}]}`
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24,
		DeviceConfig: frame, FrameConfig: frame})
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, "aaaaaaaa"),
		map[string]any{"source": model.SourceDLA}).Code)

	rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID), map[string]any{
		"config": map[string]any{"rotate_schedules": []any{
			map[string]any{"id": "aaaaaaaa", "cron": []any{"0 8 *"}, "source": "url", "url": "http://other.example/a.jpg"}}}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, a.bindings(d), 1)
	assert.Equal(t, model.SourceFractal, a.reload(d).Source)

	version := a.reload(d).ConfigLastUpdated
	rec = a.request(http.MethodGet, "/image", nil, tok, "X-Rotation-Schedule", "aaaaaaaa",
		"X-Config-Last-Updated", fmt.Sprint(version), "X-Config-Format", "2")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, a.bindings(d))
	assert.Equal(t, "", a.reload(d).Source)
	assert.Equal(t, version, a.reload(d).FrameConfigVersion, "the snapshot is of the version it reported")
}

// With no config of the frame's known, a save prunes nothing.
func TestSaveWithoutAFrameSnapshotKeepsBindings(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Host: "127.0.0.1:1", DeviceConfig: frameSchedules})
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, "aaaaaaaa"),
		map[string]any{"source": model.SourceFractal}).Code)
	rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID), map[string]any{
		"config": map[string]any{"rotate_schedules": []any{
			map[string]any{"id": "cccccccc", "cron": []any{"0 9 *"}, "source": "storage"}}}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, a.bindings(d), 1)
}

// Adding a frame keeps the config it reported as what it runs.
func TestAddDeviceKeepsTheFramesConfig(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	rec := a.admin(http.MethodPost, "/api/devices", map[string]any{"host": hostOf(f.srv)})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var d model.Device
	require.NoError(t, a.db.Where("host = ?", hostOf(f.srv)).First(&d).Error)
	assert.Equal(t, frameSchedules, d.FrameConfig)
}

// A migrated edit not yet pushed leaves the bindings of the schedules the
// frame still runs.
func TestMigratedEditKeepsTheFramesBindingsUntilDelivered(t *testing.T) {
	a := newTestApp(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/config" && r.Method == http.MethodGet {
			w.Write([]byte(frameSchedules))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, Host: hostOf(srv),
		DeviceConfig: `{"rotate_cron":["0 */6 *"]}`, ConfigLastUpdated: 100, ConfigUndelivered: true})
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, "aaaaaaaa"),
		map[string]any{"source": model.SourceFractal}).Code)

	a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	eventually(t, func() bool { return service.HasSchedules(a.reload(d).DeviceConfig) }, "migrated")
	time.Sleep(200 * time.Millisecond)
	assert.NotContains(t, a.reload(d).DeviceConfig, "aaaaaaaa")
	assert.Len(t, a.bindings(d), 1, "the frame still runs aaaaaaaa")
}

// A full push from the dashboard delivers the schedules too: they are no
// longer pending, so the frame's own later edits are pulled again.
func TestDirectPushClearsThePendingSchedules(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	d, _ := a.device(model.Device{Host: hostOf(f.srv), DeviceConfig: bigSchedules(), ConfigLastUpdated: 100,
		ConfigUndelivered: true, ScheduleEditPending: true})
	var edit map[string]any
	require.NoError(t, json.Unmarshal([]byte(bigSchedules()), &edit))

	rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID), map[string]any{"config": edit})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, f.pushes(), 1)
	got := a.reload(d)
	assert.False(t, got.ConfigUndelivered)
	assert.False(t, got.ScheduleEditPending)
}

// A frame that got an edit but for its schedule reports it current, yet
// saving the same settings again still pushes them.
func TestUnchangedSaveRetriesAnUndeliveredSchedule(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	const edit = `{"rotate_cron":["0 8 *"],"rotation_mode":"url","image_url":"http://server:9607/image","timezone":"CET"}`
	d, _ := a.device(model.Device{Host: hostOf(f.srv), DeviceConfig: edit, ConfigLastUpdated: 100,
		ScheduleEditPending: true})
	var cfg map[string]any
	require.NoError(t, json.Unmarshal([]byte(edit), &cfg))

	rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID), map[string]any{"config": cfg})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"push_result":"synced"`)
	require.Len(t, f.pushes(), 1)
	assert.Equal(t, []any{"0 8 *"}, f.pushes()[0]["rotate_cron"])
}

// The frame posting its config replaces an edit whose schedule was pending:
// its own later edits are pulled, not overwritten with that edit.
func TestFramePostedConfigClearsThePendingSchedule(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24,
		DeviceConfig: bigSchedules(), ConfigLastUpdated: 100, ConfigUndelivered: true, ScheduleEditPending: true})

	require.Equal(t, http.StatusOK, a.request(http.MethodPost, "/api/device-config/sync",
		map[string]any{"config": json.RawMessage(frameSchedules), "config_last_updated": 200}, tok).Code)
	assert.False(t, a.reload(d).ScheduleEditPending)

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "300", "X-Config-Format", "2")
	assert.Empty(t, rec.Header().Get("X-Config-Payload"), "the frame's newer edit stays")
}

// A save landing while an edit is migrated keeps its schedule's binding: the
// migration prunes with its store, not after it.
func TestMigrationPrunesWithItsStore(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, Host: hostOf(f.srv),
		DeviceConfig: `{"rotate_cron":["0 8 *"],"timezone":"CET"}`, ConfigLastUpdated: 100,
		ConfigUndelivered: true, ScheduleEditPending: true, FrameConfig: frameSchedules})
	const saved = `{"rotate_schedules":[{"id":"dddddddd","cron":["0 9 *"],"source":"url","url":""}]}`
	var once sync.Once
	done := make(chan struct{})
	// The dashboard save, right after the migration's update
	require.NoError(t, a.db.Callback().Update().After("gorm:commit_or_rollback_transaction").
		Register("test:save_meanwhile", func(tx *gorm.DB) {
			if m, ok := tx.Statement.Dest.(map[string]interface{}); !ok || m["frame_config"] == nil {
				return
			}
			once.Do(func() {
				go func() {
					defer close(done)
					assert.NoError(t, a.db.Model(&model.Device{}).Where("id = ?", d.ID).
						Updates(map[string]any{"device_config": saved, "config_last_updated": 999}).Error)
					_, err := service.SetScheduleBinding(a.db, d.ID, "dddddddd", model.SourceFractal, nil, "", nil, nil, nil, service.PageChoice{})
					assert.NoError(t, err)
				}()
				select {
				case <-done:
				case <-time.After(500 * time.Millisecond): // held off until the migration commits
				}
			})
		}))

	a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "100", "X-Config-Format", "2")
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("no migration")
	}
	time.Sleep(200 * time.Millisecond) // anything the migration does after it
	var ids []string
	for _, b := range a.bindings(d) {
		ids = append(ids, b.ScheduleID)
	}
	assert.Contains(t, ids, "dddddddd")
	assert.Empty(t, f.pushes(), "nothing pushed over the save")
}

// The direct push of schedules too large for the payload takes pending
// processing settings along, first, before confirming them delivered.
func TestOversizedPushSendsProcessingSettingsFirst(t *testing.T) {
	a := newTestApp(t)
	var mu sync.Mutex
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			mu.Lock()
			posts = append(posts, r.URL.Path)
			mu.Unlock()
		}
		w.Write([]byte(`{"status":"success"}`))
	}))
	t.Cleanup(srv.Close)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, Host: hostOf(srv),
		DeviceConfig: bigSchedules(), DeviceProcessingSettings: `{"exposure":1.2}`,
		ConfigLastUpdated: 100, ConfigUndelivered: true})

	a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50", "X-Config-Format", "2")
	eventually(t, func() bool { return !a.reload(d).ConfigUndelivered }, "delivered")
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []string{"/api/settings/processing", "/api/config"}, posts)
}

// A dashboard opened at another address than the frame uses doesn't take
// the token or management from a schedule it didn't move.
func TestSaveFromAnotherAddressKeepsAnUnmovedSchedule(t *testing.T) {
	a := newTestApp(t)
	f := newScheduleFrame(t)
	d, _ := a.device(model.Device{Host: hostOf(f.srv), DeviceConfig: `{"rotate_schedules":[]}`})
	n := 0
	save := func(url string, token any) {
		n++
		s := map[string]any{"id": "aaaaaaaa", "cron": []any{"0 8 *"}, "source": "url", "url": url}
		if token != nil {
			s["access_token"] = token
		}
		rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID),
			map[string]any{"config": map[string]any{"rotate_schedules": []any{s}, "device_name": fmt.Sprint(n)}})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}
	save("http://example.com:9607/image", nil)
	token := f.pushes()[0]["rotate_schedules"].([]any)[0].(map[string]any)["access_token"]
	require.NotEmpty(t, token)

	// The frame reaches the server at its LAN address
	lan := strings.ReplaceAll(a.reload(d).DeviceConfig, "http://example.com:9607/image", "http://192.168.1.5:9607/image")
	require.NoError(t, a.db.Model(&d).Update("device_config", lan).Error)
	save("http://192.168.1.5:9607/image", token)
	s := f.pushes()[1]["rotate_schedules"].([]any)[0].(map[string]any)
	assert.Equal(t, token, s["access_token"])
	assert.Equal(t, true, s["manage_config"])

	// A new schedule copying that address keeps them too, unlike one at an
	// address not serving this frame from here
	rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID),
		map[string]any{"config": map[string]any{"rotate_schedules": []any{
			map[string]any{"id": "aaaaaaaa", "cron": []any{"0 8 *"}, "source": "url",
				"url": "http://192.168.1.5:9607/image", "access_token": token},
			map[string]any{"id": "bbbbbbbb", "cron": []any{"0 9 *"}, "source": "url",
				"url": "http://192.168.1.5:9607/image", "access_token": token, "manage_config": true},
			map[string]any{"id": "cccccccc", "cron": []any{"0 10 *"}, "source": "url",
				"url": "http://192.168.1.6:9607/image", "access_token": token, "manage_config": true},
		}}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := f.pushes()[2]["rotate_schedules"].([]any)
	copied, other := got[1].(map[string]any), got[2].(map[string]any)
	assert.Equal(t, token, copied["access_token"])
	assert.Equal(t, true, copied["manage_config"])
	assert.Equal(t, "", other["access_token"])
	assert.Equal(t, false, other["manage_config"])
}

// Pruning goes with the store it follows: nothing when the store didn't
// take, as when a save came in between
func TestStoreThenPruneOnlyAfterTheStore(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{DeviceConfig: `{"rotate_schedules":[{"id":"aaaaaaaa","cron":["0 8 *"],"source":"url"}]}`})
	_, err := service.SetScheduleBinding(a.db, d.ID, "aaaaaaaa", model.SourceFractal, nil, "", nil, nil, nil, service.PageChoice{})
	require.NoError(t, err)
	const without = `{"rotate_schedules":[{"id":"bbbbbbbb","cron":["0 9 *"],"source":"storage"}]}`

	rows, err := storeThenPrune(a.db, d.ID, without, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.Device{}).Where("id = ? AND config_last_updated = ?", d.ID, 999).
			Update("device_config", without)
	})
	require.NoError(t, err)
	assert.Zero(t, rows)
	assert.Len(t, a.bindings(d), 1, "a save came in between: nothing pruned")

	rows, err = storeThenPrune(a.db, d.ID, without, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.Device{}).Where("id = ?", d.ID).Update("device_config", without)
	})
	require.NoError(t, err)
	assert.EqualValues(t, 1, rows)
	assert.Empty(t, a.bindings(d))
}
