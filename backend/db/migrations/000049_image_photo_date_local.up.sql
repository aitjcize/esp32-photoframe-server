-- A photo date that is a local wall-clock date (shown as is, not converted
-- to the frame's timezone).
ALTER TABLE images ADD COLUMN photo_date_local BOOLEAN NOT NULL DEFAULT 0;
