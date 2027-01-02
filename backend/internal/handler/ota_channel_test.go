package handler

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOTAChannelQueueAndWake(t *testing.T) {
	a := newTestApp(t)
	var asleep, busy atomic.Bool
	var puts atomic.Int32
	frame := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pass, _ := r.BasicAuth()
		assert.Equal(t, "secret", pass)
		if asleep.Load() {
			panic(http.ErrAbortHandler)
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/ota/status":
			io.WriteString(w, `{"channel":"stable"}`)
		case "GET /api/system-info":
			io.WriteString(w, `{"device_id":"abc"}`)
		case "PUT /api/ota/channel":
			puts.Add(1)
			body, _ := io.ReadAll(r.Body)
			assert.JSONEq(t, `{"channel":"dev"}`, string(body))
			if busy.Load() {
				w.WriteHeader(http.StatusConflict)
				return
			}
			io.WriteString(w, `{"status":"success"}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer frame.Close()
	d, token := a.device(model.Device{Host: hostOf(frame), HTTPPassword: "secret", DeviceConfig: `{"auto_update":true}`, ConfigLastUpdated: 33})
	url := fmt.Sprintf("/api/devices/%d/ota/channel", d.ID)
	change := map[string]string{"host": d.Host, "channel": "dev", "device_id": "abc"}
	assert.Equal(t, 403, a.request("PUT", url, change, token).Code)
	assert.Equal(t, 400, a.admin("PUT", url, `{"channel":"nightly"}`).Code)
	get := func() service.OTAChannel {
		return decodeJSON[service.OTAChannel](t, a.admin("GET", url+"?host="+d.Host, nil))
	}
	assert.Equal(t, service.OTAChannel{Host: d.Host, Channel: "stable", DeviceID: "abc", State: "online"}, get())
	asleep.Store(true)
	queue := func() service.OTAChannel {
		rec := a.admin("PUT", url, change)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		return decodeJSON[service.OTAChannel](t, rec)
	}
	assert.Equal(t, "offline", queue().State)
	assert.Equal(t, "dev", a.reload(d).PendingOTAChannel)
	assert.Equal(t, "stable", get().Channel)
	assert.Equal(t, 200, a.admin("DELETE", url, change).Code)
	assert.Empty(t, a.reload(d).PendingOTAChannel)
	asleep.Store(false)
	busy.Store(true)
	assert.Equal(t, "busy", queue().State)
	assert.Equal(t, int32(1), puts.Load())
	busy.Store(false)
	// Even without an image, the frame keeps the HTTP server up for the PUT.
	rec := a.request("GET", "/image", nil, token, "X-OTA-Channel", "dev", "X-Config-Last-Updated", "33")
	assert.Equal(t, 400, rec.Code)
	assert.Equal(t, "20", rec.Header().Get("X-Post-Rotate-Wait-Sec"))
	require.Eventually(t, func() bool { return a.reload(d).PendingOTAChannel == "" }, 3*time.Second, 20*time.Millisecond)
	assert.Equal(t, int32(2), puts.Load())
	saved := a.reload(d)
	assert.Equal(t, "dev", saved.OTAChannel)
	assert.Equal(t, d.DeviceConfig, saved.DeviceConfig)
	assert.Equal(t, d.ConfigLastUpdated, saved.ConfigLastUpdated)
	a.request("GET", "/image", nil, token, "X-OTA-Channel", "stable", "X-Config-Last-Updated", "33")
	assert.Equal(t, "stable", a.reload(d).OTAChannel)
	assert.Equal(t, int32(2), puts.Load())
}

func TestOTAChannelRequiresSameHostAndIdentity(t *testing.T) {
	a := newTestApp(t)
	var legacy, original atomic.Bool
	frame := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "GET", r.Method)
		if original.Load() {
			io.WriteString(w, `{"device_id":"original","channel":"stable"}`)
			return
		}
		if legacy.Load() {
			io.WriteString(w, `{"state":"idle"}`)
			return
		}
		io.WriteString(w, `{"device_id":"replacement","channel":"stable"}`)
	}))
	defer frame.Close()
	d, token := a.device(model.Device{Host: hostOf(frame), OTADeviceID: "original", OTAChannel: "stable", PendingOTAChannel: "dev"})
	url := fmt.Sprintf("/api/devices/%d/ota/channel", d.ID)
	change := map[string]string{"host": d.Host, "channel": "dev", "device_id": "original"}
	a.request("GET", "/image", nil, token, "X-OTA-Channel", "stable")
	require.Eventually(t, func() bool { return a.reload(d).PendingOTAChannel == "" }, 2*time.Second, 10*time.Millisecond)
	a.request("GET", "/image", nil, token, "X-OTA-Channel", "dev")
	// Its work for the pictures goes on in the background: a worker still
	// there would deliver the change that is made below
	require.Eventually(t, func() bool {
		_, running := a.images.otaDeliveries.Load(channelTarget{d.ID, d.Host})
		return !running
	}, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, "original", a.reload(d).OTADeviceID)
	assert.Empty(t, a.reload(d).OTAChannel)
	assert.Equal(t, "changed", decodeJSON[service.OTAChannel](t, a.admin("GET", url+"?host="+d.Host, nil)).State)
	assert.Empty(t, a.reload(d).PendingOTAChannel)
	assert.Equal(t, 409, a.admin("PUT", url, change).Code)
	legacy.Store(true)
	assert.Empty(t, decodeJSON[service.OTAChannel](t, a.admin("GET", url+"?host="+d.Host, nil)).Channel)
	assert.Empty(t, a.reload(d).OTAChannel)
	original.Store(true)
	status, err := service.FrameOTAChannel(a.db, d.ID, service.OTARequest{Host: d.Host, Wake: true})
	require.NoError(t, err)
	assert.Equal(t, "stable", status.Channel)
	require.NoError(t, a.db.Model(&d).UpdateColumn("pending_ota_channel", "dev").Error)
	rec := a.admin("PUT", strings.TrimSuffix(url, "/ota/channel"), map[string]any{"name": "another", "host": "new.local"})
	require.Equal(t, 200, rec.Code, rec.Body.String())
	assert.Empty(t, a.reload(d).OTAChannel)
	assert.Empty(t, a.reload(d).PendingOTAChannel)
	assert.Equal(t, 409, a.admin("PUT", url, change).Code)
}

func TestConfigCannotSwitchOTAChannel(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{DeviceConfig: `{"auto_update":true,"Channel":"dev","dev_channel":true,"ota_channel":"dev"}`})
	rec := a.admin("PUT", fmt.Sprintf("/api/devices/%d/config", d.ID), `{"config":{"CHANNEL":"dev"}}`)
	assert.Equal(t, 400, rec.Code)
	for _, skip := range []bool{true, false} {
		assert.JSONEq(t, `{"config":{"auto_update":true}}`, buildConfigPayload(&d, skip, false, 0))
	}
}

func TestOTAChannelFirstReportAndDirectSelection(t *testing.T) {
	a := newTestApp(t)
	var puts atomic.Int32
	frame := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ota/status":
			io.WriteString(w, `{"channel":"stable","device_id":"123"}`)
		case "/api/ota/channel":
			puts.Add(1)
			io.WriteString(w, `{"status":"success"}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer frame.Close()
	d, token := a.device(model.Device{Host: hostOf(frame)})
	url := fmt.Sprintf("/api/devices/%d/ota/channel", d.ID)
	rec := a.request("GET", "/image", nil, token, "X-OTA-Channel", "stable")
	require.Equal(t, "20", rec.Header().Get("X-Post-Rotate-Wait-Sec"))
	require.Eventually(t, func() bool { return a.reload(d).OTADeviceID == "123" }, 3*time.Second, 10*time.Millisecond)
	assert.Zero(t, puts.Load())
	rec = a.request("GET", "/image", nil, token, "X-OTA-Channel", "stable")
	assert.Empty(t, rec.Header().Get("X-Post-Rotate-Wait-Sec"))
	change := map[string]string{"host": d.Host, "channel": "dev"}
	assert.Equal(t, 409, a.admin("PUT", url, change).Code)
	change["device_id"] = "123"
	result := decodeJSON[service.OTAChannel](t, a.admin("PUT", url, change))
	assert.Equal(t, "dev", result.Channel)
	assert.Empty(t, result.Pending)
	assert.Equal(t, int32(1), puts.Load())
	assert.Equal(t, "dev", a.reload(d).OTAChannel)
}

func TestOTAChannelRefusalAndRedirect(t *testing.T) {
	a := newTestApp(t)
	var requests atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("redirect followed")
	}))
	defer target.Close()
	frame := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "" {
			w.WriteHeader(401)
			return
		}
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer frame.Close()
	for _, password := range []string{"wrong", ""} {
		d, _ := a.device(model.Device{Host: hostOf(frame), HTTPPassword: password, OTAChannel: "stable", OTADeviceID: "abc"})
		url := fmt.Sprintf("/api/devices/%d/ota/channel?host=%s", d.ID, d.Host)
		result := decodeJSON[service.OTAChannel](t, a.admin("GET", url, nil))
		assert.Equal(t, "stable", result.Channel)
		if password != "" {
			assert.Equal(t, "auth", result.State)
			assert.True(t, a.reload(d).AuthRequired)
			a.admin("GET", url, nil)
			assert.Equal(t, int32(1), requests.Load())
		} else {
			assert.Equal(t, "error", result.State)
		}
	}
}

