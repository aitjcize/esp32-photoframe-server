package db

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

// Pages of one frame become pages for all, which frames have as their source.
func TestSharedPagesMigrationBackAndForth(t *testing.T) {
	db, m := migratedTo(t, 57)
	for _, sql := range []string{
		`INSERT INTO connections(id,source,name) VALUES(5,'immich','Home'),(6,'immich','Work')`,
		`INSERT INTO albums(id,source,external_id,name,connection_id) VALUES(1,'immich','a','Trips',5),(2,'immich','b','Other',6)`,
		// 1 with everything on, 2 with a date on a schedule only, 3 with nothing,
		// 4 without a source
		`INSERT INTO devices(id,name,host,source,image_connection_id,rotation_order,layout,show_date,show_photo_date,show_weather,show_calendar,
			weather_lat,weather_lon,calendar_id,max_calendar_events,date_format) VALUES
			(1,'A','a.local','immich',5,'oldest_first','side_panel',1,1,1,1,25.5,121.5,'primary',3,'2006-01-02'),
			(2,'B','b.local','',NULL,'random','photo_overlay',1,0,1,0,0,0,'',0,''),
			(3,'C','c.local','gallery',NULL,'random','photo_info',0,0,0,0,1,1,'x',0,''),
			(4,'D','d.local','',NULL,'random','photo_overlay',1,0,0,0,0,0,'',0,'')`,
		`UPDATE devices SET ai_provider = 'openai', ai_prompt = 'a cat', image_urls = '["http://x/y.jpg"]' WHERE id = 2`,
		`INSERT INTO device_album_mappings(device_id,album_id) VALUES(1,1),(1,2)`,
		`INSERT INTO device_schedule_bindings(device_id,schedule_id,source,page_id) VALUES
			(2,'aaaaaaaa','ai_generation',0),(2,'bbbbbbbb','url_proxy',NULL),(2,'cccccccc','',2),(3,'dddddddd','fractal',NULL)`,
		`INSERT INTO frame_pages(id,device_id,name,layout,items) VALUES(1,1,'Day','dashboard','[]')`,
	} {
		require.NoError(t, db.Exec(sql).Error, sql)
	}
	read := func(sql string) string {
		var rows []string
		require.NoError(t, db.Raw(sql).Scan(&rows).Error)
		return strings.Join(rows, " ")
	}
	const devices = `SELECT name || '=' || source || ':' || ifnull(page_id,'-') || ':' || ifnull(image_connection_id,'-') || ':' ||
		show_date || show_photo_date || show_weather || show_calendar FROM devices ORDER BY id`
	const bindings = `SELECT schedule_id || '=' || source || ':' || ifnull(page_id,'-') FROM device_schedule_bindings ORDER BY schedule_id`
	setup := func(device int, schedule string) string {
		return read(fmt.Sprintf(`SELECT spots FROM page_setups WHERE device_id = %d AND schedule_id = '%s'`, device, schedule))
	}
	require.NoError(t, m.Migrate(58))
	assert.Equal(t, "Full photo Photo with info panel", read(`SELECT name FROM pages ORDER BY id`))
	assert.Equal(t, "A=page:2:-:0000 B=:-:-:0000 C=gallery:-:-:0000 D=:-:-:1000", read(devices))
	assert.Equal(t, "aaaaaaaa=page:1 bbbbbbbb=page:1 dddddddd=fractal:-", read(bindings))
	assert.JSONEq(t, `{
		"photo": {"settings": {"photos": {"source": "immich", "connection_id": 5, "album_ids": [1], "rotation_order": "oldest_first",
			"ai_provider": "", "ai_model": "", "ai_prompt": "", "image_urls": []}}},
		"date": {"settings": {"format": "2006-01-02"}},
		"photo-date": {"settings": {"format": "2006-01-02"}},
		"weather": {"settings": {"place": {"lat": 25.5, "lon": 121.5}}},
		"calendar": {"settings": {"calendar": {"id": "primary", "connection_id": null}, "max": 3}}}`, setup(1, ""))
	assert.JSONEq(t, `{
		"photo": {"settings": {"photos": {"source": "ai_generation", "connection_id": null, "album_ids": [], "rotation_order": "random",
			"ai_provider": "openai", "ai_model": "", "ai_prompt": "a cat", "image_urls": []}}},
		"date": {"settings": {"format": ""}},
		"photo-date": {"widget": "none"}, "weather": {"widget": "none"}, "calendar": {"widget": "none"}}`, setup(2, "aaaaaaaa"))
	assert.Contains(t, setup(2, "bbbbbbbb"), `"image_urls":["http://x/y.jpg"]`)

	// An older server has them as they were
	require.NoError(t, m.Migrate(57))
	assert.Equal(t, "A=immich:-:5:1111 B=:-:-:1000 C=gallery:-:-:0000 D=:-:-:1000", read(devices))
	assert.Equal(t, "aaaaaaaa=ai_generation:- bbbbbbbb=url_proxy:- dddddddd=fractal:-", read(bindings))
	require.NoError(t, m.Migrate(58))
	assert.Equal(t, "A=page:2:-:0000 B=:-:-:0000 C=gallery:-:-:0000 D=:-:-:1000", read(devices))
	assert.False(t, db.Migrator().HasTable("frame_pages"))

	// As frames set up since: a setup has only what differs from the page, and
	// may have another widget somewhere
	for _, sql := range []string{
		`UPDATE pages SET items = replace(items, '"widget":"core/date","settings":{}', '"widget":"core/date","settings":{"format":"2006"}')`,
		`UPDATE page_setups SET page_id = 2, spots = '{"photo":{"settings":{"photos":{"source":"immich","connection_id":6,"album_ids":[2],"rotation_order":"newest_first"}}},
			"photo-date":{"widget":"core/ha-value","settings":{"entity":"x"}},"weather":{"settings":{"place":{"lat":7,"lon":8}}}}' WHERE device_id = 1`,
		`UPDATE devices SET source = 'page', page_id = 1 WHERE id = 4`,
		`INSERT INTO page_setups(device_id,page_id,spots) VALUES(4,1,
			'{"photo":{"settings":{"photos":{"source":"ai_generation","ai_provider":"google","ai_prompt":"a fox"}}},"weather":{"widget":"none"},"calendar":{"widget":"none"}}')`,
	} {
		require.NoError(t, db.Exec(sql).Error, sql)
	}
	require.NoError(t, m.Migrate(57))
	assert.Equal(t, "A=immich:-:6:1011 B=:-:-:1000 C=gallery:-:-:0000 D=ai_generation:-:-:1100", read(devices))
	assert.Equal(t, "side_panel/2006/7.0/8.0/newest_first photo_overlay/2006/0.0/0.0/random",
		read(`SELECT layout || '/' || date_format || '/' || weather_lat || '/' || weather_lon || '/' || rotation_order FROM devices WHERE id IN (1, 4) ORDER BY id`))
	assert.Equal(t, "1:1 1:2", read(`SELECT device_id || ':' || album_id FROM device_album_mappings ORDER BY album_id`))
	assert.Equal(t, "google a fox", read(`SELECT ai_provider || ' ' || ai_prompt FROM devices WHERE id = 4`))
	require.NoError(t, m.Migrate(58))
	// With the frame or the page goes what was on it
	require.NoError(t, db.Exec(`DELETE FROM devices WHERE id = 1`).Error)
	require.NoError(t, db.Exec(`DELETE FROM pages WHERE id = 1`).Error)
	assert.Equal(t, "0", read(`SELECT count(*) FROM page_setups`))
}

