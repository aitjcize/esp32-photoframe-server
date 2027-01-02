-- A page is a layout with widgets that any frame can show, as its photo source
-- "page". items is a JSON list of {id, zone, widget, size, color, settings},
-- html the owner's own in place of a layout. What the widgets show on a frame,
-- and whether one is left out, is set for each frame and schedule:
-- page_setups.spots is {item id: {widget, settings}}.
CREATE TABLE pages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    layout TEXT NOT NULL,
    items TEXT NOT NULL DEFAULT '[]',
    html TEXT NOT NULL DEFAULT '',
    settings TEXT, -- What is chosen for the page's own, such as its backdrop
    position INTEGER NOT NULL DEFAULT 0, -- They are listed by this, then by age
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
ALTER TABLE devices ADD COLUMN page_id INTEGER;
ALTER TABLE device_schedule_bindings ADD COLUMN page_id INTEGER;
-- Whether two photos go together, NULL: as for the frame
ALTER TABLE device_schedule_bindings ADD COLUMN collage NUMERIC;
-- What a key is for: '' a frame, 'agent' an AI agent
ALTER TABLE api_keys ADD COLUMN scope TEXT NOT NULL DEFAULT '';

-- The first two are the layouts there were for a photo
INSERT INTO pages (id, name, layout, position, items, created_at, updated_at) VALUES
(1, 'Photo with info overlay', 'photo_overlay', 0, '[
  {"id":"photo","zone":"photo","widget":"core/photo","settings":{}},
  {"id":"date","zone":"start","widget":"core/date","settings":{}},
  {"id":"photo-date","zone":"start","widget":"core/photo-date","settings":{}},
  {"id":"calendar","zone":"start","widget":"core/calendar","settings":{"max":3}},
  {"id":"weather","zone":"end","widget":"core/weather","settings":{}}]',
  CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
(2, 'Photo with info panel', 'side_panel', 0, '[
  {"id":"photo","zone":"photo","widget":"core/photo","settings":{}},
  {"id":"date","zone":"start","widget":"core/date","settings":{}},
  {"id":"photo-date","zone":"start","widget":"core/photo-date","settings":{}},
  {"id":"weather","zone":"start","widget":"core/weather","settings":{}},
  {"id":"calendar","zone":"body","widget":"core/calendar","settings":{}}]',
  CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
(3, 'Day at a glance', 'dashboard', -1, '[
  {"id":"photo","zone":"cards","widget":"core/photo","size":"large","settings":{}},
  {"id":"date","zone":"cards","widget":"core/date","size":"short","settings":{}},
  {"id":"weather","zone":"cards","widget":"core/weather","size":"short","color":"#cce4fb","accent_color":"blue","settings":{}},
  {"id":"calendar","zone":"cards","widget":"core/calendar","size":"short","color":"#fcdcd2","accent_color":"red","settings":{"max":3}},
  {"id":"chart","zone":"cards","widget":"core/ha-chart","size":"short","color":"#dbefda","accent_color":"green","settings":{"hours":24}}]',
  CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);

-- Frames that put something on their photos now show one of these, with what
-- they had
WITH photos AS (
    SELECT id AS device_id, '' AS schedule_id, source, image_connection_id AS conn, rotation_order,
           ai_provider, ai_model, ai_prompt, image_urls
    FROM devices WHERE source <> ''
    UNION ALL
    SELECT b.device_id, b.schedule_id, b.source, b.image_connection_id, b.rotation_order,
           iif(b.ai_prompt <> '', b.ai_provider, d.ai_provider),
           iif(b.ai_prompt <> '', b.ai_model, d.ai_model),
           iif(b.ai_prompt <> '', b.ai_prompt, d.ai_prompt),
           iif(b.image_urls LIKE '[%' AND b.image_urls <> '[]', b.image_urls, d.image_urls)
    FROM device_schedule_bindings b JOIN devices d ON d.id = b.device_id WHERE b.source <> ''
), picked AS (
    SELECT device_id, '' AS schedule_id, album_id FROM device_album_mappings
    UNION ALL SELECT device_id, schedule_id, album_id FROM device_schedule_album_mappings
)
INSERT INTO page_setups (device_id, schedule_id, page_id, spots)
SELECT d.id, p.schedule_id, iif(d.layout IN ('side_panel', 'photo_info'), 2, 1), json_object(
    'photo', json_object('settings', json_object('photos', json_patch(json_object(
        'source', p.source, 'connection_id', p.conn,
        'album_ids', json((SELECT json_group_array(a.id) FROM picked JOIN albums a ON a.id = picked.album_id
            WHERE picked.device_id = d.id AND picked.schedule_id = p.schedule_id AND a.source = p.source
              AND (p.conn IS NULL OR a.connection_id = p.conn))),
        'rotation_order', ifnull(nullif(p.rotation_order, ''), 'random'),
        'ai_provider', iif(p.source = 'ai_generation', ifnull(p.ai_provider, ''), ''),
        'ai_model', iif(p.source = 'ai_generation', ifnull(p.ai_model, ''), ''),
        'ai_prompt', iif(p.source = 'ai_generation', ifnull(p.ai_prompt, ''), ''),
        'image_urls', json(iif(p.source = 'url_proxy' AND p.image_urls LIKE '[%' AND json_valid(p.image_urls), p.image_urls, '[]'))),
        -- Whether two go together is the photo's now
        iif(d.enable_collage, '{"collage":true}', '{}')))),
    'date', json(iif(d.show_date,
        json_object('settings', json_object('format', ifnull(d.date_format, ''))), '{"widget":"none"}')),
    'photo-date', json(iif(d.show_photo_date,
        json_object('settings', json_object('format', ifnull(d.date_format, ''))), '{"widget":"none"}')),
    'weather', json(iif(d.show_weather AND (d.weather_lat <> 0 OR d.weather_lon <> 0),
        json_object('settings', json_object('place', json_object('lat', ifnull(d.weather_lat, 0), 'lon', ifnull(d.weather_lon, 0)))),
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
