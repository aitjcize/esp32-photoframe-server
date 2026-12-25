package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/btwake"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/telegram"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
)

const (
	wakeMAC   = "AA:BB:CC:DD:EE:FF"
	awakeInfo = `{"version":"2.20.0","bt_wake":{"mode":"pulse","mac":"` + wakeMAC + `"}}`
)

// sleeper serves a frame's handler only while it is awake, at one address.
type sleeper struct {
	t       *testing.T
	handler http.Handler
	host    string
	mu      sync.Mutex
	l       net.Listener
}

func newSleeper(t *testing.T, handler http.Handler) *sleeper {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	s := &sleeper{t: t, handler: handler, host: l.Addr().String()}
	l.Close()
	t.Cleanup(s.sleep)
	return s
}

func (s *sleeper) boot() {
	l, err := net.Listen("tcp", s.host)
	if !assert.NoError(s.t, err) {
		return
	}
	s.mu.Lock()
	s.l = l
	s.mu.Unlock()
	go http.Serve(l, s.handler)
}

func (s *sleeper) sleep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.l != nil {
		s.l.Close()
	}
}

func testWaker(send func(context.Context, string, string) error) *FrameWaker {
	w := NewFrameWaker(send)
	w.ProbeLimit, w.OnlineLimit, w.RadioLimit = 50*time.Millisecond, 5*time.Second, 5*time.Second
	return w
}

func wakeable(id uint, host string) *model.Device {
	return &model.Device{ID: id, Name: "F", Host: host, Width: 64, Height: 40, BTWakeMAC: wakeMAC, BTWakeMode: btwake.ModePulse}
}

func wakingPushService(t *testing.T, w *FrameWaker) (*DeviceService, *gorm.DB) {
	db := setupGoogleDB(t)
	require.NoError(t, db.AutoMigrate(&model.Setting{}))
	return NewDeviceService(DeviceServiceDeps{DB: db, Processor: NewProcessorService(), Weather: weather.NewClient(), Waker: w}), db
}

func TestPushWakesASleepingFrame(t *testing.T) {
	requireCLI(t)
	frame := newPushFrame(t, awakeInfo)
	s := newSleeper(t, frame.srv.Config.Handler)
	var signals atomic.Int32
	svc, db := wakingPushService(t, testWaker(func(_ context.Context, mac, mode string) error {
		assert.Equal(t, wakeMAC, mac)
		assert.Equal(t, btwake.ModePulse, mode)
		signals.Add(1)
		time.AfterFunc(200*time.Millisecond, s.boot)
		return nil
	}))
	d := wakeable(0, s.host)
	require.NoError(t, db.Create(d).Error)

	require.NoError(t, svc.PushToDevice(context.Background(), d.ID, writePNG(t, 64, 40), PhotoTaken{}))
	require.Len(t, frame.pushed(), 1)
	assert.False(t, strings.HasPrefix(string(frame.pushed()[0]), "\x89PNG"), "asked for its format once awake")
	require.NoError(t, svc.PushToDevice(context.Background(), d.ID, writePNG(t, 64, 40), PhotoTaken{}))
	assert.EqualValues(t, 1, signals.Load(), "an awake frame is not signalled")
}

func TestPushWakesAFrameThatFellAsleepDuringTheRender(t *testing.T) {
	requireCLI(t)
	frame := newPushFrame(t, awakeInfo)
	var s *sleeper
	s = newSleeper(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/system-info" {
			s.sleep()
		}
		frame.srv.Config.Handler.ServeHTTP(w, r)
	}))
	s.boot()
	var signals atomic.Int32
	svc, db := wakingPushService(t, testWaker(func(context.Context, string, string) error {
		signals.Add(1)
		s.boot()
		return nil
	}))
	d := wakeable(0, s.host)
	require.NoError(t, db.Create(d).Error)
	require.NoError(t, svc.PushToDevice(context.Background(), d.ID, writePNG(t, 64, 40), PhotoTaken{}))
	assert.Len(t, frame.pushed(), 1)
	assert.EqualValues(t, 1, signals.Load())
}

