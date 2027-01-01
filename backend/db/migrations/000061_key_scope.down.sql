-- An older server would take these for keys of frames
DELETE FROM api_keys WHERE scope <> '';
ALTER TABLE api_keys DROP COLUMN scope;
