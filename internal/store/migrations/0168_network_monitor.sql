ALTER TABLE settings ADD COLUMN network_monitor TEXT NOT NULL DEFAULT '{"mode":"auto","interval":60}';
