-- These only had a page of their own
DELETE FROM device_schedule_bindings WHERE source = '';
ALTER TABLE device_schedule_bindings DROP COLUMN page_id;
ALTER TABLE devices DROP COLUMN page_id;
DROP TABLE frame_pages;
