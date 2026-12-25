package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/btwake"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/stretchr/testify/require"
)

const wakeConfig = `{"bt_wake_enabled":true,"bt_wake_gpio":4,"bt_wake_pins":[4,8],"bt_wake_mac":"AA:BB:CC:DD:EE:FF","timezone":"UTC0"}`

func TestWakeUsesCachedAddressOnly(t *testing.T) {
	a := newTestApp(t)
	var hits atomic.Int32
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/api/system-info":
			fmt.Fprint(w, `{"device_name":"Sleeper","width":800,"height":480,"bt_wake":{"mac":"AA:BB:CC:DD:EE:FF"}}`)
		case "/api/config":
			fmt.Fprint(w, wakeConfig)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer f.Close()
	rec := a.admin("POST", "/api/devices", map[string]string{"host": hostOf(f)})
	require.Equal(t, 201, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "AA:BB")
	d := decodeJSON[model.Device](t, rec)
	require.True(t, d.BTWakeReady)
	require.JSONEq(t, `{"bt_wake_enabled":true,"timezone":"UTC0"}`, d.DeviceConfig)
	require.Equal(t, "AA:BB:CC:DD:EE:FF", a.reload(d).BTWakeMAC)
	path := fmt.Sprintf("/api/devices/%d", d.ID)
	before := hits.Load()
	var calls []string
	var pulseErr error
	a.waker.Send = func(_ context.Context, mac, mode string) error {
		require.Equal(t, btwake.ModePulse, mode)
		calls = append(calls, mac)
		return pulseErr
	}
	rec = a.admin("POST", path+"/wake", `{"mac":"FF:00:00:00:00:00","value":0}`)
	require.Equal(t, 200, rec.Code)
	require.JSONEq(t, `{"status":"sent"}`, rec.Body.String())
	require.Equal(t, []string{"AA:BB:CC:DD:EE:FF"}, calls)
	send := a.waker.Send
	a.waker.Send = func(context.Context, string, string) error {
		require.Equal(t, 409, a.admin("POST", path+"/wake", nil).Code, "one wake at a time")
		return nil
	}
	require.Equal(t, 200, a.admin("POST", path+"/wake", nil).Code)
	a.waker.Send = send
	require.Len(t, calls, 1)
	for err, code := range map[error]int{btwake.ErrConnected: 409, btwake.ErrUnavailable: 503, context.DeadlineExceeded: 504, fmt.Errorf("%w: %w", btwake.ErrUnavailable, context.DeadlineExceeded): 504, btwake.ErrRelease: 502} {
		pulseErr = err
		require.Equal(t, code, a.admin("POST", path+"/wake", nil).Code)
	}
	require.Equal(t, before, hits.Load(), "a sleeping frame has no HTTP server")
	require.Equal(t, 200, a.admin("PUT", path, `{"host":"replacement.local"}`).Code)
	require.Empty(t, a.reload(d).BTWakeMAC)
	require.Empty(t, a.reload(d).BTWakeMode)
	require.Equal(t, 409, a.admin("POST", path+"/wake", nil).Code)
	require.Equal(t, 404, a.admin("POST", "/api/devices/100/wake", nil).Code)
	require.Equal(t, 400, a.admin("POST", "/api/devices/bad/wake", nil).Code)
}