// Two photos go together where they did: around the photo of a page, and on
// schedules without a choice of their own.
func TestCollageMovesToThePhotos(t *testing.T) {
	db, m := migratedTo(t, 59)
	for _, sql := range []string{
		`INSERT INTO pages(id,name,layout,items) VALUES(3,'Cards','dashboard','[{"id":"a","zone":"cards","widget":"core/photo"}]')`,
		`INSERT INTO devices(id,name,host,source,page_id,enable_collage) VALUES(1,'A','a.local','page',1,1),(2,'B','b.local','page',1,0)`,
		`INSERT INTO device_schedule_bindings(device_id,schedule_id,source) VALUES(1,'aaaaaaaa','gallery')`,
		`INSERT INTO page_setups(device_id,schedule_id,page_id,spots) VALUES
			(1,'',1,'{"photo":{"settings":{"photos":{"source":"gallery"}}},"date":{"widget":"none"}}'),
			(1,'',2,'{"date":{"widget":"none"}}'),
			(1,'',3,'{"a":{"settings":{"photos":{"source":"gallery"}}}}'),
			(2,'',1,'{"photo":{"settings":{"photos":{"source":"gallery"}}}}')`,
	} {
		require.NoError(t, db.Exec(sql).Error, sql)
	}
	setup := func(device, page int) (spots string) {
		require.NoError(t, db.Raw(`SELECT spots FROM page_setups WHERE device_id = ? AND page_id = ?`, device, page).Scan(&spots).Error)
		return spots
	}
	require.NoError(t, m.Migrate(60))
	assert.JSONEq(t, `{"photo":{"settings":{"photos":{"source":"gallery","collage":true}}},"date":{"widget":"none"}}`, setup(1, 1))
	assert.JSONEq(t, `{"date":{"widget":"none"}}`, setup(1, 2))
	assert.JSONEq(t, `{"a":{"settings":{"photos":{"source":"gallery"}}}}`, setup(1, 3))
	assert.JSONEq(t, `{"photo":{"settings":{"photos":{"source":"gallery"}}}}`, setup(2, 1))
	var own int
	require.NoError(t, db.Raw(`SELECT count(*) FROM device_schedule_bindings WHERE collage IS NULL`).Scan(&own).Error)
	assert.Equal(t, 1, own)
	require.NoError(t, m.Migrate(59))
	assert.False(t, db.Migrator().HasColumn("device_schedule_bindings", "collage"))
}

