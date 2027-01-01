-- The pages the server comes with, which can't be deleted
ALTER TABLE pages ADD COLUMN built_in NUMERIC NOT NULL DEFAULT 0;
INSERT INTO pages (name, layout, items, created_at, updated_at)
SELECT 'Day at a glance', 'dashboard', '[
  {"id":"photo","zone":"cards","widget":"core/photo","size":"large","settings":{}},
  {"id":"date","zone":"cards","widget":"core/date","settings":{}},
  {"id":"weather","zone":"cards","widget":"core/weather","color":"#accbff","settings":{}},
  {"id":"calendar","zone":"cards","widget":"core/calendar","color":"#fce1e1","settings":{}},
  {"id":"chart","zone":"cards","widget":"core/ha-chart","settings":{"hours":24}}]',
  CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
WHERE NOT EXISTS (SELECT 1 FROM pages WHERE name = 'Day at a glance'); -- Kept by the way back
UPDATE pages SET built_in = 1 WHERE id IN (1, 2) OR name = 'Day at a glance';
