-- mieru's traffic pattern (internal/mieru/pattern.go) on the master's lane, in mieru's
-- own encoding; '' is mieru's defaults. A node's rides in its connections.
ALTER TABLE settings
    ADD COLUMN mieru_pattern TEXT NOT NULL DEFAULT '';
