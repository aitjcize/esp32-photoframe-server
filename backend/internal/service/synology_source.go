package service

import (
	"bytes"
	"image"
	"strconv"

	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
)

// synologyPhotosSource is the registry plugin for Synology-hosted photos. One
// plugin serves every Synology connection; each picked image names the
// connection to download it from.
type synologyPhotosSource struct {
	db    *gorm.DB
	conns *ConnectionManager
}

// NewSynologyPhotosSource constructs the plugin.
func NewSynologyPhotosSource(db *gorm.DB, conns *ConnectionManager) imagesource.Source {
	return &synologyPhotosSource{db: db, conns: conns}
}

func (s *synologyPhotosSource) Name() string { return model.SourceSynologyPhotos }

func (s *synologyPhotosSource) Fetch(req *imagesource.Request) (*imagesource.Response, error) {
	// Restrict to the device's bound connection and albums; neither bound →
	// the whole Synology pool.
	pick := func(orientation string, exclude []uint) (model.Image, error) {
		return PickRandomDBPhotoForDevice(s.db, model.SourceSynologyPhotos, req.Device, orientation, exclude)
	}
	load := func(item model.Image) (image.Image, error) {
		svc, err := s.conns.SynologyForImage(item)
		if err != nil {
			return nil, err
		}
		// The synology photo id lives in ExternalID. DownloadPhoto re-looks the
		// row up by id to resolve the cache key + album, so pass it from there.
		id, err := strconv.Atoi(item.ExternalID)
		if err != nil {
			return nil, err
		}
		data, err := svc.DownloadPhoto(id)
		if err != nil {
			return nil, err
		}
		img, _, err := imageops.Decode(bytes.NewReader(data))
		return img, err
	}
	return RunDBPhotoFlow(req, s.db, pick, load)
}
