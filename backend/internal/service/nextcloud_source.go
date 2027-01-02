package service

import (
	"bytes"
	"image"

	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
)

// nextcloudSource is the registry plugin for photos synced from Nextcloud
// Memories. One plugin serves every Nextcloud connection; each picked image
// names the connection to download it from.
type nextcloudSource struct {
	db    *gorm.DB
	conns *ConnectionManager
}

// NewNextcloudSource constructs the plugin.
func NewNextcloudSource(db *gorm.DB, conns *ConnectionManager) imagesource.Source {
	return &nextcloudSource{db: db, conns: conns}
}

func (s *nextcloudSource) Name() string { return model.SourceNextcloudMemories }

func (s *nextcloudSource) Fetch(req *imagesource.Request) (*imagesource.Response, error) {
	pick := func(q PickQuery) (model.Image, error) {
		dev := req.Device
		if dev != nil && dev.ImageConnectionID != nil {
			return PickDBPhotoForDevice(s.db, model.SourceNextcloudMemories, dev, q)
		}
		// From any connection: only signed-in ones, whose photos can be downloaded.
		var albumIDs []uint
		order := model.RotationRandom
		if dev != nil {
			albumIDs = SelectedAlbumIDs(s.db, dev, model.SourceNextcloudMemories, nil)
			order = dev.RotationOrder
		}
		pool := s.db.Where("images.connection_id IN ?", signedInNextcloud(s.db))
		return pickDBPhoto(pool, model.SourceNextcloudMemories, albumIDs, order, q)
	}
	load := func(item model.Image) (image.Image, error) {
		svc, err := s.conns.NextcloudForImage(item)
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

// signedInNextcloud lists the Nextcloud connections that have credentials.
func signedInNextcloud(db *gorm.DB) []uint {
	var rows []model.Connection
	db.Where("source = ?", model.SourceNextcloudMemories).Find(&rows)
	ids := []uint{}
	for _, c := range rows {
		if cfg := c.NextcloudConfig(); cfg.Username != "" && cfg.AppPassword != "" {
			ids = append(ids, c.ID)
		}
	}
	return ids
}
