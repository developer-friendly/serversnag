-- An indexed column cannot be dropped: the indexes go first.
DROP INDEX availability_events_provider_pair_time;
DROP INDEX watches_provider_pair;
DROP TABLE provider_catalog;
ALTER TABLE availability_events DROP COLUMN provider;
ALTER TABLE pair_state DROP COLUMN price_monthly;
ALTER TABLE pair_state DROP COLUMN lead_time;
ALTER TABLE pair_state DROP COLUMN stock;
ALTER TABLE pair_state DROP COLUMN provider;
ALTER TABLE watches DROP COLUMN provider;
