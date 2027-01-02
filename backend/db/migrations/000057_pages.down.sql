-- Those pages can't be shown without it
UPDATE devices SET page_id = NULL WHERE page_id IN (SELECT id FROM pages WHERE layout = 'html');
UPDATE device_schedule_bindings SET page_id = NULL WHERE page_id IN (SELECT id FROM pages WHERE layout = 'html');
DELETE FROM page_setups WHERE page_id IN (SELECT id FROM pages WHERE layout = 'html');
DELETE FROM pages WHERE layout = 'html';

-- An older server puts these on photos by the frame's settings. Any other page
-- it can't show.
CREATE TEMP TABLE was AS
    SELECT s.device_id, s.schedule_id, s.page_id, s.spots, p.items
    FROM page_setups s JOIN pages p ON p.id = s.page_id
    LEFT JOIN devices d ON s.schedule_id = '' AND d.id = s.device_id AND d.source = 'page' AND d.page_id = s.page_id
    LEFT JOIN device_schedule_bindings b ON b.device_id = s.device_id AND b.schedule_id = s.schedule_id
         AND b.source = 'page' AND b.page_id = s.page_id
    WHERE s.page_id IN (1, 2) AND ifnull(d.id, b.device_id) IS NOT NULL;
-- What is still in its place there, with the frame's settings over the page's
CREATE TEMP TABLE shown AS
    SELECT device_id, schedule_id, json_extract(i.value, '$.widget') AS widget,
           json_patch(ifnull(json_extract(i.value, '$.settings'), '{}'),
                      ifnull(json_extract(spots, '$."' || json_extract(i.value, '$.id') || '".settings'), '{}')) AS settings
    FROM was, json_each(was.items) i
    WHERE json_extract(spots, '$."' || json_extract(i.value, '$.id') || '".widget') IS NULL
    ORDER BY device_id, schedule_id, i.key;
CREATE TEMP TABLE photo AS
    SELECT device_id, schedule_id, json_extract(settings, '$.photos') AS photos,
           json_extract(settings, '$.photos.source') AS source, json_extract(settings, '$.photos.connection_id') AS conn
    FROM shown WHERE widget = 'core/photo' AND json_extract(settings, '$.photos.source') IS NOT NULL
    GROUP BY device_id, schedule_id;
UPDATE devices SET
    layout = CASE WHEN EXISTS (SELECT 1 FROM was WHERE device_id = devices.id AND page_id = 1) THEN 'photo_overlay'
                  WHEN layout IN ('photo_info', 'side_panel') THEN layout
                  WHEN orientation = 'portrait' THEN 'photo_info' ELSE 'side_panel' END,
    show_date = EXISTS (SELECT 1 FROM shown WHERE device_id = devices.id AND widget = 'core/date'),
    show_photo_date = EXISTS (SELECT 1 FROM shown WHERE device_id = devices.id AND widget = 'core/photo-date'),
    show_weather = EXISTS (SELECT 1 FROM shown WHERE device_id = devices.id AND widget = 'core/weather'
                             AND json_extract(settings, '$.place.lat') IS NOT NULL),
    show_calendar = EXISTS (SELECT 1 FROM shown WHERE device_id = devices.id AND widget = 'core/calendar'),
    date_format = ifnull((SELECT json_extract(settings, '$.format') FROM shown WHERE device_id = devices.id
                            AND widget IN ('core/date', 'core/photo-date') LIMIT 1), ''),
    weather_lat = ifnull((SELECT json_extract(settings, '$.place.lat') FROM shown WHERE device_id = devices.id
                            AND widget = 'core/weather' LIMIT 1), weather_lat),
    weather_lon = ifnull((SELECT json_extract(settings, '$.place.lon') FROM shown WHERE device_id = devices.id
                            AND widget = 'core/weather' LIMIT 1), weather_lon),
    calendar_id = ifnull((SELECT json_extract(settings, '$.calendar.id') FROM shown WHERE device_id = devices.id
                            AND widget = 'core/calendar' LIMIT 1), calendar_id),
    calendar_connection_id = ifnull((SELECT json_extract(settings, '$.calendar.connection_id') FROM shown WHERE device_id = devices.id
                            AND widget = 'core/calendar' LIMIT 1), calendar_connection_id),
    max_calendar_events = ifnull((SELECT json_extract(settings, '$.max') FROM shown WHERE device_id = devices.id
                            AND widget = 'core/calendar' LIMIT 1), 0)
    WHERE id IN (SELECT device_id FROM was);
