-- What a key is for: '' a frame, 'pages' building pages and nothing else
ALTER TABLE api_keys ADD COLUMN scope TEXT NOT NULL DEFAULT '';
