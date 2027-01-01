package main

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/sqlite3"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/db"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
)

// released is the database of a server of that version.
func released(t *testing.T, version uint) (*gorm.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "photoframe.db")
	database, err := db.Init(path)
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	driver, err := sqlite3.WithInstance(sqlDB, &sqlite3.Config{})
	require.NoError(t, err)
	m, err := migrate.NewWithDatabaseInstance("file://db/migrations", "sqlite3", driver)
	require.NoError(t, err)
	require.NoError(t, m.Migrate(version))
	return database, path
}

// Frames with something on their photos go on with the next photo after the
// update from v2.2.0, for themselves and for a schedule.
func TestPhotosGoOnAfterTheUpdateToPages(t *testing.T) {
	database, path := released(t, 56)
	dir := t.TempDir()
	run := func(sql string, args ...any) {
		require.NoError(t, database.Exec(sql, args...).Error, sql)
	}
	for i := 1; i <= 4; i++ {
		file := filepath.Join(dir, fmt.Sprintf("%d.png", i))
		f, err := os.Create(file)
		require.NoError(t, err)
		require.NoError(t, png.Encode(f, image.NewGray(image.Rect(0, 0, 80, 48))))
		require.NoError(t, f.Close())
		run(`INSERT INTO images(id,source,file_path,orientation,photo_taken_at) VALUES(?,'gallery',?,'landscape',?)`,
			i, file, fmt.Sprintf("202%d-01-01 00:00:00", i))
		run(`INSERT INTO albums(id,source,external_id,name) VALUES(?,'gallery',?,?)`, 10-i, i, i)
		run(`INSERT INTO image_album_memberships(image_id,album_id) VALUES(?,?)`, i, 10-i)
	}
	run(`INSERT INTO devices(id,name,host,source,rotation_order,layout,show_date) VALUES(1,'A','a.local','gallery','oldest_first','photo_overlay',1)`)
	run(`INSERT INTO device_album_mappings(device_id,album_id) VALUES(1,9),(1,8),(1,7),(1,6)`)
	run(`INSERT INTO device_schedule_bindings(device_id,schedule_id,source,rotation_order) VALUES(1,'aaaaaaaa','gallery','newest_first')`)
	run(`INSERT INTO device_round_images(device_id,schedule_id,image_id,served_at) VALUES
		(1,'',1,'2026-12-01 08:00:00'),(1,'',2,'2026-12-02 08:00:00'),(1,'aaaaaaaa',4,'2026-12-03 08:00:00')`)

	require.NoError(t, migrateDatabase(database, path))

	sources := imagesource.NewRegistry()
	sources.Register(service.NewGallerySource(database, dir))
	painter := widget.NewPainter()
	defer painter.Close()
	pages := service.NewPagePainter(painter, weather.NewClient(), nil, nil)
	pages.UsePhotos(database, sources)
	next := func(schedule string) (id uint) {
		var d model.Device
		require.NoError(t, database.First(&d, 1).Error)
		service.ApplyScheduleBinding(database, &d, schedule)
		require.Equal(t, model.SourcePage, d.Source)
		page, err := service.PageToShow(database, &d)
		require.NoError(t, err)
		painted, err := pages.PaintPage(context.Background(), page, d, service.PagePicture{Width: 80, Height: 48})
		require.NoError(t, err)
		painted.Record()
		require.NoError(t, database.Model(&model.DeviceHistory{}).Order("id DESC").Limit(1).Pluck("image_id", &id).Error)
		return id
	}
	assert.Equal(t, uint(3), next(""))
	assert.Equal(t, uint(3), next("aaaaaaaa"))
	assert.Equal(t, uint(4), next(""))

	// Only once: a frame that starts over stays there
	run(`DELETE FROM device_round_images WHERE schedule_id LIKE 'page-%'`)
	require.NoError(t, migrateDatabase(database, path))
	assert.Equal(t, uint(1), next(""))
}