// An older server can't show pages of HTML; all else stays.
func TestPagesOfHTMLGoWithTheirLayout(t *testing.T) {
	db, m := migratedTo(t, 59)
	for _, sql := range []string{
		`INSERT INTO pages(id,name,layout,items,html) VALUES(8,'Mine','html','[]','<p></p>')`,
		`INSERT INTO devices(id,name,host,source,page_id) VALUES(1,'A','a.local','page',8),(2,'B','b.local','page',1)`,
		`INSERT INTO device_schedule_bindings(device_id,schedule_id,source,page_id) VALUES(2,'aaaaaaaa','page',8)`,
		`INSERT INTO page_setups(device_id,schedule_id,page_id,spots) VALUES(1,'',8,'{}'),(2,'',1,'{}'),(2,'aaaaaaaa',8,'{}')`,
	} {
		require.NoError(t, db.Exec(sql).Error, sql)
	}
	require.NoError(t, m.Migrate(58))
	read := func(sql string) (out string) {
		require.NoError(t, db.Raw(sql).Scan(&out).Error)
		return out
	}
	assert.Equal(t, "1,2", read(`SELECT group_concat(id) FROM pages`))
	assert.Equal(t, "A:0,B:1", read(`SELECT group_concat(name || ':' || ifnull(page_id, 0)) FROM devices`))
	assert.Equal(t, "0", read(`SELECT ifnull(page_id, 0) FROM device_schedule_bindings`))
	assert.Equal(t, "2:1", read(`SELECT group_concat(device_id || ':' || page_id) FROM page_setups`))
	require.NoError(t, m.Migrate(59))
	assert.Equal(t, "", read(`SELECT html FROM pages WHERE id = 1`))
}

// Going back takes the keys with a scope along: an older server would let them
// do what a frame's can.
func TestKeysHaveAScope(t *testing.T) {
	db, m := migratedTo(t, 60)
	require.NoError(t, db.Exec(`INSERT INTO api_keys(id,user_id,name) VALUES(1,1,'Kitchen')`).Error)
	require.NoError(t, m.Migrate(61))
	require.NoError(t, db.Exec(`INSERT INTO api_keys(id,user_id,name,scope) VALUES(2,1,'Agent','pages')`).Error)
	names := func(where string) (names []string) {
		require.NoError(t, db.Raw(`SELECT name FROM api_keys WHERE `+where).Scan(&names).Error)
		return names
	}
	assert.Equal(t, []string{"Kitchen"}, names("scope = ''"))
	require.NoError(t, m.Migrate(60))
	assert.Equal(t, []string{"Kitchen"}, names("1"))
}

// The pages that come with the server are known from the owner's own, and one
// more is there. All stay on the way back, and aren't added twice.
func TestBuiltInPages(t *testing.T) {
	db, m := migratedTo(t, 61)
	require.NoError(t, db.Exec(`INSERT INTO pages(id,name,layout) VALUES(7,'Mine','dashboard')`).Error)
	names := func(where string) (names []string) {
		require.NoError(t, db.Raw(`SELECT name FROM pages WHERE `+where+` ORDER BY id`).Scan(&names).Error)
		return names
	}
	builtIn := []string{"Full photo", "Photo with info panel", "Day at a glance"}
	require.NoError(t, m.Migrate(62))
	assert.Equal(t, builtIn, names("built_in"))
	assert.Equal(t, []string{"Mine"}, names("NOT built_in"))
	require.NoError(t, m.Migrate(61))
	assert.Len(t, names("1"), 4)
	require.NoError(t, m.Migrate(62))
	assert.Equal(t, builtIn, names("built_in"))
	assert.Len(t, names("1"), 4)
}

