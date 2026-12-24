package btwake

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/require"
)

const (
	radio  dbus.ObjectPath = "/org/bluez/hci0"
	target dbus.ObjectPath = radio + "/dev_AA_BB_CC_DD_EE_FF"
	parent dbus.ObjectPath = target + "/service1"
	output dbus.ObjectPath = parent + "/char1"
	mac                    = "AA:BB:CC:DD:EE:FF"
)

func TestDiscoveryAndPulse(t *testing.T) {
	v := dbus.MakeVariant
	all := objects{radio: {adapter: {"Powered": v(true)}}}
	var methods []string
	var writes []byte
	var pressed time.Time
	calls := func(ctx context.Context, path dbus.ObjectPath, method string, args ...any) *dbus.Call {
		require.NoError(t, ctx.Err())
		if method == "org.freedesktop.DBus.ObjectManager.GetManagedObjects" {
			return &dbus.Call{Body: []any{all}}
		}
		methods = append(methods, method)
		switch method {
		case adapter + ".StartDiscovery":
			require.Equal(t, radio, path)
			all[target] = map[string]map[string]dbus.Variant{device: {"Address": v(mac), "Adapter": v(radio), "Connected": v(false)}}
		case device + ".Connect":
			require.Equal(t, target, path)
			all[target][device]["Connected"] = v(true)
			all[target][device]["ServicesResolved"] = v(true)
			all[parent] = map[string]map[string]dbus.Variant{service: {"Device": v(target), "UUID": v(serviceUUID)}}
			all[output] = map[string]map[string]dbus.Variant{characteristic: {"UUID": v(outputUUID), "Service": v(parent), "Flags": v([]string{"write-without-response", "write"})}}
		case characteristic + ".WriteValue":
			require.Equal(t, output, path)
			require.Equal(t, map[string]dbus.Variant{"type": v("request")}, args[1])
			writes = append(writes, args[0].([]byte)...)
			if pressed.IsZero() {
				pressed = time.Now()
			} else {
				require.GreaterOrEqual(t, time.Since(pressed), 100*time.Millisecond)
			}
		}
		return &dbus.Call{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, send(ctx, calls, mac, ModePulse))
	require.Equal(t, []byte{1, 0}, writes)
	require.Equal(t, []string{adapter + ".StartDiscovery", adapter + ".StopDiscovery", device + ".Connect", characteristic + ".WriteValue", characteristic + ".WriteValue", device + ".Disconnect"}, methods)
}

func TestReleaseAfterCancellationOrLostReply(t *testing.T) {
	for _, failRelease := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		var writes []byte
		lost := errors.New("lost reply")
		call := bluez(func(writeCtx context.Context, path dbus.ObjectPath, method string, args ...any) *dbus.Call {
			require.NoError(t, writeCtx.Err())
			_, bounded := writeCtx.Deadline()
			require.True(t, bounded)
			require.Equal(t, "command", args[1].(map[string]dbus.Variant)["type"].Value())
			writes = append(writes, args[0].([]byte)...)
			cancel()
			if failRelease || len(writes) < 3 {
				return &dbus.Call{Err: lost}
			}
			return &dbus.Call{}
		})
		err := call.press(ctx, output, "command")
		if failRelease {
			require.ErrorIs(t, err, ErrRelease)
		} else {
			require.ErrorIs(t, err, lost)
		}
		require.ErrorIs(t, call.press(ctx, output, "command"), context.Canceled)
		require.Equal(t, []byte{1, 0, 0}, writes)
		cancel()
	}
}

func TestNoWritesToAnotherDeviceOrCharacteristic(t *testing.T) {
	v := dbus.MakeVariant
	all := objects{
		radio:                       {adapter: {"Powered": v(true)}},
		target:                      {device: {"Address": v(mac), "Adapter": v(radio), "Connected": v(true), "ServicesResolved": v(true)}},
		parent:                      {service: {"Device": v(target), "UUID": v("other")}},
		output:                      {characteristic: {"UUID": v(outputUUID), "Service": v(parent), "Flags": v([]string{"write"})}},
		target + "0/service1/char1": {characteristic: {"UUID": v(outputUUID), "Flags": v([]string{"write"})}},
	}
	call := func(ctx context.Context, path dbus.ObjectPath, method string, args ...any) *dbus.Call {
		require.Equal(t, "org.freedesktop.DBus.ObjectManager.GetManagedObjects", method)
		return &dbus.Call{Body: []any{all}}
	}
	require.ErrorContains(t, send(t.Context(), call, mac, ModePulse), "no writable")
	all[parent][service]["Device"] = v(target + "0")
	all[parent][service]["UUID"] = v(serviceUUID)
	require.ErrorContains(t, send(t.Context(), call, mac, ModePulse), "no writable")
}