func TestOnlyDirectReadsSetWakeTarget(t *testing.T) {
	a := newTestApp(t)
	const link = `{"bt_wake":{"mode":"link","mac":"AA:BB:CC:DD:EE:FF"}}`
	var info atomic.Value
	info.Store(link)
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/system-info":
			fmt.Fprint(w, info.Load())
		case "/api/config":
			fmt.Fprint(w, wakeConfig)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer f.Close()
	d, token := a.device(model.Device{Host: hostOf(f), OTAChannel: "stable", PendingOTAChannel: "dev"})
	path := fmt.Sprintf("/api/devices/%d", d.ID)
	require.Equal(t, 403, a.request("POST", path+"/wake", nil, token).Code)
	body := `{"config":` + wakeConfig + `}`
	require.Equal(t, 400, a.admin("PUT", path+"/config", body).Code)
	require.Equal(t, 200, a.request("POST", "/api/device-config/sync", body, token).Code)
	d = a.reload(d)
	require.Empty(t, d.BTWakeMAC)
	require.JSONEq(t, `{"bt_wake_enabled":true,"timezone":"UTC0"}`, d.DeviceConfig)
	ok, err := a.images.pullOnce(d, 100, false)
	require.NoError(t, err)
	require.True(t, ok)
	d = a.reload(d)
	require.Equal(t, "AA:BB:CC:DD:EE:FF", d.BTWakeMAC)
	require.NotContains(t, d.DeviceConfig, "bt_wake_gpio")
	require.Equal(t, btwake.ModeLink, d.BTWakeMode)
	require.Equal(t, 400, a.admin("PUT", path+"/config", `{"config":{"bt_wake_mode":"pulse"}}`).Code)
	require.Equal(t, 200, a.request("POST", "/api/device-config/sync", body, token).Code)
	require.Equal(t, 200, a.admin("PUT", path, map[string]string{"host": hostOf(f), "name": "Renamed"}).Code)
	a.waker.Send = func(_ context.Context, mac, mode string) error {
		require.Equal(t, d.BTWakeMAC, mac)
		require.Equal(t, btwake.ModeLink, mode)
		return nil
	}
	require.Equal(t, 200, a.admin("POST", path+"/wake", `{"bt_wake_mode":"pulse"}`).Code)
	info.Store(strings.Replace(link, `"link"`, `"pulse"`, 1))
	require.Equal(t, 200, a.admin("POST", path+"/refresh", nil).Code)
	require.Equal(t, btwake.ModePulse, a.reload(d).BTWakeMode)
	require.Equal(t, "dev", a.reload(d).PendingOTAChannel)
	info.Store(strings.Replace(link, `"link"`, `null`, 1))
	_, err = a.images.pullOnce(a.reload(d), 200, false)
	require.NoError(t, err)
	require.Equal(t, 409, a.admin("POST", path+"/wake", nil).Code)
	require.Empty(t, a.reload(d).BTWakeMAC)
	require.Empty(t, a.reload(d).BTWakeMode)

	info.Store(`{}`)
	rec := a.admin("POST", path+"/refresh", nil)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	require.False(t, decodeJSON[model.Device](t, rec).BTWakeReady)
	require.Empty(t, a.reload(d).BTWakeMAC)
	require.Empty(t, a.reload(d).BTWakeMode)
}

func TestOnlyTheWakeSwitchIsStoredAndSent(t *testing.T) {
	require.JSONEq(t, `{"bt_wake_enabled":true,"timezone":"UTC0"}`, service.StripWakeConfig(wakeConfig))
	for _, raw := range []string{`{"timezone":"UTC0"}`, `{oops`, ``} {
		require.Equal(t, raw, service.StripWakeConfig(raw))
	}
	for _, raw := range []string{wakeConfig, strings.Replace(wakeConfig, "{", `{"bt_wake_mode":"link","rotate_schedules":[],"ota_channel":"dev",`, 1)} {
		for _, omit := range []bool{false, true} {
			payload := buildConfigPayload(&model.Device{DeviceConfig: raw}, omit, true, 0)
			require.Contains(t, payload, "timezone")
			require.Contains(t, payload, `"bt_wake_enabled":true`)
			require.Equal(t, 1, strings.Count(payload, "bt_wake_"), payload)
			require.NotContains(t, payload, "ota_channel")
		}
	}
}

func TestOldWakeConfigIsPrivateAndNotTrusted(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Host: "frame.local", DeviceConfig: wakeConfig})
	path := fmt.Sprintf("/api/devices/%d", d.ID)
	for _, rec := range []*httptest.ResponseRecorder{
		a.admin("GET", "/api/devices", nil),
		a.admin("PUT", path, map[string]string{"name": "Frame", "host": "frame.local"}),
		a.admin("GET", path+"/config", nil),
	} {
		require.Equal(t, 200, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "bt_wake_mac")
		require.NotContains(t, rec.Body.String(), "AA:BB")
		require.Contains(t, rec.Body.String(), "UTC0")
	}
	rec := a.admin("GET", path+"/config", nil)
	require.Equal(t, 200, a.admin("PUT", path+"/config", rec.Body.String()).Code)
	require.Empty(t, a.reload(d).BTWakeMAC)
	require.Equal(t, 409, a.admin("POST", path+"/wake", nil).Code)
}

