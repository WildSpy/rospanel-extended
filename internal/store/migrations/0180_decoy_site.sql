-- A server's own decoy site (an uploaded ZIP, a directory, a reverse proxy) instead of the
-- bundled template: JSON model.DecoySite, '' = the template.
ALTER TABLE settings ADD COLUMN decoy_site TEXT NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN decoy_site TEXT NOT NULL DEFAULT '';
