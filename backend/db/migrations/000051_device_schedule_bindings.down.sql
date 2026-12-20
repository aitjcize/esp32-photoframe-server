CREATE TABLE device_round_images_old (
    device_id INTEGER NOT NULL,
    image_id INTEGER NOT NULL,
    served_at DATETIME NOT NULL,
    PRIMARY KEY (device_id, image_id),
    FOREIGN KEY (device_id) REFERENCES devices(id) ON DELETE CASCADE,
    FOREIGN KEY (image_id) REFERENCES images(id) ON DELETE CASCADE
);
INSERT INTO device_round_images_old (device_id, image_id, served_at)
    SELECT device_id, image_id, served_at FROM device_round_images WHERE schedule_id = '';
DROP TABLE device_round_images;
ALTER TABLE device_round_images_old RENAME TO device_round_images;

DROP TABLE IF EXISTS device_schedule_album_mappings;
DROP TABLE IF EXISTS device_schedule_bindings;
ALTER TABLE devices DROP COLUMN schedule_edit_pending;
ALTER TABLE devices DROP COLUMN frame_config;
ALTER TABLE devices DROP COLUMN frame_config_version;
