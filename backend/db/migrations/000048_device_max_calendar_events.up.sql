-- How many calendar events the frame's layout shows; 0 = the layout's own
-- default for the panel size.
ALTER TABLE devices ADD COLUMN max_calendar_events INTEGER NOT NULL DEFAULT 0;
