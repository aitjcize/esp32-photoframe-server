package service

import (
	"bytes"
	"image"

	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
)

// immichSource is the registry plugin for Immich-hosted photos. One plugin
// serves every Immich connection: the device's albums may span several
// servers, and each picked image names the connection to download it from.
type immichSource struct {
	db    *gorm.DB
	conns *ConnectionManager
}

// NewImmichSource constructs the plugin.
func NewImmichSource(db *gorm.DB, conns *ConnectionManager) imagesource.Source {
	return &immichSource{db: db, conns: conns}
}

func (s *immichSource) Name() string { return model.SourceImmich }

func (s *immichSource) Fetch(req *imagesource.Request) (*imagesource.Response, error) {
	// Restrict to the device's bound connection and albums; neither bound →
	// the whole Immich pool.
	pick := func(q PickQuery) (model.Image, error) {
		return PickDBPhotoForDevice(s.db, model.SourceImmich, req.Device, q)
	}
	load := func(item model.Image) (image.Image, error) {
		svc, err := s.conns.ImmichForImage(item)
		if err != nil {
			return nil, err
		}
		if req.Preview {
			if img, err := svc.PreviewImage(item.ExternalID); err == nil {
				return img, nil
			}
		}
		data, err := svc.DownloadPhoto(item.ExternalID)
		if err != nil {
			return nil, err
		}
		img, _, err := imageops.Decode(bytes.NewReader(data))
		return img, err
	}
	return RunDBPhotoFlow(req, s.db, pick, load)
}
