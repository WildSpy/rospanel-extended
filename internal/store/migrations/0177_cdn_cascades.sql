CREATE TABLE IF NOT EXISTS cdn_cascades (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 config TEXT NOT NULL CHECK(json_valid(config)),
 entry_node_id INTEGER GENERATED ALWAYS AS (json_extract(config,'$.entry_node_id')) STORED UNIQUE NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
 exit_node_id INTEGER GENERATED ALWAYS AS (json_extract(config,'$.exit_node_id')) STORED NOT NULL REFERENCES nodes(id) ON DELETE RESTRICT,
 CHECK(entry_node_id <> exit_node_id)
);
CREATE INDEX IF NOT EXISTS cdn_exit ON cdn_cascades(exit_node_id);
