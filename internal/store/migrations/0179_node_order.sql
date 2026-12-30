-- The order of the server cards in the panel: JSON list of node ids (0 = the master).
ALTER TABLE settings ADD COLUMN node_order TEXT NOT NULL DEFAULT '[]';
