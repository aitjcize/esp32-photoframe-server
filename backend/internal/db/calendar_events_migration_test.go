package db

import (
	"testing"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// 000048 adds the per-frame calendar event count; existing frames get 0
// (automatic), and the down migration drops it again.
func TestMaxCalendarEventsMigration(t *testing.T) {
	gdb, m := migratedTo(t, 47)
	if err := gdb.Exec("INSERT INTO devices (name, host) VALUES ('Hall', 'hall.local')").Error; err != nil {
		t.Fatalf("seed device: %v", err)
	}
	if err := m.Migrate(48); err != nil {
		t.Fatalf("migrate to 48: %v", err)
	}
	var d model.Device
	if err := gdb.First(&d).Error; err != nil {
		t.Fatalf("load device: %v", err)
	}
	if d.MaxCalendarEvents != 0 {
		t.Fatalf("existing frame got %d events, want 0 (automatic)", d.MaxCalendarEvents)
	}
	if err := gdb.Model(&d).Update("max_calendar_events", 7).Error; err != nil {
		t.Fatalf("set count: %v", err)
	}
	if err := m.Migrate(47); err != nil {
		t.Fatalf("migrate down to 47: %v", err)
	}
	if gdb.Migrator().HasColumn("devices", "max_calendar_events") {
		t.Fatal("max_calendar_events should be gone after the down migration")
	}
}
