-- More room for the photo on the page Day at a glance, and three events, unless
-- it was changed already
UPDATE pages SET updated_at = CURRENT_TIMESTAMP, items = '[
  {"id":"photo","zone":"cards","widget":"core/photo","size":"large","settings":{}},
  {"id":"date","zone":"cards","widget":"core/date","size":"short","settings":{}},
  {"id":"weather","zone":"cards","widget":"core/weather","size":"short","color":"#cce4fb","accent_color":"blue","settings":{}},
  {"id":"calendar","zone":"cards","widget":"core/calendar","size":"short","color":"#fcdcd2","accent_color":"red","settings":{"max":3}},
  {"id":"chart","zone":"cards","widget":"core/ha-chart","size":"short","color":"#dbefda","accent_color":"green","settings":{"hours":24}}]'
WHERE name = 'Day at a glance' AND json(items) IN (json('[
  {"id":"photo","zone":"cards","widget":"core/photo","size":"large","settings":{}},
  {"id":"date","zone":"cards","widget":"core/date","color":"#f8cb52","settings":{}},
  {"id":"weather","zone":"cards","widget":"core/weather","color":"#cce4fb","accent_color":"blue","settings":{}},
  {"id":"calendar","zone":"cards","widget":"core/calendar","color":"#fcdcd2","accent_color":"red","settings":{}},
  {"id":"chart","zone":"cards","widget":"core/ha-chart","color":"#dbefda","accent_color":"green","settings":{"hours":24}}]'),
-- Made short by hand, as this was tried
json('[
  {"id":"photo","zone":"cards","widget":"core/photo","size":"large","settings":{}},
  {"id":"date","zone":"cards","widget":"core/date","size":"short","settings":{}},
  {"id":"weather","zone":"cards","widget":"core/weather","size":"short","color":"#cce4fb","accent_color":"blue","settings":{}},
  {"id":"calendar","zone":"cards","widget":"core/calendar","size":"short","color":"#fcdcd2","accent_color":"red","settings":{}},
  {"id":"chart","zone":"cards","widget":"core/ha-chart","size":"short","color":"#dbefda","accent_color":"green","settings":{"hours":24}}]'));
