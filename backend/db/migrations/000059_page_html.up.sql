-- A page laid out with its owner's own HTML
ALTER TABLE pages ADD COLUMN html TEXT NOT NULL DEFAULT '';