// The server may turn Bluetooth wake on and off. Waking follows once the frame
// has the change.
func TestWakeIsSwitchedOnTheServer(t *testing.T) {
	a := newTestApp(t)
	var on, asleep atomic.Bool
	var pushed atomic.Value
	on.Store(true)
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asleep.Load() {
			http.Error(w, "asleep", http.StatusServiceUnavailable)
			return
		}
		switch {
		case r.URL.Path == "/api/system-info" && on.Load():
			fmt.Fprint(w, `{"bt_wake":{"mode":"link","mac":"AA:BB:CC:DD:EE:FF"}}`)
		case r.URL.Path == "/api/config" && r.Method == "POST":
			var cfg map[string]any
			_ = json.NewDecoder(r.Body).Decode(&cfg)
			pushed.Store(cfg)
			on.Store(cfg["bt_wake_enabled"] == true)
			fmt.Fprint(w, `{}`)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer f.Close()
	d, _ := a.device(model.Device{Host: hostOf(f), DeviceConfig: `{"bt_wake_enabled":true,"timezone":"UTC0"}`,
		BTWakeMAC: "AA:BB:CC:DD:EE:FF", BTWakeMode: btwake.ModeLink})
	path := fmt.Sprintf("/api/devices/%d/config", d.ID)
	save := func(value string) *httptest.ResponseRecorder {
		return a.admin("PUT", path, `{"config":{"timezone":"UTC0","bt_wake_enabled":`+value+`}}`)
	}
	for _, bad := range []string{`1`, `"true"`, `null`} {
		require.Equal(t, 400, save(bad).Code, bad)
	}
	require.Equal(t, 200, save(`false`).Code)
	require.Equal(t, false, pushed.Load().(map[string]any)["bt_wake_enabled"])
	require.Empty(t, a.reload(d).BTWakeMAC)
	require.Empty(t, a.reload(d).BTWakeMode)
	require.Equal(t, 200, save(`true`).Code)
	require.Equal(t, "AA:BB:CC:DD:EE:FF", a.reload(d).BTWakeMAC)
	require.Equal(t, btwake.ModeLink, a.reload(d).BTWakeMode)

	// A push loaded before another one switched it, and one in the background
	client, release, err := service.FrameClientAt(a.db, d.ID, d.Host)
	require.NoError(t, err)
	stale := a.reload(d)
	require.Equal(t, 200, save(`false`).Code)
	on.Store(true)
	a.images.followWakeSwitch(client, stale, map[string]any{"bt_wake_enabled": true})
	require.Equal(t, "AA:BB:CC:DD:EE:FF", a.reload(d).BTWakeMAC)
	require.NoError(t, a.images.pushStored(client, stale, map[string]any{"bt_wake_enabled": false}))
	require.Empty(t, a.reload(d).BTWakeMAC)
	require.NoError(t, a.images.pushStored(client, stale, map[string]any{"bt_wake_enabled": true}))
	require.Equal(t, "AA:BB:CC:DD:EE:FF", a.reload(d).BTWakeMAC)
	release()
	require.Equal(t, 200, save(`true`).Code)

	// Not on the frame yet: it can still be woken
	asleep.Store(true)
	a.waker.Send = func(context.Context, string, string) error { return btwake.ErrUnavailable }
	rec := save(`false`)
	require.Equal(t, 200, rec.Code)
	require.Contains(t, rec.Body.String(), "offline")
	require.Equal(t, "AA:BB:CC:DD:EE:FF", a.reload(d).BTWakeMAC)
	require.Contains(t, a.reload(d).DeviceConfig, `"bt_wake_enabled":false`)
}

// Whatever the config says: what wakes a frame is in its system info.
func TestWakeTargetFollowsSystemInfo(t *testing.T) {
	const mac = "AA:BB:CC:DD:EE:FF"
	a := newTestApp(t)
	var info atomic.Value
	info.Store(`{"width":800,"height":480,"bt_wake":{"mac":"` + mac + `"}}`)
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != "/api/system-info":
			fmt.Fprint(w, strings.Replace(wakeConfig, mac, "11:22:33:44:55:66", 1))
		case info.Load() == "":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			fmt.Fprint(w, info.Load())
		}
	}))
	defer f.Close()
	rec := a.admin("POST", "/api/devices", map[string]string{"host": hostOf(f)})
	require.Equal(t, 201, rec.Code, rec.Body.String())
	d := a.reload(decodeJSON[model.Device](t, rec))
	require.Equal(t, mac, d.BTWakeMAC, "added")
	require.Equal(t, btwake.ModePulse, d.BTWakeMode)

	ts := int64(100)
	pull := func() string {
		ts += 100
		ok, err := a.images.pullOnce(a.reload(d), ts, false)
		require.NoError(t, err)
		require.True(t, ok)
		return a.reload(d).BTWakeMAC
	}
	sync := func() string {
		rec := a.admin("POST", fmt.Sprintf("/api/devices/%d/refresh", d.ID), nil)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		return a.reload(d).BTWakeMAC
	}
	require.Equal(t, mac, pull())
	require.Equal(t, mac, sync())
	require.Equal(t, 200, a.admin("PUT", fmt.Sprintf("/api/devices/%d/config", d.ID), `{"config":{"timezone":"UTC1"}}`).Code)
	require.Equal(t, mac, a.reload(d).BTWakeMAC, "a settings push says nothing about it")

	info.Store(`{"width":800,"height":480,"bt_wake":{}}`)
	require.Equal(t, mac, pull(), "the frame could not read it this boot")
	require.Equal(t, mac, sync())
	info.Store(`{"width":800,"height":480,"bt_wake":{"mode":"link","mac":"` + mac + `"}}`)
	require.Equal(t, mac, pull())
	require.Equal(t, btwake.ModeLink, a.reload(d).BTWakeMode)
	info.Store("")
	require.Equal(t, mac, pull(), "no answer changes nothing")

	info.Store(`{"width":800,"height":480}`)
	require.Empty(t, pull(), "turned off, or the module is gone")
	info.Store(`{"width":800,"height":480,"bt_wake":{"mac":"` + mac + `"}}`)
	require.Equal(t, mac, pull(), "learned by a pull")
	info.Store(`{"width":800,"height":480,"bt_wake":{"mac":""}}`)
	require.Empty(t, pull(), "the owner removed the address")
	info.Store(`{"width":800,"height":480,"bt_wake":{"mac":"` + mac + `"}}`)
	require.Equal(t, mac, sync(), "learned by a sync")
	info.Store(`{"width":800,"height":480}`)
	require.Empty(t, sync())
}

