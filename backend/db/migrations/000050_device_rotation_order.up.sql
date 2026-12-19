-- How a frame steps through its photo pool: "random" (every photo once per
-- round), "oldest_first" or "newest_first" (by date taken).
ALTER TABLE devices ADD COLUMN rotation_order TEXT NOT NULL DEFAULT 'random';

-- The photos a frame has shown in its current random round, and when: the
-- latest of a source is where date order continues.
CREATE TABLE IF NOT EXISTS device_round_images (
    device_id INTEGER NOT NULL,
    image_id INTEGER NOT NULL,
    served_at DATETIME NOT NULL,
    PRIMARY KEY (device_id, image_id),
    FOREIGN KEY (device_id) REFERENCES devices(id) ON DELETE CASCADE,
    FOREIGN KEY (image_id) REFERENCES images(id) ON DELETE CASCADE
);
