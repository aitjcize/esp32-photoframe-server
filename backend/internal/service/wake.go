package service

import (
	"encoding/json"
	"strings"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/btwake"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
)

// StripWakeConfig keeps how a frame's Bluetooth module is wired, which is set
// on the frame itself, out of the stored config and its edits.
func StripWakeConfig(raw string) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &fields) != nil {
		return raw
	}
	count := len(fields)
	for key := range fields {
		if IsWakeWiring(key) {
			delete(fields, key)
		}
	}
	if len(fields) == count {
		return raw
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return raw
	}
	return string(data)
}

// UpdateWakeTarget sets the device's wake target from the frame's system
// info, and reports whether it changed. Without an answer (nil) it stays.
func UpdateWakeTarget(d *model.Device, sysInfo *photoframe.SystemInfo) bool {
	if sysInfo == nil {
		return false
	}
	mac, mode := reportedWakeTarget(sysInfo.BTWake, d.BTWakeMAC)
	if !btwake.ValidTarget(mac, mode) {
		mac, mode = "", ""
	}
	if mac == d.BTWakeMAC && mode == d.BTWakeMode {
		return false
	}
	d.BTWakeMAC, d.BTWakeMode, d.BTWakeReady = mac, mode, mac != ""
	return true
}

// reportedWakeTarget reads system-info's bt_wake object; what isn't one means
// the frame can't be woken. btwake.ValidTarget checks what this returns.
func reportedWakeTarget(raw json.RawMessage, storedMAC string) (mac, mode string) {
	var wake *struct {
		Mode json.RawMessage `json:"mode"`
		MAC  *string         `json:"mac"`
	}
	if json.Unmarshal(raw, &wake) != nil || wake == nil {
		return "", ""
	}
	mode = btwake.ModePulse
	if wake.Mode != nil {
		mode = ""
		_ = json.Unmarshal(wake.Mode, &mode)
	}
	if wake.MAC == nil {
		return storedMAC, mode // the frame couldn't read it this boot
	}
	return strings.ToUpper(*wake.MAC), mode // "" if the owner entered none
}

// WakeEnabledKey switches Bluetooth wake: the one wake setting a server may
// change.
const WakeEnabledKey = "bt_wake_enabled"

func IsWakeWiring(key string) bool {
	return key != WakeEnabledKey && strings.HasPrefix(strings.ToLower(key), "bt_wake_")
}
