package db

import (
	"testing"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// 000055 gives each frame the addresses it was shown so far: those bound to
// it and those bound to none, whatever its source is at the moment.
func TestImageURLsMigration(t *testing.T) {
	gdb, m := migratedTo(t, 54)
	exec := func(q string, args ...any) {
		t.Helper()
		if err := gdb.Exec(q, args...).Error; err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec("INSERT INTO devices(id, name, host, source) VALUES (1, 'kitchen', '10.0.0.1', 'url_proxy')")
	exec("INSERT INTO devices(id, name, host, source) VALUES (2, 'study', '10.0.0.2', 'gallery')")
	exec("INSERT INTO devices(id, name, host, source) VALUES (3, 'hall', '10.0.0.3', 'url_proxy')")
	exec("INSERT INTO device_schedule_bindings(device_id, schedule_id, source) VALUES (2, '0a1b2c3d', 'url_proxy')")
	for id, url := range map[int]string{
		1: "http://all/a.jpg",
		2: "http://cam/k.jpg?user=me&pass=\"x\"", // kitchen
		3: "http://cam/both.jpg",                 // kitchen, study
		4: " http://all/a.jpg ",                  // added twice
		5: "",
	} {
		exec("INSERT INTO url_sources(id, url) VALUES (?, ?)", id, url)
	}
	for _, b := range [][2]int{{1, 2}, {1, 3}, {2, 3}} {
		exec("INSERT INTO device_url_mappings(device_id, url_source_id) VALUES (?, ?)", b[0], b[1])
	}

	if err := m.Migrate(55); err != nil {
		t.Fatalf("migrate to 55: %v", err)
	}
	for id, want := range map[uint][]string{
		1: {"http://all/a.jpg", "http://cam/k.jpg?user=me&pass=\"x\"", "http://cam/both.jpg"},
		2: {"http://all/a.jpg", "http://cam/both.jpg"},
		3: {"http://all/a.jpg"},
	} {
		var d model.Device
		if err := gdb.First(&d, id).Error; err != nil {
			t.Fatal(err)
		}
		if len(d.ImageURLs) != len(want) {
			t.Fatalf("%s: %q, want %q", d.Name, d.ImageURLs, want)
		}
		for i := range want {
			if d.ImageURLs[i] != want[i] {
				t.Errorf("%s: %q, want %q", d.Name, d.ImageURLs, want)
			}
		}
	}
	// A schedule on them goes on with the frame's
	var b model.DeviceScheduleBinding
	if err := gdb.First(&b).Error; err != nil || b.Source != "url_proxy" || len(b.ImageURLs) != 0 {
		t.Errorf("binding: %+v, %v", b, err)
	}

	if err := m.Migrate(54); err != nil {
		t.Fatalf("migrate down to 54: %v", err)
	}
	var kept int
	if err := gdb.Raw("SELECT COUNT(*) FROM device_url_mappings").Scan(&kept).Error; err != nil || kept != 3 {
		t.Errorf("down: the old bindings must be there: %d, %v", kept, err)
	}
}

func TestImageURLsMigrationWithoutAddresses(t *testing.T) {
	gdb, m := migratedTo(t, 54)
	if err := gdb.Exec("INSERT INTO devices(id, name, host) VALUES (1, 'kitchen', '10.0.0.1')").Error; err != nil {
		t.Fatal(err)
	}
	if err := m.Migrate(55); err != nil {
		t.Fatalf("migrate to 55: %v", err)
	}
	var raw string
	if err := gdb.Raw("SELECT image_urls FROM devices").Scan(&raw).Error; err != nil || raw != "[]" {
		t.Errorf("image_urls: %q, %v", raw, err)
	}
}