func TestUnavailableSaysWhatIsMissing(t *testing.T) {
	// Like a container without the host's bus
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", "unix:path="+t.TempDir()+"/missing")
	_, noBus := connectBus(t.Context())

	managed := func(call *dbus.Call) bluez {
		return func(context.Context, dbus.ObjectPath, string, ...any) *dbus.Call { return call }
	}
	off := objects{radio: {adapter: {"Powered": dbus.MakeVariant(false)}}}
	for name, tc := range map[string]struct{ err, reason error }{
		"no bus":      {noBus, ErrNoBus},
		"no adapter":  {send(t.Context(), managed(&dbus.Call{Body: []any{objects{}}}), mac, ModeLink), ErrNoAdapter},
		"adapter off": {send(t.Context(), managed(&dbus.Call{Body: []any{off}}), mac, ModeLink), ErrNoAdapter},
		"no BlueZ":    {send(t.Context(), managed(&dbus.Call{Err: errors.New("no such name")}), mac, ModeLink), ErrUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, tc.err, ErrUnavailable)
			require.Equal(t, tc.reason.Error(), Reason(tc.err))
		})
	}
}

func TestScanTimeoutReleasesDiscovery(t *testing.T) {
	all := objects{radio: {adapter: {"Powered": dbus.MakeVariant(true)}}}
	var stopped bool
	call := func(ctx context.Context, path dbus.ObjectPath, method string, args ...any) *dbus.Call {
		if method == adapter+".StopDiscovery" {
			stopped = true
			require.NoError(t, ctx.Err())
		}
		return &dbus.Call{Body: []any{all}}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	require.ErrorIs(t, send(ctx, call, mac, ModePulse), context.DeadlineExceeded)
	require.True(t, stopped)
}

func TestLinkOnlyUsesItsOwnShortConnection(t *testing.T) {
	for _, scenario := range []string{"success", "slow status", "busy", "cancel before connect", "rejected", "unknown", "cancel", "deadline", "lost", "disconnect failure"} {
		t.Run(scenario, func(t *testing.T) {
			v := dbus.MakeVariant
			all := objects{
				radio:  {adapter: {"Powered": v(true)}},
				target: {device: {"Address": v(mac), "Adapter": v(radio), "Connected": v(scenario == "busy"), "ServicesResolved": v(false)}},
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			var calls []string
			var start time.Time
			failure := errors.New("bluez busy")
			call := func(ctx context.Context, path dbus.ObjectPath, method string, args ...any) *dbus.Call {
				require.NoError(t, ctx.Err())
				if method == "org.freedesktop.DBus.ObjectManager.GetManagedObjects" {
					if scenario == "slow status" && !start.IsZero() {
						<-ctx.Done()
						return &dbus.Call{Err: ctx.Err()}
					}
					if scenario == "cancel before connect" {
						cancel()
					}
					return &dbus.Call{Body: []any{all}}
				}
				require.Equal(t, target, path)
				calls = append(calls, method)
				switch method {
				case device + ".Connect":
					start = time.Now()
					switch scenario {
					case "rejected":
						return &dbus.Call{Err: failure}
					case "cancel":
						cancel()
					case "deadline":
						return &dbus.Call{Err: context.DeadlineExceeded}
					}
					all[target][device]["Connected"] = v(scenario != "lost")
				case device + ".Disconnect":
					_, bounded := ctx.Deadline()
					require.True(t, bounded)
					if scenario == "lost" || scenario == "cancel" {
						return &dbus.Call{Err: dbus.Error{Name: "org.bluez.Error.NotConnected"}}
					}
					if scenario == "disconnect failure" {
						return &dbus.Call{Err: failure}
					}
					if scenario == "success" {
						require.GreaterOrEqual(t, time.Since(start), 200*time.Millisecond)
					}
				default:
					t.Fatalf("unexpected call %s", method)
				}
				return &dbus.Call{}
			}
			if scenario == "unknown" {
				require.ErrorIs(t, send(ctx, call, mac, "future"), ErrUnavailable)
				require.Empty(t, calls)
				return
			}
			err := send(ctx, call, mac, ModeLink)
			switch scenario {
			case "cancel before connect":
				require.ErrorIs(t, err, context.Canceled)
				require.Empty(t, calls)
				return
			case "busy":
				require.ErrorIs(t, err, ErrConnected)
				require.Empty(t, calls)
				return
			case "rejected":
				require.ErrorIs(t, err, failure)
				require.Equal(t, []string{device + ".Connect"}, calls)
				return
			case "cancel":
				require.ErrorIs(t, err, context.Canceled)
			case "deadline":
				require.ErrorIs(t, err, context.DeadlineExceeded)
			case "lost":
				require.ErrorContains(t, err, "disconnected")
			case "disconnect failure":
				require.ErrorIs(t, err, ErrRelease)
			default:
				require.NoError(t, err)
			}
			require.Equal(t, []string{device + ".Connect", device + ".Disconnect"}, calls)
		})
	}
}
