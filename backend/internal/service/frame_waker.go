package service

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/btwake"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
	"gorm.io/gorm"
)

// FrameWaker wakes sleeping frames over the server's Bluetooth adapter. One
// is shared by everything that pushes to frames and by the Wake button. A
// nil one wakes nothing. The fields are set before use.
type FrameWaker struct {
	// Send signals a wake target, normally btwake.Wake.
	Send func(ctx context.Context, mac, mode string) error
	// ProbeLimit is how long a frame may take to answer before it counts as
	// asleep, OnlineLimit how long a signalled one has to boot and join WiFi,
	// and RadioLimit how long to wait for another frame's wake to finish.
	ProbeLimit, OnlineLimit, RadioLimit time.Duration

	radio     chan struct{} // held while signalling: one wake at a time
	mu        sync.Mutex
	flights   map[uint]*wakeFlight
	signalled map[uint]time.Time // frames that may still be booting
}

// wakeFlight is one EnsureAwake under way, shared by the pushes to its frame.
type wakeFlight struct {
	done chan struct{}
	err  error
}

func NewFrameWaker(send func(ctx context.Context, mac, mode string) error) *FrameWaker {
	return &FrameWaker{
		Send:       send,
		ProbeLimit: 5 * time.Second,
		// As in the app: a cold boot, WiFi and a DHCP lease
		OnlineLimit: 45 * time.Second,
		RadioLimit:  30 * time.Second,
		radio:       make(chan struct{}, 1),
		flights:     map[uint]*wakeFlight{},
		signalled:   map[uint]time.Time{},
	}
}

// EnsureAwake returns once the frame answers, waking it first if it sleeps.
// It does nothing for a frame without Bluetooth wake. The error, if any, is
// a *btwake.AsleepError, or ctx's own once that is done. Pushes to one frame
// at the same time share a wake, which goes on when one of them gives up.
// Call it without holding any of the frame's locks: it can take a minute.
func (w *FrameWaker) EnsureAwake(ctx context.Context, device *model.Device) error {
	if w == nil || device.Host == "" || !btwake.ValidTarget(device.BTWakeMAC, device.BTWakeMode) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	d := *device
	w.mu.Lock()
	f := w.flights[d.ID]
	if f == nil {
		f = &wakeFlight{done: make(chan struct{})}
		w.flights[d.ID] = f
		go func() {
			f.err = w.wake(d)
			w.mu.Lock()
			delete(w.flights, d.ID)
			w.mu.Unlock()
			close(f.done)
		}()
	}
	w.mu.Unlock()
	select {
	case <-f.done:
	case <-ctx.Done():
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return f.err
}

func (w *FrameWaker) wake(d model.Device) error {
	if w.online(d, w.ProbeLimit) {
		return nil
	}
	for {
		waited := false
		select {
		case w.radio <- struct{}{}:
		default:
			waited = true
			select {
			case w.radio <- struct{}{}:
			case <-time.After(w.RadioLimit):
				return &btwake.AsleepError{Err: btwake.ErrBusy}
			}
		}
		// A frame still booting must not get a second signal: on some boards
		// the same press may switch a running frame off
		w.mu.Lock()
		booting := w.OnlineLimit - time.Since(w.signalled[d.ID])
		w.mu.Unlock()
		if booting <= 0 {
			// Nor must one that woke by itself during the wait get one
			if waited && w.online(d, w.ProbeLimit) {
				<-w.radio
				return nil
			}
			break
		}
		<-w.radio
		if w.online(d, booting) {
			return nil
		}
	}
	err := w.signal(context.Background(), d)
	<-w.radio
	if err != nil {
		log.Printf("Bluetooth wake for device %d: %v", d.ID, err)
		return &btwake.AsleepError{Err: err}
	}
	if !w.online(d, w.OnlineLimit) {
		log.Printf("Device %d did not come online within %s of its Bluetooth wake", d.ID, w.OnlineLimit)
		return &btwake.AsleepError{Err: btwake.ErrNotOnline}
	}
	return nil
}

// Signal sends the wake signal without checking on the frame, for the Wake
// button. It refuses with btwake.ErrBusy rather than wait for another wake.
func (w *FrameWaker) Signal(ctx context.Context, d model.Device) error {
	if w == nil {
		return btwake.ErrUnavailable
	}
	w.mu.Lock()
	_, pushing := w.flights[d.ID]
	w.mu.Unlock()
	if pushing {
		return btwake.ErrBusy
	}
	select {
	case w.radio <- struct{}{}:
	default:
		return btwake.ErrBusy
	}
	defer func() { <-w.radio }()
	return w.signal(ctx, d)
}

// signal needs the radio held.
func (w *FrameWaker) signal(ctx context.Context, d model.Device) error {
	if err := w.Send(ctx, d.BTWakeMAC, d.BTWakeMode); err != nil {
		return err
	}
	w.mu.Lock()
	w.signalled[d.ID] = time.Now()
	w.mu.Unlock()
	return nil
}

// online asks until the frame answers, for at most limit.
func (w *FrameWaker) online(d model.Device, limit time.Duration) bool {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	for {
		if photoframe.Reachable(ctx, d.Host) == nil {
			w.mu.Lock()
			delete(w.signalled, d.ID)
			w.mu.Unlock()
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(min(time.Second, limit/5)):
		}
	}
}

// StoreWakeTarget saves the device's wake target, unless its host was changed.
func StoreWakeTarget(db *gorm.DB, d *model.Device) error {
	return db.Model(&model.Device{}).Where("id = ? AND host = ?", d.ID, d.Host).
		Updates(map[string]any{"bt_wake_mac": d.BTWakeMAC, "bt_wake_mode": d.BTWakeMode}).Error
}
