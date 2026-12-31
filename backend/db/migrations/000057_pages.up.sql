-- What a frame can show besides its photo with its own date, weather and
-- events: a layout with widgets. items is a JSON list of {zone, widget, size,
-- settings}.
CREATE TABLE frame_pages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    layout TEXT NOT NULL,
    items TEXT NOT NULL DEFAULT '[]',
    created_at DATETIME,
    updated_at DATETIME
);
CREATE INDEX idx_frame_pages_device ON frame_pages(device_id);
-- NULL is the standard page, made from the frame's settings
ALTER TABLE devices ADD COLUMN page_id INTEGER;
-- NULL is the frame's page, 0 the standard one
ALTER TABLE device_schedule_bindings ADD COLUMN page_id INTEGER;