func TestPushWithoutBluetoothWakeIsAsBefore(t *testing.T) {
	requireCLI(t)
	svc, db := wakingPushService(t, testWaker(func(context.Context, string, string) error {
		t.Error("signalled a frame without Bluetooth wake")
		return nil
	}))
	d := model.Device{Name: "F", Host: "127.0.0.1:1", Width: 64, Height: 40}
	require.NoError(t, db.Create(&d).Error)
	assert.ErrorContains(t, svc.PushToDevice(context.Background(), d.ID, writePNG(t, 64, 40), PhotoTaken{}), "not reachable")
}

func TestFailedWakeSaysWhy(t *testing.T) {
	for name, tc := range map[string]struct{ send, want error }{
		"no Bluetooth":       {btwake.ErrUnavailable, btwake.ErrUnavailable},
		"out of range":       {context.DeadlineExceeded, context.DeadlineExceeded},
		"never comes online": {nil, btwake.ErrNotOnline},
	} {
		t.Run(name, func(t *testing.T) {
			w := testWaker(func(context.Context, string, string) error { return tc.send })
			w.OnlineLimit = 100 * time.Millisecond
			svc, db := wakingPushService(t, w)
			d := wakeable(0, "127.0.0.1:1")
			require.NoError(t, db.Create(d).Error)
			start := time.Now()
			err := svc.PushToDevice(context.Background(), d.ID, writePNG(t, 4, 4), PhotoTaken{})
			require.ErrorIs(t, err, tc.want)
			var asleep *btwake.AsleepError
			require.ErrorAs(t, err, &asleep)
			assert.Contains(t, asleep.Error(), btwake.Reason(tc.want))
			assert.Less(t, time.Since(start), 5*time.Second)
		})
	}
}

func TestSimultaneousPushesShareOneWake(t *testing.T) {
	s := newSleeper(t, http.NotFoundHandler())
	var signals atomic.Int32
	w := testWaker(func(context.Context, string, string) error {
		signals.Add(1)
		time.AfterFunc(200*time.Millisecond, s.boot)
		return nil
	})
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assert.NoError(t, w.EnsureAwake(context.Background(), wakeable(1, s.host)))
		}()
	}
	wg.Wait()
	assert.EqualValues(t, 1, signals.Load())

	// Nor does each try again when it fails
	signals.Store(0)
	w.Send = func(context.Context, string, string) error {
		signals.Add(1)
		time.Sleep(200 * time.Millisecond)
		return btwake.ErrUnavailable
	}
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assert.ErrorIs(t, w.EnsureAwake(context.Background(), wakeable(2, "127.0.0.1:1")), btwake.ErrUnavailable)
		}()
	}
	wg.Wait()
	assert.EqualValues(t, 1, signals.Load())
}

// On the Bloomin8 Gen 2 the signal is the power button's.
func TestABootingFrameIsNotSignalledAgain(t *testing.T) {
	s := newSleeper(t, http.NotFoundHandler())
	var signals atomic.Int32
	w := testWaker(func(context.Context, string, string) error {
		signals.Add(1)
		return nil
	})
	d := wakeable(1, s.host)
	require.NoError(t, w.Signal(context.Background(), *d))
	time.AfterFunc(300*time.Millisecond, s.boot)
	require.NoError(t, w.EnsureAwake(context.Background(), d))
	assert.EqualValues(t, 1, signals.Load(), "the Wake button's signal is waited for")

	// Even one still being sent when the push starts
	signals.Store(0)
	s2 := newSleeper(t, http.NotFoundHandler())
	d2 := wakeable(2, s2.host)
	sending := make(chan struct{})
	w.Send = func(context.Context, string, string) error {
		if signals.Add(1) == 1 {
			close(sending)
			time.Sleep(300 * time.Millisecond)
			time.AfterFunc(200*time.Millisecond, s2.boot)
		}
		return nil
	}
	go w.Signal(context.Background(), *d2)
	<-sending
	require.NoError(t, w.EnsureAwake(context.Background(), d2))
	assert.EqualValues(t, 1, signals.Load())
}

