UPDATE pages SET updated_at = CURRENT_TIMESTAMP, items = '[
  {"id":"photo","zone":"cards","widget":"core/photo","size":"large","settings":{}},
  {"id":"date","zone":"cards","widget":"core/date","settings":{}},
  {"id":"weather","zone":"cards","widget":"core/weather","color":"#accbff","settings":{}},
  {"id":"calendar","zone":"cards","widget":"core/calendar","color":"#fce1e1","settings":{}},
  {"id":"chart","zone":"cards","widget":"core/ha-chart","settings":{"hours":24}}]'
WHERE name = 'Day at a glance' AND json(items) = json('[
  {"id":"photo","zone":"cards","widget":"core/photo","size":"large","settings":{}},
  {"id":"date","zone":"cards","widget":"core/date","color":"#f8cb52","settings":{}},
  {"id":"weather","zone":"cards","widget":"core/weather","color":"#cce4fb","accent_color":"blue","settings":{}},
  {"id":"calendar","zone":"cards","widget":"core/calendar","color":"#fcdcd2","accent_color":"red","settings":{}},
  {"id":"chart","zone":"cards","widget":"core/ha-chart","color":"#dbefda","accent_color":"green","settings":{"hours":24}}]');
ALTER TABLE pages DROP COLUMN position;
ALTER TABLE pages ADD COLUMN built_in NUMERIC NOT NULL DEFAULT 0;
UPDATE pages SET built_in = 1 WHERE id IN (1, 2) OR name = 'Day at a glance';
