package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
)

// listed is the frame as GET /api/devices shows it.
func (a *testApp) listed(t *testing.T, id uint) map[string]interface{} {
	t.Helper()
	rec := a.admin(http.MethodGet, "/api/devices", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var devices []map[string]interface{}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &devices))
	for _, d := range devices {
		if uint(d["id"].(float64)) == id {
			return d
		}
	}
	t.Fatal("frame not listed")
	return nil
}

func report(a *testApp, token, state string) int {
	return a.request(http.MethodPost, "/api/frame-status", map[string]interface{}{
		"state": state, "firmware_version": "v2.28.0", "battery_level": 71,
		"device_id": "aabbccddeeff", "device_name": "ignored",
	}, token).Code
}

func TestFrameReportsItsStatus(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Name: "Study", FirmwareVersion: "v2.27.0"})
	before := a.listed(t, d.ID)
	assert.NotContains(t, before, "online", "unknown until the frame has reported")
	assert.Nil(t, before["seen_at"])

	require.Equal(t, http.StatusOK, report(a, tok, "online"))
	up := a.listed(t, d.ID)
	assert.Equal(t, true, up["online"])
	assert.Equal(t, "v2.28.0", up["firmware_version"])
	assert.EqualValues(t, 71, up["battery_level"])
	assert.NotEmpty(t, up["battery_reported_at"])
	assert.NotEmpty(t, up["seen_at"])
	assert.Equal(t, "Study", up["name"])

	require.Equal(t, http.StatusOK, report(a, tok, "offline"))
	assert.Equal(t, false, a.listed(t, d.ID)["online"])
}

func TestFrameThatStopsReportingGoesOffline(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{})
	require.Equal(t, http.StatusOK, report(a, tok, "online"))
	require.NoError(t, a.db.Model(&model.Device{}).Where("id = ?", d.ID).
		Update("seen_at", time.Now().Add(-model.FrameSilentAfter-time.Second)).Error)
	assert.Equal(t, false, a.listed(t, d.ID)["online"])
}

// One that shows its own pictures has no token: its ID tells which it is.
func TestFrameReportsItsStatusWithoutAToken(t *testing.T) {
	a := newTestApp(t)
	other, _ := a.device(model.Device{Name: "Other"}) // Its ID isn't known
	assert.Equal(t, http.StatusNotFound, report(a, "", "online"))
	d, _ := a.device(model.Device{OTADeviceID: "aabbccddeeff"})
	for _, token := range []string{"", "revoked"} {
		require.Equal(t, http.StatusOK, report(a, token, "online"), token)
		assert.Equal(t, true, a.listed(t, d.ID)["online"])
		require.Equal(t, http.StatusOK, report(a, token, "offline"), token)
		assert.Equal(t, false, a.listed(t, d.ID)["online"])
	}
	assert.NotContains(t, a.listed(t, other.ID), "online")
	assert.Equal(t, http.StatusBadRequest, a.request(http.MethodPost, "/api/frame-status",
		map[string]string{"state": "online"}, "").Code, "whose?")
}

// A token that is no frame's (any more), or a login, leaves it to the ID.
func TestFrameStatusFallsBackToTheID(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{OTADeviceID: "aabbccddeeff"})
	gone, unbound := a.device(model.Device{Name: "Gone"})
	require.Equal(t, http.StatusOK, a.admin(http.MethodDelete, fmt.Sprintf("/api/devices/%d", gone.ID), nil).Code)
	body := map[string]any{"state": "online", "device_id": "aabbccddeeff"}
	online := func() any { return a.listed(t, d.ID)["online"] }
	require.Equal(t, http.StatusOK, a.request(http.MethodPost, "/api/frame-status", body, unbound).Code)
	assert.Equal(t, true, online())
	body["state"] = "offline"
	require.Equal(t, http.StatusOK, a.admin(http.MethodPost, "/api/frame-status", body).Code)
	assert.Equal(t, false, online())
}

// Added while it slept, it is known by its ID from its first report on.
func TestFrameStatusRemembersTheID(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Host: "frame.local"})
	require.Equal(t, http.StatusOK, report(a, tok, "online"))
	require.Equal(t, http.StatusOK, report(a, "", "offline"))
	assert.Equal(t, false, a.listed(t, d.ID)["online"])
	// But never by another's
	known, other := a.device(model.Device{OTADeviceID: "112233445566"})
	require.Equal(t, http.StatusOK, report(a, other, "online"))
	assert.Equal(t, "112233445566", a.reload(known).OTADeviceID)
}

func TestFrameStatusRefusesWhatIsNone(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{OTADeviceID: "aabbccddeeff"})
	assert.Equal(t, http.StatusBadRequest, report(a, tok, "dancing"))
	assert.Equal(t, http.StatusRequestEntityTooLarge, a.request(http.MethodPost, "/api/frame-status",
		map[string]string{"state": "online", "device_name": strings.Repeat("x", 5000)}, tok).Code)
	assert.NotContains(t, a.listed(t, d.ID), "online")
}