func TestWakesTakeTurnsOnTheRadio(t *testing.T) {
	var on, signals atomic.Int32
	w := testWaker(func(context.Context, string, string) error {
		assert.EqualValues(t, 1, on.Add(1), "one signal at a time")
		time.Sleep(50 * time.Millisecond)
		on.Add(-1)
		signals.Add(1)
		return btwake.ErrUnavailable
	})
	var wg sync.WaitGroup
	for id := range uint(3) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assert.ErrorIs(t, w.EnsureAwake(context.Background(), wakeable(id+1, "127.0.0.1:1")), btwake.ErrUnavailable)
		}()
	}
	wg.Wait()
	assert.EqualValues(t, 3, signals.Load())

	w.radio <- struct{}{}
	w.RadioLimit = 50 * time.Millisecond
	assert.ErrorIs(t, w.EnsureAwake(context.Background(), wakeable(1, "127.0.0.1:1")), btwake.ErrBusy, "no waiting forever")
	assert.ErrorIs(t, w.Signal(context.Background(), *wakeable(1, "")), btwake.ErrBusy)
}

// Such as by a schedule or its button. The signal might switch it off.
func TestAFrameThatWokeWhileTheRadioWasBusyIsNotSignalled(t *testing.T) {
	s := newSleeper(t, http.NotFoundHandler())
	w := testWaker(func(context.Context, string, string) error {
		t.Error("signalled an awake frame")
		return nil
	})
	w.radio <- struct{}{}
	done := make(chan error, 1)
	go func() { done <- w.EnsureAwake(context.Background(), wakeable(1, s.host)) }()
	time.Sleep(5 * w.ProbeLimit)
	s.boot()
	<-w.radio
	require.NoError(t, <-done)
	require.Empty(t, w.radio, "the radio is free again")
}

func TestGivingUpOnAWakeLeavesItToTheOthers(t *testing.T) {
	s := newSleeper(t, http.NotFoundHandler())
	sending, release := make(chan struct{}), make(chan struct{})
	var signals atomic.Int32
	w := testWaker(func(ctx context.Context, _, _ string) error {
		signals.Add(1)
		close(sending)
		<-release
		s.boot()
		return ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { first <- w.EnsureAwake(ctx, wakeable(1, s.host)) }()
	<-sending
	go func() { second <- w.EnsureAwake(context.Background(), wakeable(1, s.host)) }()
	cancel()
	select {
	case err := <-first:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(3 * time.Second):
		t.Error("still waiting for the wake")
	}
	close(release)
	require.NoError(t, <-second)
	require.ErrorIs(t, w.EnsureAwake(ctx, wakeable(2, "127.0.0.1:1")), context.Canceled)
	assert.EqualValues(t, 1, signals.Load(), "nothing is started for a cancelled push")
}

func TestPushRefreshesTheWakeTarget(t *testing.T) {
	const supported = `{"bt_wake":{"mode":"pulse","mac":"` + wakeMAC + `"}}`
	for name, tc := range map[string]struct{ sysInfo, stored, want string }{
		"learned":        {supported, "", wakeMAC},
		"changed":        {supported, "11:22:33:44:55:66", wakeMAC},
		"turned off":     {`{}`, wakeMAC, ""},
		"not JSON":       {`<html>`, wakeMAC, wakeMAC},
		"no wake at all": {`{}`, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			var requests []string
			f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.URL.Path)
				fmt.Fprint(w, tc.sysInfo)
			}))
			defer f.Close()
			svc, db := wakingPushService(t, nil)
			d := wakeable(0, strings.TrimPrefix(f.URL, "http://"))
			if d.BTWakeMAC = tc.stored; tc.stored == "" {
				d.BTWakeMode = ""
			}
			require.NoError(t, db.Create(d).Error)
			// The picture is missing: only what the push learned first matters
			require.ErrorContains(t, svc.PushToDevice(context.Background(), d.ID, "/nonexistent.png", PhotoTaken{}), "failed to open image")
			var got model.Device
			require.NoError(t, db.First(&got, d.ID).Error)
			assert.Equal(t, tc.want, got.BTWakeMAC)
			assert.Equal(t, tc.want != "", got.BTWakeReady)
			assert.Equal(t, []string{"/api/system-info"}, requests, "no request of its own")
		})
	}

	t.Run("not onto another host", func(t *testing.T) {
		_, db := wakingPushService(t, nil)
		d := wakeable(0, "new.local")
		d.BTWakeMAC, d.BTWakeMode = "", ""
		require.NoError(t, db.Create(d).Error)
		require.NoError(t, StoreWakeTarget(db, wakeable(d.ID, "old.local")))
		require.NoError(t, db.First(d, d.ID).Error)
		assert.Empty(t, d.BTWakeMAC)
	})
}

