// Package btwake wakes a frame using its external Newbit Bluetooth module.
package btwake

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	ModePulse = "pulse"
	ModeLink  = "link"

	adapter        = "org.bluez.Adapter1"
	device         = "org.bluez.Device1"
	service        = "org.bluez.GattService1"
	characteristic = "org.bluez.GattCharacteristic1"
	serviceUUID    = "0000f000-0000-1000-8000-00805f9b34fb"
	outputUUID     = "0000f001-0000-1000-8000-00805f9b34fb"
)

var (
	ErrUnavailable = errors.New("Bluetooth wake needs a Linux server with BlueZ")
	// These are ErrUnavailable too
	ErrNoBus      = unavailable("Bluetooth wake cannot reach the server's system D-Bus. Rebuild or update the Home Assistant app, or give the Docker container access to the bus")
	ErrOutOfReach = unavailable("the frame is out of range of Home Assistant's Bluetooth adapters and proxies")
	ErrNoAdapter  = unavailable("Bluetooth wake found no powered Bluetooth adapter on the server")
	ErrConnected  = errors.New("Bluetooth module is already connected, disconnect it before waking")
	ErrRelease    = errors.New("could not release the Bluetooth wake button, check the module")
	ErrBusy       = errors.New("Bluetooth wake is already in progress")
	ErrNotOnline  = errors.New("the wake signal was sent, but the frame did not come online, check that it is in WiFi range")
	address       = regexp.MustCompile(`^([0-9A-F]{2}:){5}[0-9A-F]{2}$`)
)

// unavailable is a reason for ErrUnavailable that the user can act on.
type unavailable string

func (e unavailable) Error() string        { return string(e) }
func (e unavailable) Is(target error) bool { return target == ErrUnavailable }

// AsleepError is a push given up because its frame sleeps and Err kept it
// from being woken.
type AsleepError struct{ Err error }

func (e *AsleepError) Error() string {
	return "the frame is asleep and could not be woken: " + Reason(e.Err)
}

func (e *AsleepError) Unwrap() error { return e.Err }

// noIntegrationError is a failure of the server's own adapter where Home
// Assistant might have reached the frame, but has no wake service.
type noIntegrationError struct{ error }

func (e *noIntegrationError) Unwrap() error { return e.error }

// Reason explains a failed wake to the user, without BlueZ's own wording.
func Reason(err error) string {
	var hint *noIntegrationError
	switch {
	case errors.As(err, &hint):
		return Reason(hint.error) + ". To use Home Assistant's Bluetooth proxies, install or update its ESP32 PhotoFrame integration and add a frame to it"
	case errors.Is(err, ErrBusy):
		return ErrBusy.Error()
	case errors.Is(err, ErrNotOnline):
		return ErrNotOnline.Error()
	case errors.Is(err, ErrConnected):
		return ErrConnected.Error()
	case errors.Is(err, ErrRelease):
		return ErrRelease.Error()
	case errors.Is(err, context.DeadlineExceeded):
		return "Bluetooth wake timed out, check the module and range"
	case errors.Is(err, ErrNoBus):
		return ErrNoBus.Error()
	case errors.Is(err, ErrOutOfReach):
		return ErrOutOfReach.Error()
	case errors.Is(err, ErrNoAdapter):
		return ErrNoAdapter.Error()
	case errors.Is(err, ErrUnavailable):
		return ErrUnavailable.Error()
	default:
		return "Bluetooth wake failed, check the module and its address"
	}
}

func ValidTarget(mac, mode string) bool {
	return (mode == ModePulse || mode == ModeLink) && address.MatchString(mac) && mac != "00:00:00:00:00:00" && mac != "FF:FF:FF:FF:FF:FF"
}

// Wake uses a private BlueZ session so discovery stops even if the caller goes away.
func Wake(ctx context.Context, mac, mode string) error {
	if runtime.GOOS != "linux" || !ValidTarget(mac, mode) {
		return ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	// Keep the connection alive for cleanup after caller cancellation.
	lifetime, closeBus := context.WithTimeout(context.Background(), 20*time.Second)
	defer closeBus()
	conn, err := connectBus(lifetime)
	if err != nil {
		return err
	}
	defer conn.Close()
	call := func(ctx context.Context, path dbus.ObjectPath, method string, args ...any) *dbus.Call {
		return conn.Object("org.bluez", path).CallWithContext(ctx, method, 0, args...)
	}
	return send(ctx, call, mac, mode)
}

func connectBus(ctx context.Context) (*dbus.Conn, error) {
	conn, err := dbus.ConnectSystemBus(dbus.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoBus, err)
	}
	return conn, nil
}

type bluez func(context.Context, dbus.ObjectPath, string, ...any) *dbus.Call
type objects = map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func (call bluez) objects(ctx context.Context) (objects, error) {
	var all objects
	err := call(ctx, "/", "org.freedesktop.DBus.ObjectManager.GetManagedObjects").Store(&all)
	return all, err
}