UPDATE devices SET source = '', image_connection_id = NULL WHERE source = 'page';
UPDATE devices SET
    source = p.source, image_connection_id = p.conn, rotation_order = ifnull(json_extract(photos, '$.rotation_order'), 'random'),
    ai_provider = iif(p.source = 'ai_generation', json_extract(photos, '$.ai_provider'), ai_provider),
    ai_model = iif(p.source = 'ai_generation', ifnull(json_extract(photos, '$.ai_model'), ''), ai_model),
    ai_prompt = iif(p.source = 'ai_generation', json_extract(photos, '$.ai_prompt'), ai_prompt),
    image_urls = iif(p.source = 'url_proxy', json_extract(photos, '$.image_urls'), image_urls)
    FROM photo p WHERE p.device_id = devices.id AND p.schedule_id = '';
UPDATE device_schedule_bindings SET source = '', image_connection_id = NULL WHERE source = 'page';
UPDATE device_schedule_bindings SET
    source = p.source, image_connection_id = p.conn, rotation_order = ifnull(json_extract(photos, '$.rotation_order'), 'random'),
    ai_provider = iif(p.source = 'ai_generation', json_extract(photos, '$.ai_provider'), ai_provider),
    ai_model = iif(p.source = 'ai_generation', ifnull(json_extract(photos, '$.ai_model'), ''), ai_model),
    ai_prompt = iif(p.source = 'ai_generation', json_extract(photos, '$.ai_prompt'), ai_prompt),
    image_urls = iif(p.source = 'url_proxy', json_extract(photos, '$.image_urls'), image_urls)
    FROM photo p WHERE p.device_id = device_schedule_bindings.device_id AND p.schedule_id = device_schedule_bindings.schedule_id;
DELETE FROM device_schedule_bindings WHERE source = '';
-- The albums picked on the page, in place of those remembered of that account
CREATE TEMP TABLE picked AS
    SELECT p.device_id, p.schedule_id, a.id AS album_id FROM photo p, json_each(p.photos, '$.album_ids') i JOIN albums a ON a.id = i.value;
DELETE FROM device_album_mappings WHERE EXISTS (SELECT 1 FROM photo p JOIN albums a ON a.id = album_id
    WHERE p.device_id = device_album_mappings.device_id AND p.schedule_id = '' AND a.source = p.source AND (p.conn IS NULL OR a.connection_id = p.conn));
DELETE FROM device_schedule_album_mappings WHERE EXISTS (SELECT 1 FROM photo p JOIN albums a ON a.id = album_id
    WHERE p.device_id = device_schedule_album_mappings.device_id AND p.schedule_id = device_schedule_album_mappings.schedule_id
      AND a.source = p.source AND (p.conn IS NULL OR a.connection_id = p.conn));
INSERT INTO device_album_mappings (device_id, album_id) SELECT device_id, album_id FROM picked WHERE schedule_id = '';
INSERT INTO device_schedule_album_mappings (device_id, schedule_id, album_id) SELECT device_id, schedule_id, album_id FROM picked WHERE schedule_id <> '';
DELETE FROM device_round_images WHERE schedule_id LIKE 'page-%';
DROP TABLE picked;
DROP TABLE photo;
DROP TABLE shown;
DROP TABLE was;
DROP TABLE page_setups;
DROP TABLE pages;
ALTER TABLE device_schedule_bindings DROP COLUMN collage;
ALTER TABLE device_schedule_bindings DROP COLUMN page_id;
ALTER TABLE devices DROP COLUMN page_id;
-- An older server would take these for keys of frames
DELETE FROM api_keys WHERE scope <> '';
ALTER TABLE api_keys DROP COLUMN scope;