// A photo sent to the Telegram bot, all the way to a frame that slept.
func TestTelegramPhotoWakesTheFrame(t *testing.T) {
	requireCLI(t)
	for name, sendErr := range map[string]error{"woken": nil, "no Bluetooth": btwake.ErrUnavailable} {
		t.Run(name, func(t *testing.T) {
			var asked atomic.Bool
			summary := make(chan string, 1)
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/file/") {
					w.Write(testJPEG(t, 64, 40))
					return
				}
				switch path.Base(r.URL.Path) {
				case "getMe":
					fmt.Fprint(w, `{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"Frame"}}`)
				case "getUpdates":
					if asked.Swap(true) {
						time.Sleep(20 * time.Millisecond)
						fmt.Fprint(w, `{"ok":true,"result":[]}`)
						return
					}
					fmt.Fprint(w, `{"ok":true,"result":[{"update_id":1,"message":{"message_id":5,"chat":{"id":111},"photo":[{"file_id":"f1","width":64,"height":40}]}}]}`)
				case "getFile":
					fmt.Fprint(w, `{"ok":true,"result":{"file_id":"f1","file_path":"p.jpg"}}`)
				default:
					var body struct{ Text string }
					_ = json.NewDecoder(r.Body).Decode(&body)
					if path.Base(r.URL.Path) == "editMessageText" {
						// Once the bot has its answer: stopping it cancels its requests
						defer time.AfterFunc(200*time.Millisecond, func() { summary <- body.Text })
					}
					fmt.Fprint(w, `{"ok":true,"result":{"message_id":10,"chat":{"id":111}}}`)
				}
			}))
			defer api.Close()
			fakeHosts(t, map[string]*httptest.Server{"api.telegram.org": api})

			frame := newPushFrame(t, awakeInfo)
			s := newSleeper(t, frame.srv.Config.Handler)
			devices, db := wakingPushService(t, testWaker(func(context.Context, string, string) error {
				if sendErr == nil {
					s.boot()
				}
				return sendErr
			}))
			d := wakeable(0, s.host)
			require.NoError(t, db.Create(d).Error)
			settings := NewSettingsService(db)
			for k, v := range map[string]string{telegram.AllowedChatsKey: "111", "telegram_push_enabled": "true",
				"telegram_target_device_id": fmt.Sprint(d.ID)} {
				require.NoError(t, settings.Set(k, v))
			}
			bot := NewTelegramService(db, t.TempDir(), settings, devices)
			bot.Restart("token")
			defer bot.Restart("")

			select {
			case text := <-summary:
				if sendErr == nil {
					assert.Contains(t, text, "✅ F")
					assert.Len(t, frame.pushed(), 1)
				} else {
					assert.Contains(t, text, "❌ F (the frame is asleep and could not be woken: "+btwake.ErrUnavailable.Error())
				}
			case <-time.After(20 * time.Second):
				t.Fatal("no answer from the bot")
			}
		})
	}
}

func TestReasonHidesInternalErrors(t *testing.T) {
	assert.NotContains(t, (&btwake.AsleepError{Err: errors.New("org.bluez.Error.Failed")}).Error(), "bluez")
}