// sleepingFrame is asleep at host until boot; calls counts what reaches it.
func sleepingFrame(t *testing.T) (host string, boot func(), calls func(path string) int) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	host = l.Addr().String()
	l.Close()
	var mu sync.Mutex
	seen := map[string]int{}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.Method+" "+r.URL.Path]++
		mu.Unlock()
		fmt.Fprint(w, `{"version":"2.20.0","bt_wake":{"mac":"AA:BB:CC:DD:EE:FF"}}`)
	}))
	t.Cleanup(srv.Close)
	boot = func() {
		srv.Listener.Close()
		srv.Listener, err = net.Listen("tcp", host)
		require.NoError(t, err)
		srv.Start()
	}
	return host, boot, func(path string) int {
		mu.Lock()
		defer mu.Unlock()
		return seen[path]
	}
}

func TestDashboardPushWakesTheFrame(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	host, boot, calls := sleepingFrame(t)
	d, _ := a.device(model.Device{Host: host, Width: 64, Height: 40, BTWakeMAC: "AA:BB:CC:DD:EE:FF", BTWakeMode: "pulse"})
	push := func() *httptest.ResponseRecorder {
		return a.admin("POST", fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": a.uploadPhoto(64, 40)})
	}
	rec := push() // the app's waker has no Bluetooth
	require.Equal(t, 503, rec.Code)
	require.Contains(t, rec.Body.String(), "the frame is asleep and could not be woken: "+btwake.ErrUnavailable.Error())

	a.waker.Send = func(context.Context, string, string) error { boot(); return nil }
	rec = push()
	require.Equal(t, 200, rec.Code, rec.Body.String())
	require.Equal(t, 1, calls("POST /api/display-image"))
}

func TestSettingsSaveWakesTheFrame(t *testing.T) {
	a := newTestApp(t)
	host, boot, calls := sleepingFrame(t)
	d, _ := a.device(model.Device{Host: host, DeviceConfig: `{"timezone":"UTC0"}`, BTWakeMAC: "AA:BB:CC:DD:EE:FF", BTWakeMode: "pulse"})
	save := func(tz string) string {
		rec := a.admin("PUT", fmt.Sprintf("/api/devices/%d/config", d.ID), `{"config":{"timezone":"`+tz+`"}}`)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		return decodeJSON[map[string]any](t, rec)["push_result"].(string)
	}
	require.Equal(t, "offline", save("UTC1"))
	require.True(t, a.reload(d).ConfigUndelivered, "kept for the next image fetch")

	signals := 0
	a.waker.Send = func(context.Context, string, string) error { signals++; boot(); return nil }
	require.Equal(t, "synced", save("UTC1"), "saved again, the pending edit is retried")
	require.Equal(t, 1, signals)
	require.Equal(t, 1, calls("POST /api/config"))
	require.False(t, a.reload(d).ConfigUndelivered)
	require.Equal(t, "unchanged", save("UTC1"))
	require.Equal(t, "synced", save("UTC2"))
	require.Equal(t, 1, signals, "neither an unchanged save nor an awake frame needs a wake")
}

// cancelled sends an admin request whose client gives up during the wake,
// which then succeeds.
func (a *testApp) cancelled(method, path, body string, boot func()) {
	a.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release, woken := make(chan struct{}), make(chan struct{})
	a.waker.Send = func(context.Context, string, string) error {
		defer close(woken)
		cancel()
		<-release
		boot()
		return nil
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.token)
	done := make(chan struct{})
	go func() { defer close(done); a.e.ServeHTTP(httptest.NewRecorder(), req) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		a.t.Error("the request waits for the whole wake")
	}
	close(release)
	<-done
	<-woken
}

func TestCancelledPhotoPushIsNotSent(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	host, boot, calls := sleepingFrame(t)
	d, _ := a.device(model.Device{Host: host, Width: 64, Height: 40, BTWakeMAC: "AA:BB:CC:DD:EE:FF", BTWakeMode: "pulse"})
	a.cancelled("POST", fmt.Sprintf("/api/devices/%d/push", d.ID), fmt.Sprintf(`{"image_id":%d}`, a.uploadPhoto(64, 40)), boot)
	require.Zero(t, calls("POST /api/display-image"))
}

func TestCancelledSettingsSaveIsDeliveredLater(t *testing.T) {
	a := newTestApp(t)
	host, boot, calls := sleepingFrame(t)
	d, token := a.device(model.Device{Host: host, Source: model.SourceFractal, DeviceConfig: `{"timezone":"UTC0"}`,
		BTWakeMAC: "AA:BB:CC:DD:EE:FF", BTWakeMode: "pulse"})
	a.cancelled("PUT", fmt.Sprintf("/api/devices/%d/config", d.ID), `{"config":{"timezone":"UTC1"}}`, boot)
	require.Zero(t, calls("POST /api/config"))
	require.True(t, a.reload(d).ConfigUndelivered)
	rec := a.request("GET", "/image", nil, token, "X-Config-Last-Updated", "1")
	require.Contains(t, rec.Header().Get("X-Config-Payload"), `"timezone":"UTC1"`)
}