func TestFrameStatusWithoutABattery(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{BatteryLevel: 40})
	for _, body := range []map[string]interface{}{
		{"state": "online"}, {"state": "online", "battery_level": 101},
	} {
		require.Equal(t, http.StatusOK, a.request(http.MethodPost, "/api/frame-status", body, tok).Code)
		assert.EqualValues(t, 40, a.listed(t, d.ID)["battery_level"])
	}
}

// A scheduled wake doesn't report online: its image request says so. For
// firmware that never reports, it only tells when the frame was last there.
func TestImageRequestShowsTheFrameIsUp(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{})
	a.request(http.MethodGet, "/image", nil, tok, "X-Battery-Percentage", "55")
	old := a.listed(t, d.ID)
	assert.NotContains(t, old, "online")
	assert.NotEmpty(t, old["seen_at"])
	assert.EqualValues(t, 55, old["battery_level"])

	setConfig := func(cfg string) {
		require.NoError(t, a.db.Model(&model.Device{}).Where("id = ?", d.ID).Update("device_config", cfg).Error)
	}
	// The second has settings this server never read
	for _, cfg := range []string{`{"status_url":"http://nas:9607/api/frame-status"}`, `{}`} {
		setConfig(cfg)
		require.Equal(t, http.StatusOK, report(a, tok, "offline"))
		a.request(http.MethodGet, "/image", nil, tok)
		assert.Equal(t, true, a.listed(t, d.ID)["online"], cfg)
	}
	// Its owner cleared the address: nothing would tell when it sleeps
	setConfig(`{"status_url":""}`)
	a.request(http.MethodGet, "/image", nil, tok)
	assert.NotContains(t, a.listed(t, d.ID), "online")
}

// managedBy is the config of a frame that shows this server's pictures.
func managedBy(url, token, more string) string {
	return fmt.Sprintf(`{"rotate_schedules":[{"id":"a","cron":["0 8 *"],"source":"url","url":%q,`+
		`"access_token":%q,"manage_config":true}]%s}`, url, token, more)
}

func (a *testApp) setDeviceConfig(t *testing.T, id uint, cfg string) {
	t.Helper()
	require.NoError(t, a.db.Model(&model.Device{}).Where("id = ?", id).Update("device_config", cfg).Error)
}

func TestFrameGetsTheStatusURLWithItsNextImage(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, ConfigLastUpdated: 100})
	const image = "https://home.example/frames/image/immich"
	fetch := func(ts int64) *httptest.ResponseRecorder {
		rec := a.request(http.MethodGet, "/image", nil, tok,
			"X-Config-Last-Updated", fmt.Sprint(ts), "X-Config-Format", "2")
		require.Equal(t, http.StatusOK, rec.Code)
		return rec
	}
	a.setDeviceConfig(t, d.ID, managedBy(image, tok, ""))
	assert.Empty(t, fetch(100).Header().Get("X-Config-Payload"), "not known to have the setting")
	assert.False(t, a.reload(d).StatusURLFilled)

	a.setDeviceConfig(t, d.ID, managedBy(image, tok, `,"status_url":""`))
	assert.Equal(t, "https://home.example/frames/api/frame-status", payloadConfig(t, fetch(100))["status_url"])
	stored := a.reload(d)
	require.Greater(t, stored.ConfigLastUpdated, int64(100))
	assert.True(t, stored.ConfigUndelivered)
	assert.Empty(t, fetch(stored.ConfigLastUpdated).Header().Get("X-Config-Payload"))
	assert.False(t, a.reload(d).ConfigUndelivered)

	// Cleared by its owner, it stays so
	a.setDeviceConfig(t, d.ID, managedBy(image, tok, `,"status_url":""`))
	assert.Empty(t, fetch(stored.ConfigLastUpdated).Header().Get("X-Config-Payload"))
}

// Updated to firmware with the setting, the frame's config is read again: it is
// not changed, so nothing else would tell.
func TestFrameUpdatedToHaveAStatusURLGetsIt(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, ConfigLastUpdated: 100})
	const image = "http://nas:9607/image"
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/config" {
			reads.Add(1)
			_, _ = w.Write([]byte(managedBy(image, tok, `,"status_url":""`)))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	require.NoError(t, a.db.Model(&model.Device{}).Where("id = ?", d.ID).Update("host", hostOf(srv)).Error)
	fetch := func(version string) http.Header {
		rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "100",
			"X-Config-Format", "2", "X-Firmware-Version", version)
		require.Equal(t, http.StatusOK, rec.Code)
		return rec.Header()
	}
	a.setDeviceConfig(t, d.ID, managedBy(image, tok, ""))
	for _, version := range []string{"v2.27.0", "dev-abc123", ""} {
		assert.Empty(t, fetch(version).Get("X-Post-Rotate-Wait-Sec"), version)
	}

	assert.Equal(t, "20", fetch("v2.28.0").Get("X-Post-Rotate-Wait-Sec"))
	eventually(t, func() bool {
		_, known := service.StatusURLOf(a.reload(d).DeviceConfig)
		return known
	}, "the config read again")
	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "100",
		"X-Config-Format", "2", "X-Firmware-Version", "v2.28.0")
	assert.Equal(t, "http://nas:9607/api/frame-status", payloadConfig(t, rec)["status_url"])
	assert.Empty(t, rec.Header().Get("X-Post-Rotate-Wait-Sec"))
	assert.EqualValues(t, 1, reads.Load())
	assert.Equal(t, true, a.listed(t, d.ID)["status_url_filled"])
}

