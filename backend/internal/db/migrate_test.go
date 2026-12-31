package db

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// backendDir is the directory the server runs from; Migrate reads
// db/migrations relative to it.
func backendDir(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Join(filepath.Dir(thisFile), "..", "..")
}

func TestMigrateAppliesChainThenIsIdempotent(t *testing.T) {
	t.Chdir(backendDir(t))
	dbPath := filepath.Join(t.TempDir(), "photoframe.db")
	gdb, err := Init(dbPath)
	require.NoError(t, err)

	require.NoError(t, Migrate(gdb, dbPath))
	for _, table := range []string{"settings", "images", "devices", "albums", "connections", "image_album_memberships", "device_album_mappings"} {
		assert.True(t, gdb.Migrator().HasTable(table), "table %s", table)
	}
	var version int
	require.NoError(t, gdb.Raw("SELECT version FROM schema_migrations").Scan(&version).Error)
	entries, err := os.ReadDir(filepath.Join(backendDir(t), "db", "migrations"))
	require.NoError(t, err)
	assert.Equal(t, len(entries)/2, version, "every up migration ran")

	// A second boot finds nothing to do and still succeeds.
	require.NoError(t, Migrate(gdb, dbPath))
}

func TestWakeMigrationPreservesChannelAndPendingSelection(t *testing.T) {
	db, m := migratedTo(t, 52)
	require.NoError(t, db.Exec(`INSERT INTO devices(name,host,ota_channel,pending_ota_channel,ota_device_id)
	 VALUES('Frame','frame.local','stable','dev','frame-id')`).Error)
	require.NoError(t, m.Migrate(53))
	var n int
	require.NoError(t, db.Raw(`SELECT count(*) FROM devices WHERE ota_channel='stable' AND pending_ota_channel='dev'
	AND ota_device_id='frame-id' AND bt_wake_mac='' AND bt_wake_mode=''`).Scan(&n).Error)
	require.Equal(t, 1, n)
	require.NoError(t, m.Migrate(52))
	require.False(t, db.Migrator().HasColumn("devices", "bt_wake_mode"))
	require.False(t, db.Migrator().HasColumn("devices", "bt_wake_mac"))
	require.True(t, db.Migrator().HasColumn("devices", "ota_channel"))
}

func TestMigrateFailsWithoutMigrationsDir(t *testing.T) {
	t.Chdir(t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "photoframe.db")
	gdb, err := Init(dbPath)
	require.NoError(t, err)
	assert.Error(t, Migrate(gdb, dbPath))
}

func TestInitEnablesForeignKeysAndSingleConnection(t *testing.T) {
	gdb, err := Init(filepath.Join(t.TempDir(), "x.db"))
	require.NoError(t, err)
	var fk int
	require.NoError(t, gdb.Raw("PRAGMA foreign_keys").Scan(&fk).Error)
	assert.Equal(t, 1, fk)
	var mode string
	require.NoError(t, gdb.Raw("PRAGMA journal_mode").Scan(&mode).Error)
	assert.Equal(t, "wal", mode)
	sqlDB, err := gdb.DB()
	require.NoError(t, err)
	assert.Equal(t, 1, sqlDB.Stats().MaxOpenConnections)
}

func TestInitFailsForUnwritablePath(t *testing.T) {
	gdb, err := Init(filepath.Join(t.TempDir(), "missing-dir", "x.db"))
	if err == nil {
		// The sqlite driver opens lazily; the first statement surfaces it.
		err = gdb.Exec("SELECT 1").Error
	}
	assert.Error(t, err)
}

// Going back keeps what the older server knows: its bindings, not those that
// only have a page.
func TestPagesMigrationBackAndForth(t *testing.T) {
	db, m := migratedTo(t, 56)
	require.NoError(t, db.Exec(`INSERT INTO devices(id,name,host) VALUES(1,'Frame','frame.local')`).Error)
	require.NoError(t, db.Exec(`INSERT INTO device_schedule_bindings(device_id,schedule_id,source) VALUES(1,'0a1b2c3d','fractal')`).Error)
	require.NoError(t, m.Migrate(57))
	require.NoError(t, db.Exec(`INSERT INTO frame_pages(device_id,name,layout) VALUES(1,'Day','dashboard')`).Error)
	require.NoError(t, db.Exec(`INSERT INTO device_schedule_bindings(device_id,schedule_id,source,page_id) VALUES(1,'11111111','',1)`).Error)
	var unset int
	require.NoError(t, db.Raw(`SELECT count(*) FROM devices WHERE page_id IS NULL`).Scan(&unset).Error)
	assert.Equal(t, 1, unset, "frames show what they did")
	require.NoError(t, m.Migrate(56))
	var left []string
	require.NoError(t, db.Raw(`SELECT schedule_id FROM device_schedule_bindings`).Scan(&left).Error)
	assert.Equal(t, []string{"0a1b2c3d"}, left)
	require.False(t, db.Migrator().HasTable("frame_pages"))

	require.NoError(t, m.Migrate(57))
	require.NoError(t, db.Exec(`INSERT INTO frame_pages(device_id,name,layout) VALUES(1,'Day','dashboard')`).Error)
	require.NoError(t, db.Exec(`DELETE FROM devices WHERE id = 1`).Error)
	var pages int
	require.NoError(t, db.Raw(`SELECT count(*) FROM frame_pages`).Scan(&pages).Error)
	assert.Zero(t, pages, "removed with their frame")
}