func TestOTAProbeCanRetryAfterMissedWake(t *testing.T) {
	h := new(ImageHandler)
	now := time.Now()
	require.True(t, h.mayProbeChannel(1, now))
	require.False(t, h.mayProbeChannel(1, now.Add(time.Minute)))
	require.True(t, h.mayProbeChannel(2, now))
	require.True(t, h.mayProbeChannel(1, now.Add(pullRetry)))
	assert.Greater(t, channelRetryWindow, 30*time.Second+postRotateWaitSec*time.Second)
	target := channelTarget{1, "frame.local"}
	assert.True(t, h.extendChannelWindow(target, now))
	first, _ := h.otaDeliveries.Load(target)
	assert.False(t, h.extendChannelWindow(target, now.Add(time.Minute)))
	assert.False(t, h.otaDeliveries.CompareAndDelete(target, first))
	deadline, _ := h.otaDeliveries.Load(target)
	assert.Equal(t, now.Add(time.Minute+channelRetryWindow), deadline)
}

func TestOTAChannelDoesNotBlockConfigSync(t *testing.T) {
	a := newTestApp(t)
	started, release := make(chan struct{}), make(chan struct{})
	frame := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		io.WriteString(w, `{"channel":"stable","device_id":"test"}`)
	}))
	defer frame.Close()
	d, _ := a.device(model.Device{Host: hostOf(frame)})
	done := make(chan error, 1)
	go func() {
		_, err := service.FrameOTAChannel(a.db, d.ID, service.OTARequest{Host: d.Host})
		done <- err
	}()
	select {
	case <-started:
		mu := service.FrameSyncLock(a.db, d.ID)
		if mu.TryLock() {
			mu.Unlock()
		} else {
			t.Error("OTA held the config sync lock while waiting for the frame")
		}
	case <-time.After(3 * time.Second):
		t.Error("frame did not receive the OTA request")
	}
	close(release)
	require.NoError(t, <-done)
}

