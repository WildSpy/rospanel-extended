-- Independent counts keep missing measurements and legacy buckets out of averages.
ALTER TABLE server_load ADD COLUMN health_sum REAL NOT NULL DEFAULT 0;
ALTER TABLE server_load ADD COLUMN health_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE server_load ADD COLUMN loss_sum REAL NOT NULL DEFAULT 0;
ALTER TABLE server_load ADD COLUMN loss_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE server_load ADD COLUMN latency_sum REAL NOT NULL DEFAULT 0;
ALTER TABLE server_load ADD COLUMN latency_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE nodes ADD COLUMN channel_mbps INTEGER NOT NULL DEFAULT 0;
ALTER TABLE settings ADD COLUMN master_channel_mbps INTEGER NOT NULL DEFAULT 0;