func (call bluez) cleanup(path dbus.ObjectPath, method string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return call(ctx, path, method).Err
}

func find(all objects, radio dbus.ObjectPath, mac string) dbus.ObjectPath {
	for path, ifaces := range all {
		props := ifaces[device]
		if props["Adapter"].Value() == radio && props["Address"].Value() == mac {
			return path
		}
	}
	return ""
}

func (call bluez) locate(ctx context.Context, mac string) (dbus.ObjectPath, bool, error) {
	all, err := call.objects(ctx)
	if err != nil {
		return "", false, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	var radios []dbus.ObjectPath
	for path, ifaces := range all {
		if ifaces[adapter]["Powered"].Value() == true {
			radios = append(radios, path)
		}
	}
	if len(radios) == 0 {
		return "", false, ErrNoAdapter
	}
	slices.Sort(radios)
	radio := radios[0]
	if path := find(all, radio, mac); path != "" {
		return path, all[path][device]["Connected"].Value() == true, nil
	}
	if err := call(ctx, radio, adapter+".StartDiscovery").Err; err != nil {
		return "", false, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer call.cleanup(radio, adapter+".StopDiscovery")
	for {
		all, err = call.objects(ctx)
		if err != nil {
			return "", false, err
		}
		if path := find(all, radio, mac); path != "" {
			return path, all[path][device]["Connected"].Value() == true, nil
		}
		select {
		case <-ctx.Done():
			return "", false, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func send(ctx context.Context, call bluez, mac, mode string) (err error) {
	if !ValidTarget(mac, mode) {
		return ErrUnavailable
	}
	path, connected, err := call.locate(ctx, mac)
	if err != nil {
		return err
	}
	// LINK only changes on a new connection. Never take over another client's connection.
	if connected && mode == ModeLink {
		return ErrConnected
	}
	if !connected {
		if err := ctx.Err(); err != nil {
			return err
		}
		err = call(ctx, path, device+".Connect").Err
		// Disconnect also cancels a Connect still pending when its caller timed out.
		if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			if mode == ModeLink {
				defer func() { err = call.releaseLink(path, err) }()
			} else {
				defer call.cleanup(path, device+".Disconnect")
			}
		}
		if err != nil {
			return err
		}
	}
	// The MBO6BA needs only a short connection. No GATT discovery or writes.
	if mode == ModeLink {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
			return nil
		}
	}
	for {
		all, err := call.objects(ctx)
		if err != nil {
			return err
		}
		if all[path][device]["Connected"].Value() != true {
			return errors.New("Bluetooth module disconnected")
		}
		if all[path][device]["ServicesResolved"].Value() == true {
			for attr, ifaces := range all {
				props := ifaces[characteristic]
				if props["UUID"].Value() != outputUUID {
					continue
				}
				parent, _ := props["Service"].Value().(dbus.ObjectPath)
				svc := all[parent][service]
				if svc["Device"].Value() != path || svc["UUID"].Value() != serviceUUID {
					continue
				}
				flags, _ := props["Flags"].Value().([]string)
				if slices.Contains(flags, "write") {
					return call.press(ctx, attr, "request")
				}
				if slices.Contains(flags, "write-without-response") {
					return call.press(ctx, attr, "command")
				}
			}
			return errors.New("no writable XY-MBO26A output")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (call bluez) releaseLink(path dbus.ObjectPath, wakeErr error) error {
	err := call.cleanup(path, device+".Disconnect")
	if err == nil {
		return wakeErr
	}
	// BlueZ reports NotConnected if the module dropped the link first.
	var reply dbus.Error
	if errors.As(err, &reply) && reply.Name == "org.bluez.Error.NotConnected" {
		if wakeErr != nil {
			return wakeErr
		}
		return errors.New("Bluetooth module disconnected")
	}
	return fmt.Errorf("%w: %w", ErrRelease, err)
}

func (call bluez) press(ctx context.Context, attr dbus.ObjectPath, mode string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	write := func(value byte) error {
		// A lost reply or canceled HTTP request must never skip the release.
		writeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		return call(writeCtx, attr, characteristic+".WriteValue", []byte{value}, map[string]dbus.Variant{"type": dbus.MakeVariant(mode)}).Err
	}
	err := write(1)
	if err == nil {
		time.Sleep(100 * time.Millisecond)
	}
	if release := write(0); release != nil {
		time.Sleep(100 * time.Millisecond)
		if retry := write(0); retry != nil {
			return fmt.Errorf("%w: %w", ErrRelease, retry)
		}
	}
	// Give an unacknowledged write time to leave before disconnecting.
	if mode == "command" {
		time.Sleep(100 * time.Millisecond)
	}
	return err
}
