-- Whether two photos go together is set where they are from: for a schedule
-- (NULL: as for the frame), and for each photo on a page.
ALTER TABLE device_schedule_bindings ADD COLUMN collage NUMERIC;

-- It was the frame's for the photo a page is around
UPDATE page_setups SET spots = (
    SELECT json_set(page_setups.spots, '$."' || json_extract(i.value, '$.id') || '".settings.photos.collage', json('true'))
    FROM pages p, json_each(p.items) i
    WHERE p.id = page_setups.page_id AND json_extract(i.value, '$.zone') = 'photo')
WHERE device_id IN (SELECT id FROM devices WHERE enable_collage)
  AND EXISTS (
    SELECT 1 FROM pages p, json_each(p.items) i
    WHERE p.id = page_setups.page_id AND json_extract(i.value, '$.zone') = 'photo'
      AND json_extract(page_setups.spots, '$."' || json_extract(i.value, '$.id') || '".settings.photos.source') IS NOT NULL);
