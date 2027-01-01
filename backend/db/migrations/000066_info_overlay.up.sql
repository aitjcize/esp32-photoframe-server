-- Named like its twin, "Photo with info panel", unless it has a name of its owner's
UPDATE pages SET updated_at = CURRENT_TIMESTAMP, name = 'Photo with info overlay'
WHERE name = 'Full photo' AND layout = 'photo_overlay';