// Those pages can be deleted again, and stay so. One changed already keeps its
// colors.
func TestPagesCanGo(t *testing.T) {
	db, m := migratedTo(t, 62)
	page := func() (items string) {
		require.NoError(t, db.Raw(`SELECT json(items) FROM pages WHERE name = 'Day at a glance'`).Scan(&items).Error)
		return items
	}
	before := page()
	require.NoError(t, m.Migrate(63))
	assert.Contains(t, page(), `"color":"#cce4fb","accent_color":"blue"`)
	require.NoError(t, m.Migrate(62))
	assert.Equal(t, before, page())

	require.NoError(t, db.Exec(`UPDATE pages SET items = replace(items, '#accbff', 'yellow') WHERE id > 2`).Error)
	require.NoError(t, db.Exec(`DELETE FROM pages WHERE id = 1`).Error)
	mine := page()
	require.NoError(t, m.Migrate(63))
	assert.Equal(t, mine, page())
	var names []string
	require.NoError(t, db.Raw(`SELECT name FROM pages ORDER BY position, id`).Scan(&names).Error)
	assert.Equal(t, []string{"Day at a glance", "Photo with info panel"}, names)
}

// The given page over a photo shows three events, one that was changed stays.
func TestFullPhotoShowsThreeEvents(t *testing.T) {
	db, m := migratedTo(t, 63)
	page := func() (items string) {
		require.NoError(t, db.Raw(`SELECT json(items) FROM pages WHERE name = 'Full photo'`).Scan(&items).Error)
		return items
	}
	before := page()
	require.NoError(t, m.Migrate(64))
	assert.Equal(t, strings.Replace(before, `"core/calendar","settings":{}`, `"core/calendar","settings":{"max":3}`, 1), page())
	assert.NotEqual(t, before, page())
	require.NoError(t, m.Migrate(63))
	assert.Equal(t, before, page())

	require.NoError(t, db.Exec(`UPDATE pages SET items = json_set(items, '$[3].settings.max', 7) WHERE name = 'Full photo'`).Error)
	mine := page()
	require.NoError(t, m.Migrate(64))
	assert.Equal(t, mine, page())
	require.NoError(t, m.Migrate(63))
	assert.Equal(t, mine, page())
}

// The given page over a photo is named like the one with a panel. Others keep
// their names.
func TestInfoOverlayIsNamedLikeThePanel(t *testing.T) {
	db, m := migratedTo(t, 65)
	require.NoError(t, db.Exec(`INSERT INTO pages(id,name,layout) VALUES(7,'Mine','photo_overlay'),(8,'Full photo','dashboard')`).Error)
	names := func() (names []string) {
		require.NoError(t, db.Raw(`SELECT name FROM pages WHERE layout <> 'side_panel' ORDER BY id`).Scan(&names).Error)
		return names
	}
	before := names()
	assert.Contains(t, before, "Full photo")
	require.NoError(t, m.Migrate(66))
	assert.Equal(t, append([]string{"Photo with info overlay"}, before[1:]...), names())
	require.NoError(t, m.Migrate(65))
	assert.Equal(t, before, names())
}

// Day at a glance leaves more room for its photo, unless it was changed.
func TestDayAtAGlanceIsShort(t *testing.T) {
	db, m := migratedTo(t, 64)
	page := func() (items string) {
		require.NoError(t, db.Raw(`SELECT json(items) FROM pages WHERE name = 'Day at a glance'`).Scan(&items).Error)
		return items
	}
	before := page()
	require.NoError(t, m.Migrate(65))
	after := page()
	assert.Equal(t, 4, strings.Count(after, `"size":"short"`))
	assert.Contains(t, after, `"settings":{"max":3}`)
	require.NoError(t, m.Migrate(64))
	assert.Equal(t, before, page())

	// As somebody made it short before
	require.NoError(t, db.Exec(`UPDATE pages SET items = ? WHERE name = 'Day at a glance'`, strings.Replace(after, `{"max":3}`, `{}`, 1)).Error)
	require.NoError(t, m.Migrate(65))
	assert.Equal(t, after, page())
	require.NoError(t, m.Migrate(64))

	require.NoError(t, db.Exec(`UPDATE pages SET items = replace(items, '#dbefda', 'yellow') WHERE name = 'Day at a glance'`).Error)
	mine := page()
	require.NoError(t, m.Migrate(65))
	assert.Equal(t, mine, page())
}
