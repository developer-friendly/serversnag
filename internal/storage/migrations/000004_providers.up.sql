-- More than one provider. Additive only: the previous release keeps running
-- on this schema after a rollback, so no key, column or table it uses changes.
-- Rows written without a provider are Hetzner's.
ALTER TABLE watches             ADD COLUMN provider      TEXT NOT NULL DEFAULT 'hetzner';
ALTER TABLE pair_state          ADD COLUMN provider      TEXT NOT NULL DEFAULT 'hetzner';
ALTER TABLE pair_state          ADD COLUMN stock         TEXT NOT NULL DEFAULT ''; -- available|low|unavailable|unknown, '' before the first poll
ALTER TABLE pair_state          ADD COLUMN lead_time     TEXT NOT NULL DEFAULT ''; -- the provider's wording when delivery is not immediate
ALTER TABLE pair_state          ADD COLUMN price_monthly TEXT NOT NULL DEFAULT ''; -- decimal string
ALTER TABLE availability_events ADD COLUMN provider      TEXT NOT NULL DEFAULT 'hetzner';

-- What each provider sells and where, as one JSON row per provider. Replaces
-- catalog, which stays for the previous release to read.
CREATE TABLE provider_catalog (
  provider   TEXT PRIMARY KEY,
  body       TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE INDEX watches_provider_pair ON watches(provider, server_type, location);
CREATE INDEX availability_events_provider_pair_time ON availability_events(provider, server_type, location, observed_at);
