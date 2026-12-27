-- The operator's own geosite/geoip databases: JSON list of {name, urls}.
ALTER TABLE settings ADD COLUMN geo_sources TEXT NOT NULL DEFAULT '[]';
