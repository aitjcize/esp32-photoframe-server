UPDATE pages SET updated_at = CURRENT_TIMESTAMP, items = json_remove(items, '$[3].settings.max')
WHERE name = 'Full photo' AND json(items) = json('[
  {"id":"photo","zone":"photo","widget":"core/photo","settings":{}},
  {"id":"date","zone":"start","widget":"core/date","settings":{}},
  {"id":"photo-date","zone":"start","widget":"core/photo-date","settings":{}},
  {"id":"calendar","zone":"start","widget":"core/calendar","settings":{"max":3}},
  {"id":"weather","zone":"end","widget":"core/weather","settings":{}}]');
