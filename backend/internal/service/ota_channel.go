package service

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
	"gorm.io/gorm"
)

// The confirmed channel and an explicit, one-shot request are independent
// of the settings version. A subsequent sync must never replay a selection.
type OTAChannel struct {
	Host     string `json:"host"`
	DeviceID string `json:"device_id"`
	Channel  string `json:"channel"`
	Pending  string `json:"pending"`
	State    string `json:"state"`
}

// Channel requests serialize with each other but never delay config sync.
var otaLocks sync.Map // frameSyncKey -> *sync.Mutex

func holdOTAChannel(db *gorm.DB, id uint) func() {
	lock, _ := otaLocks.LoadOrStore(frameSyncKey{db, id}, &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

var ErrFrameChanged = errors.New("frame changed, reopen device settings")

type OTARequest struct {
	Host     string `json:"host"`
	DeviceID string `json:"device_id"`
	Channel  string `json:"channel"`
	Cancel   bool   `json:"-"`
	Wake     bool   `json:"-"`
}

// An empty requested channel reads status. A wake only retries an existing
// request, reloaded under the same lock as interactive channel changes.
func FrameOTAChannel(db *gorm.DB, id uint, req OTARequest) (OTAChannel, error) {
	requested := req.Channel
	defer holdOTAChannel(db, id)()
	client, release, err := FrameClient(db, id)
	if err != nil {
		return OTAChannel{}, err
	}
	defer release()
	var d model.Device
	if err := db.First(&d, id).Error; err != nil {
		return OTAChannel{}, err
	}
	result := OTAChannel{Host: d.Host, DeviceID: d.OTADeviceID, Channel: d.OTAChannel, Pending: d.PendingOTAChannel, State: "offline"}
	if req.Host != d.Host || (requested != "" && (d.OTADeviceID == "" || d.OTADeviceID != req.DeviceID || !photoframe.ValidChannel(d.OTAChannel))) {
		return OTAChannel{}, ErrFrameChanged
	}
	if req.Wake && result.Pending == "" && result.DeviceID != "" && result.Channel != "" {
		return result, nil
	}
	if req.Cancel {
		if requested != result.Pending {
			return OTAChannel{}, ErrFrameChanged
		}
		result.Pending, result.State = "", "cancelled"
		return result, db.Model(&d).UpdateColumn("pending_ota_channel", "").Error
	}
	if d.Host == "" {
		return result, nil
	}
	if requested != "" {
		if !photoframe.ValidChannel(requested) {
			return OTAChannel{}, errors.New("invalid channel")
		}
		result.Pending = requested
		// Store first so a lost reply or restart cannot lose the selection.
		if err := db.Model(&d).UpdateColumn("pending_ota_channel", requested).Error; err != nil {
			return OTAChannel{}, err
		}
	}
	save := func() (OTAChannel, error) {
		return result, db.Model(&d).UpdateColumns(map[string]any{
			"ota_channel": result.Channel, "pending_ota_channel": result.Pending, "ota_device_id": result.DeviceID,
		}).Error
	}
	if d.AuthRequired {
		result.State = "auth"
		return result, nil
	}
	client.WithTimeout(3 * time.Second)
	status, err := client.FetchOTAStatus()
	switch {
	case frameStatus(err) == http.StatusNotFound || (err == nil && status.Channel == ""):
		result.State = "unsupported"
		result.Channel, result.Pending = "", ""
		return save()
	case err != nil:
		result.State = otaFailure(err)
		if !req.Wake && result.DeviceID != "" && result.Channel == "" && result.State == "offline" {
			result.State = "unverified"
		}
		return result, nil
	}
	if d.OTADeviceID != "" && status.DeviceID != d.OTADeviceID {
		// DHCP may have reassigned the address. Keep the original ID pinned,
		// even across restarts, and disable writes until that frame answers.
		result.Channel, result.Pending, result.State = "", "", "changed"
		return save()
	}
	result.Channel, result.DeviceID, result.State = status.Channel, status.DeviceID, "online"
	if result.Pending == result.Channel {
		result.Pending = ""
	}
	if result.Pending != "" && (requested != "" || req.Wake) {
		if _, err := save(); err != nil {
			return OTAChannel{}, err
		}
		if err := client.SetOTAChannel(result.Pending); err != nil {
			result.State = otaFailure(err)
			return result, nil
		}
		result.Channel, result.Pending = result.Pending, ""
	}
	return save()
}

func otaFailure(err error) string {
	switch {
	case IsFrameAuthError(err):
		return "auth"
	case frameStatus(err) == http.StatusConflict:
		return "busy"
	case frameStatus(err) != 0:
		return "error"
	default:
		return "offline"
	}
}