func TestOTAChannelUsesIdentitySeenAtEnrollment(t *testing.T) {
	a := newTestApp(t)
	frame := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		switch r.URL.Path {
		case "/api/system-info":
			io.WriteString(w, `{"device_name":"First","device_id":"original","width":800,"height":480}`)
		case "/api/ota/status":
			io.WriteString(w, `{"channel":"stable","device_id":"replacement"}`)
		default:
			io.WriteString(w, `{}`)
		}
	}))
	defer frame.Close()
	rec := a.admin("POST", "/api/devices", map[string]string{"host": hostOf(frame)})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	d := decodeJSON[model.Device](t, rec)
	assert.Equal(t, "original", a.reload(d).OTADeviceID)
	path := fmt.Sprintf("/api/devices/%d/ota/channel", d.ID)
	status := decodeJSON[service.OTAChannel](t, a.admin("GET", path+"?host="+d.Host, nil))
	assert.Equal(t, "changed", status.State)
	assert.Equal(t, "original", a.reload(d).OTADeviceID)
	rec = a.admin("PUT", path, map[string]string{"host": d.Host, "channel": "dev", "device_id": "replacement"})
	assert.Equal(t, http.StatusConflict, rec.Code)
}

func TestOTAChannelDeleteWaitsForInFlightDelivery(t *testing.T) {
	a := newTestApp(t)
	started, release := make(chan struct{}), make(chan struct{})
	var deleted, put atomic.Bool
	frame := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			assert.False(t, deleted.Load(), "must not send an OTA request after deletion")
			put.Store(true)
			io.WriteString(w, `{"status":"success"}`)
			return
		}
		close(started)
		<-release
		io.WriteString(w, `{"channel":"stable","device_id":"original"}`)
	}))
	defer frame.Close()
	d, _ := a.device(model.Device{Host: hostOf(frame), OTAChannel: "stable", PendingOTAChannel: "dev", OTADeviceID: "original"})
	delivery := make(chan error, 1)
	go func() {
		_, err := service.FrameOTAChannel(a.db, d.ID, service.OTARequest{Host: d.Host, Wake: true})
		delivery <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("frame did not receive the OTA status request")
	}
	removed := make(chan int, 1)
	go func() {
		rec := a.admin(http.MethodDelete, fmt.Sprintf("/api/devices/%d", d.ID), nil)
		deleted.Store(true)
		removed <- rec.Code
	}()
	select {
	case code := <-removed:
		t.Errorf("delete returned %d before delivery finished", code)
		removed <- code
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	require.NoError(t, <-delivery)
	require.Equal(t, http.StatusOK, <-removed)
	assert.True(t, put.Load())
	_, err := service.FrameOTAChannel(a.db, d.ID, service.OTARequest{Host: d.Host, Wake: true})
	require.Error(t, err)
}

func TestOTAChannelEnrollmentIgnoresNonStringID(t *testing.T) {
	a := newTestApp(t)
	bridge := newFakeFrame(t, `{"device_id":123,"device_name":"Bridge","width":1200,"height":1600}`)
	rec := a.admin("POST", "/api/devices", map[string]string{"host": hostOf(bridge.srv)})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	d := decodeJSON[model.Device](t, rec)
	assert.Equal(t, "Bridge", d.Name)
	assert.Empty(t, a.reload(d).OTADeviceID)
}
