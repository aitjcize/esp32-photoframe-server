-- What the frame last reported ("online" or "offline"; empty for one that
-- doesn't report), when the server last heard from it, and whether its
-- status_url was given this server's address.
ALTER TABLE devices ADD COLUMN reported_state TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN seen_at DATETIME;
ALTER TABLE devices ADD COLUMN status_url_filled BOOLEAN NOT NULL DEFAULT 0;
