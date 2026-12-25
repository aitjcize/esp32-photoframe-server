-- The addresses a frame, or one of its schedules, shows pictures from: a JSON
-- list each, in place of one list for all frames with those it is bound to.
ALTER TABLE devices ADD COLUMN image_urls TEXT NOT NULL DEFAULT '[]';
-- Empty: the frame's
ALTER TABLE device_schedule_bindings ADD COLUMN image_urls TEXT NOT NULL DEFAULT '[]';

-- What each frame was shown until now: the addresses bound to it, and those
-- bound to none. Also for frames on another source, or with a schedule on this
-- one. url_sources and device_url_mappings stay, unused, for a rollback.
UPDATE devices SET image_urls = (
    SELECT json_group_array(url) FROM (
        SELECT TRIM(s.url) AS url, MIN(s.id) AS first
        FROM url_sources s
        WHERE TRIM(COALESCE(s.url, '')) <> ''
          AND (EXISTS (SELECT 1 FROM device_url_mappings m
                       WHERE m.url_source_id = s.id AND m.device_id = devices.id)
               OR NOT EXISTS (SELECT 1 FROM device_url_mappings m
                              WHERE m.url_source_id = s.id))
        GROUP BY TRIM(s.url)
        ORDER BY first
    )
);
