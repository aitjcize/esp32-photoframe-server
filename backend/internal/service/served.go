package service

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// historyKept is how many served photos a frame's history keeps.
const historyKept = 50

// RecordServed adds the photos just served to a frame's history and its
// round (that of the bound schedule scheduleID, "" for the frame's own), which
// also keeps where date order continues per source. Insert and prune share one
// transaction so the SQLite write lock is taken once. The prune finds the served_at of the 51st-newest row
// and range-deletes anything older; both halves hit the
// idx_device_histories_device_served composite index, so it stays O(log n).
func RecordServed(db *gorm.DB, deviceID uint, scheduleID string, imageIDs []uint) error {
	return RecordServedWithCursor(db, deviceID, scheduleID, imageIDs, 0)
}

// RecordServedWithCursor is RecordServed with cursor, when not 0, the photo
// of imageIDs that date order continues after: the newest in the round.
func RecordServedWithCursor(db *gorm.DB, deviceID uint, scheduleID string, imageIDs []uint, cursor uint) error {
	// UTC, so the text order holds across a DST change
	now := time.Now().UTC()
	rows := make([]model.DeviceHistory, 0, len(imageIDs))
	round := make([]model.DeviceRoundImage, 0, len(imageIDs))
	for i, id := range imageIDs {
		if id == 0 {
			continue
		}
		// A collage's photos in the order they were picked
		at := now.Add(time.Duration(i) * time.Microsecond)
		rows = append(rows, model.DeviceHistory{DeviceID: deviceID, ImageID: id, ServedAt: at})
		roundAt := at
		if id == cursor {
			roundAt = now.Add(time.Duration(len(imageIDs)) * time.Microsecond)
		}
		round = append(round, model.DeviceRoundImage{DeviceID: deviceID, ScheduleID: scheduleID, ImageID: id, ServedAt: roundAt})
	}
	if len(rows) == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&rows).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "device_id"}, {Name: "schedule_id"}, {Name: "image_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"served_at"}),
		}).Create(&round).Error; err != nil {
			return err
		}
		var cutoffs []time.Time
		if err := tx.Model(&model.DeviceHistory{}).
			Where("device_id = ?", deviceID).
			Order("served_at desc").
			Offset(historyKept).
			Limit(1).
			Pluck("served_at", &cutoffs).Error; err != nil || len(cutoffs) == 0 {
			return nil
		}
		return tx.Where("device_id = ? AND served_at < ?", deviceID, cutoffs[0]).
			Delete(&model.DeviceHistory{}).Error
	})
}

// lastPhotos is the photo each frame was served last, of those not deleted.
func lastPhotos(db *gorm.DB) (map[uint]uint, error) {
	var served []model.DeviceHistory
	if err := db.Where("image_id IN (?)", db.Model(&model.Image{}).Select("id")).
		Order("served_at").Find(&served).Error; err != nil {
		return nil, err
	}
	last := make(map[uint]uint)
	for _, s := range served {
		last[s.DeviceID] = s.ImageID
	}
	return last, nil
}
