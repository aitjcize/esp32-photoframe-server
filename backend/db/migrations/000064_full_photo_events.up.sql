-- Three events on a photo, unless the page was changed already. A frame that
-- has a number of its own keeps it.
UPDATE pages SET updated_at = CURRENT_TIMESTAMP, items = json_set(items, '$[3].settings.max', 3)
WHERE name = 'Full photo' AND json(items) = json('[
  {"id":"photo","zone":"photo","widget":"core/photo","settings":{}},
  {"id":"date","zone":"start","widget":"core/date","settings":{}},
  {"id":"photo-date","zone":"start","widget":"core/photo-date","settings":{}},
  {"id":"calendar","zone":"start","widget":"core/calendar","settings":{}},
  {"id":"weather","zone":"end","widget":"core/weather","settings":{}}]');
