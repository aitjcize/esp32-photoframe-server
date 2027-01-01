-- Those pages can't be shown without it
UPDATE devices SET page_id = NULL WHERE page_id IN (SELECT id FROM pages WHERE layout = 'html');
UPDATE device_schedule_bindings SET page_id = NULL WHERE page_id IN (SELECT id FROM pages WHERE layout = 'html');
DELETE FROM page_setups WHERE page_id IN (SELECT id FROM pages WHERE layout = 'html');
DELETE FROM pages WHERE layout = 'html';
ALTER TABLE pages DROP COLUMN html;
