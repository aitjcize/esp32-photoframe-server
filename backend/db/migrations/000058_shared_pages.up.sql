-- A page is a layout with widgets that any frame can show, as its photo source
-- "page". What the widgets show there, and whether one is left out, is set for
-- each frame and schedule: page_setups.spots is {item id: {widget, settings}}.
DROP TABLE frame_pages; -- Never in a release
CREATE TABLE pages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    layout TEXT NOT NULL,
    items TEXT NOT NULL DEFAULT '[]',
    created_at DATETIME,
    updated_at DATETIME
);
CREATE TABLE page_setups (
    device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    schedule_id TEXT NOT NULL DEFAULT '', -- '' for the frame's own source
    page_id INTEGER NOT NULL REFERENCES pages(id) ON DELETE CASCADE,
    spots TEXT NOT NULL DEFAULT '{}',
    PRIMARY KEY (device_id, schedule_id, page_id)
);
UPDATE devices SET page_id = NULL;
UPDATE device_schedule_bindings SET page_id = NULL;
DELETE FROM device_schedule_bindings WHERE source = '';

-- The layouts there were for a photo
INSERT INTO pages (id, name, layout, items, created_at, updated_at) VALUES
(1, 'Full photo', 'photo_overlay', '[
  {"id":"photo","zone":"photo","widget":"core/photo","settings":{}},
  {"id":"date","zone":"start","widget":"core/date","settings":{}},
  {"id":"photo-date","zone":"start","widget":"core/photo-date","settings":{}},
  {"id":"calendar","zone":"start","widget":"core/calendar","settings":{}},
  {"id":"weather","zone":"end","widget":"core/weather","settings":{}}]',
  CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
(2, 'Photo with info panel', 'side_panel', '[
  {"id":"photo","zone":"photo","widget":"core/photo","settings":{}},
  {"id":"date","zone":"start","widget":"core/date","settings":{}},
  {"id":"photo-date","zone":"start","widget":"core/photo-date","settings":{}},
  {"id":"weather","zone":"start","widget":"core/weather","settings":{}},
  {"id":"calendar","zone":"body","widget":"core/calendar","settings":{}}]',
  CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);

-- Frames that put something on their photos now show one of these, with what
-- they had
WITH photos AS (
    SELECT id AS device_id, '' AS schedule_id, source, image_connection_id AS conn, rotation_order,
           ai_provider, ai_model, ai_prompt, image_urls
    FROM devices WHERE source <> '' AND source <> 'page'
    UNION ALL
    SELECT b.device_id, b.schedule_id, b.source, b.image_connection_id, b.rotation_order,
           iif(b.ai_prompt <> '', b.ai_provider, d.ai_provider),
           iif(b.ai_prompt <> '', b.ai_model, d.ai_model),
           iif(b.ai_prompt <> '', b.ai_prompt, d.ai_prompt),
           iif(b.image_urls NOT IN ('', '[]'), b.image_urls, d.image_urls)
    FROM device_schedule_bindings b JOIN devices d ON d.id = b.device_id WHERE b.source <> 'page'
), picked AS (
    SELECT device_id, '' AS schedule_id, album_id FROM device_album_mappings
    UNION ALL SELECT device_id, schedule_id, album_id FROM device_schedule_album_mappings
)
INSERT INTO page_setups (device_id, schedule_id, page_id, spots)
SELECT d.id, p.schedule_id, iif(d.layout IN ('side_panel', 'photo_info'), 2, 1), json_object(
    'photo', json_object('settings', json_object('photos', json_object(
        'source', p.source, 'connection_id', p.conn,
        'album_ids', json((SELECT json_group_array(a.id) FROM picked JOIN albums a ON a.id = picked.album_id
            WHERE picked.device_id = d.id AND picked.schedule_id = p.schedule_id AND a.source = p.source
              AND (p.conn IS NULL OR a.connection_id = p.conn))),
        'rotation_order', ifnull(nullif(p.rotation_order, ''), 'random'),
        'ai_provider', iif(p.source = 'ai_generation', ifnull(p.ai_provider, ''), ''),
        'ai_model', iif(p.source = 'ai_generation', ifnull(p.ai_model, ''), ''),
        'ai_prompt', iif(p.source = 'ai_generation', ifnull(p.ai_prompt, ''), ''),
        'image_urls', json(iif(p.source = 'url_proxy' AND p.image_urls <> '', p.image_urls, '[]'))))),
    'date', json(iif(d.show_date,
        json_object('settings', json_object('format', ifnull(d.date_format, ''))), '{"widget":"none"}')),
    'photo-date', json(iif(d.show_photo_date,
        json_object('settings', json_object('format', ifnull(d.date_format, ''))), '{"widget":"none"}')),
    'weather', json(iif(d.show_weather AND (d.weather_lat <> 0 OR d.weather_lon <> 0),
        json_object('settings', json_object('place', json_object('lat', d.weather_lat, 'lon', d.weather_lon))),
        '{"widget":"none"}')),
    'calendar', json(iif(d.show_calendar, json_object('settings', json_object(
        'calendar', json_object('id', ifnull(d.calendar_id, ''), 'connection_id', d.calendar_connection_id),
        'max', min(ifnull(d.max_calendar_events, 0), 10))), '{"widget":"none"}')))
FROM photos p JOIN devices d ON d.id = p.device_id
WHERE d.show_date OR d.show_photo_date OR d.show_weather OR d.show_calendar;

UPDATE devices SET show_date = 0, show_photo_date = 0, show_weather = 0, show_calendar = 0
    WHERE id IN (SELECT device_id FROM page_setups);
UPDATE devices SET source = 'page', image_connection_id = NULL,
    page_id = (SELECT page_id FROM page_setups s WHERE s.device_id = devices.id AND s.schedule_id = '')
    WHERE id IN (SELECT device_id FROM page_setups WHERE schedule_id = '');
UPDATE device_schedule_bindings SET source = 'page', image_connection_id = NULL,
    page_id = (SELECT page_id FROM page_setups s WHERE s.device_id = device_schedule_bindings.device_id
                 AND s.schedule_id = device_schedule_bindings.schedule_id)
    WHERE EXISTS (SELECT 1 FROM page_setups s WHERE s.device_id = device_schedule_bindings.device_id
                    AND s.schedule_id = device_schedule_bindings.schedule_id);
