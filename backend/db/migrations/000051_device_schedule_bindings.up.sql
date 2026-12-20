-- A schedule of the frame (its rotate_schedules id) that draws from its own
-- photo source instead of the frame's.
CREATE TABLE IF NOT EXISTS device_schedule_bindings (
    device_id INTEGER NOT NULL,
    schedule_id TEXT NOT NULL,
    source TEXT NOT NULL,
    image_connection_id INTEGER REFERENCES connections(id) ON DELETE SET NULL,
    rotation_order TEXT NOT NULL DEFAULT 'random',
    -- The schedule's URL when it was bound: the binding goes with it
    url TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (device_id, schedule_id),
    FOREIGN KEY (device_id) REFERENCES devices(id) ON DELETE CASCADE
);

-- A bound schedule's album selections, kept per source like the frame's own.
CREATE TABLE IF NOT EXISTS device_schedule_album_mappings (
    device_id INTEGER NOT NULL,
    schedule_id TEXT NOT NULL,
    album_id INTEGER NOT NULL,
    PRIMARY KEY (device_id, schedule_id, album_id),
    FOREIGN KEY (device_id, schedule_id)
        REFERENCES device_schedule_bindings(device_id, schedule_id) ON DELETE CASCADE,
    FOREIGN KEY (album_id) REFERENCES albums(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_dsam_album ON device_schedule_album_mappings(album_id);

-- Rounds per schedule: schedule_id '' is the frame's own settings. SQLite
-- can't change a primary key, so the table is rebuilt.
CREATE TABLE device_round_images_new (
    device_id INTEGER NOT NULL,
    schedule_id TEXT NOT NULL DEFAULT '',
    image_id INTEGER NOT NULL,
    served_at DATETIME NOT NULL,
    PRIMARY KEY (device_id, schedule_id, image_id),
    FOREIGN KEY (device_id) REFERENCES devices(id) ON DELETE CASCADE,
    FOREIGN KEY (image_id) REFERENCES images(id) ON DELETE CASCADE
);
INSERT INTO device_round_images_new (device_id, schedule_id, image_id, served_at)
    SELECT device_id, '', image_id, served_at FROM device_round_images;
DROP TABLE device_round_images;
ALTER TABLE device_round_images_new RENAME TO device_round_images;

-- A stored edit in the older schedule form that a frame with rotate_schedules
-- got without its schedule, until it is moved onto the frame's schedules.
ALTER TABLE devices ADD COLUMN schedule_edit_pending BOOLEAN NOT NULL DEFAULT 0;

-- The config the frame last reported or confirmed, which a payload's
-- schedules are made the difference from.
ALTER TABLE devices ADD COLUMN frame_config TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN frame_config_version INTEGER NOT NULL DEFAULT 0;
-- A delivered stored config is what the frame has
UPDATE devices SET frame_config = device_config, frame_config_version = config_last_updated
    WHERE config_undelivered = 0;