// One that can't be read, or has no such setting after all, isn't kept awake
// for it at every image.
func TestFrameWithoutAStatusURLIsNotKeptAwakeAgain(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"refuses": http.NotFound,
		"has none": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(managedBy("http://nas:9607/image", "t", `,"timezone":"CET"`)))
		},
	} {
		t.Run(name, func(t *testing.T) { notKeptAwakeAgain(t, handler, name == "has none") })
	}
}

func notKeptAwakeAgain(t *testing.T, handler http.HandlerFunc, stored bool) {
	a := newTestApp(t)
	srv := httptest.NewServer(handler)
	defer srv.Close()
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, ConfigLastUpdated: 100,
		Host: hostOf(srv)})
	a.setDeviceConfig(t, d.ID, managedBy("http://nas:9607/image", tok, ""))
	for _, want := range []string{"20", ""} {
		rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "100",
			"X-Config-Format", "2", "X-Firmware-Version", "v2.28.0")
		assert.Equal(t, want, rec.Header().Get("X-Post-Rotate-Wait-Sec"))
		if stored {
			eventually(t, func() bool { return strings.Contains(a.reload(d).DeviceConfig, "CET") }, "read")
			// The pull's end follows its store
			time.Sleep(50 * time.Millisecond)
		}
	}
}

func TestFrameKeepsItsOwnStatusURL(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, ConfigLastUpdated: 100})
	a.setDeviceConfig(t, d.ID, managedBy("http://nas:9607/image", tok, `,"status_url":"http://other/x"`))
	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "100", "X-Config-Format", "2")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, rec.Header().Get("X-Config-Payload"))
	assert.True(t, a.reload(d).StatusURLFilled)
}

func TestSavingSchedulesFillsTheStatusURL(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{})
	a.setDeviceConfig(t, d.ID, `{"rotate_schedules":[{"id":"a","cron":["0 8 *"],"source":"storage"}],"status_url":""}`)
	save := func(source, url, status string) string {
		rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID), map[string]any{"config": map[string]any{
			"status_url": status,
			"rotate_schedules": []any{map[string]any{"id": "a", "cron": []string{"0 8 *"}, "source": source,
				"url": url, "manage_config": source == "url"}},
		}})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		u, _ := service.StatusURLOf(a.reload(d).DeviceConfig)
		return u
	}
	const image, status = "http://example.com/image", "http://example.com/api/frame-status"
	assert.Equal(t, status, save("url", image, ""))
	assert.Equal(t, "", save("url", image, ""), "cleared by the user")
	assert.Equal(t, status, save("url", image, status))
	assert.Equal(t, status, save("storage", "", status), "the frame is still listed here")
	assert.Equal(t, status, save("url", image, status))
	assert.Equal(t, status, save("storage", "", status))
	rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID), map[string]any{"config": map[string]any{
		"status_url": status,
		"rotate_schedules": []any{map[string]any{"id": "a", "cron": []string{"0 8 *"}, "source": "url",
			"url": "http://other/image", "access_token": "theirs"}},
	}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	u, _ := service.StatusURLOf(a.reload(d).DeviceConfig)
	assert.Equal(t, "", u, "another server takes over, also from storage")
	assert.Equal(t, "http://ha/x", save("storage", "", "http://ha/x"), "the user's own")
	assert.Equal(t, "http://ha/x", save("url", image, "http://ha/x"))
	// Filled in by the app on the frame, which was then read: cleared all the same
	const filled = `,"status_url":"` + status + `"`
	a.setDeviceConfig(t, d.ID, managedBy(image, "", filled))
	require.NoError(t, a.db.Model(&model.Device{}).Where("id = ?", d.ID).Update("status_url_filled", false).Error)
	assert.Equal(t, "", save("url", image, ""))
	assert.True(t, a.reload(d).StatusURLFilled)
	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/config", d.ID),
		map[string]any{"config": map[string]any{"status_url": "ha/x"}}).Code)
}

// Added with an address in place, its owner can clear it for good.
func TestAddDeviceKnowsAStatusURLInPlace(t *testing.T) {
	a := newTestApp(t)
	cfg := managedBy("http://nas:9607/image", "t", `,"status_url":"http://nas:9607/api/frame-status"`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/config" {
			_, _ = w.Write([]byte(cfg))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	rec := a.admin(http.MethodPost, "/api/devices", map[string]any{"host": hostOf(srv)})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var d model.Device
	require.NoError(t, a.db.First(&d).Error)
	assert.True(t, d.StatusURLFilled)
}
