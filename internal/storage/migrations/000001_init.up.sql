-- ServerSnag schema v1. Times are UTC text in 2006-01-02T15:04:05.000Z.

CREATE TABLE destinations (
  id                INTEGER PRIMARY KEY,         -- TSID
  channel           TEXT    NOT NULL,            -- telegram|webpush|email|ntfy|discord|slack|webhook
  target            TEXT    NOT NULL DEFAULT '', -- chat id, push subscription JSON, email, URL
  target_hash       TEXT    NOT NULL DEFAULT '', -- sha256(channel|normalized target)
  secret            TEXT    NOT NULL DEFAULT '', -- webhook HMAC secret
  status            TEXT    NOT NULL,            -- pending|active|paused|disabled
  verify_token_hash TEXT,
  verify_expires_at TEXT,
  fail_count        INTEGER NOT NULL DEFAULT 0,
  last_error        TEXT    NOT NULL DEFAULT '',
  created_at        TEXT    NOT NULL,
  updated_at        TEXT    NOT NULL,
  verified_at       TEXT,
  disabled_at       TEXT
);
CREATE INDEX destinations_target ON destinations(channel, target_hash);
CREATE INDEX destinations_verify ON destinations(verify_token_hash);

CREATE TABLE watches (
  destination_id INTEGER NOT NULL REFERENCES destinations(id) ON DELETE CASCADE,
  server_type    TEXT    NOT NULL,
  location       TEXT    NOT NULL,               -- location name or '*'
  PRIMARY KEY (destination_id, server_type, location)
);
CREATE INDEX watches_pair ON watches(server_type, location);

CREATE TABLE pair_state (
  server_type       TEXT    NOT NULL,
  location          TEXT    NOT NULL,
  available         INTEGER NOT NULL,
  changed_at        TEXT    NOT NULL,
  last_available_at TEXT,
  last_fell_at      TEXT,
  last_seen_at      TEXT    NOT NULL,
  PRIMARY KEY (server_type, location)
);

CREATE TABLE availability_events (
  id            INTEGER PRIMARY KEY,           -- TSID assigned at detection
  server_type   TEXT    NOT NULL,
  location      TEXT    NOT NULL,
  available     INTEGER NOT NULL,
  observed_at   TEXT    NOT NULL,
  alert         INTEGER NOT NULL DEFAULT 0,    -- 1 when this change alerts subscribers
  dispatched_at TEXT                           -- outbox: set once every job finished
);
CREATE INDEX availability_events_pair_time ON availability_events(server_type, location, observed_at);
CREATE INDEX availability_events_outbox ON availability_events(alert, dispatched_at, observed_at);

CREATE TABLE deliveries (
  id             INTEGER PRIMARY KEY,
  destination_id INTEGER NOT NULL,
  event_id       INTEGER NOT NULL,
  channel        TEXT    NOT NULL,
  status         TEXT    NOT NULL,             -- sent|failed|gone|dropped|capped|config_error
  error_code     TEXT    NOT NULL DEFAULT '',
  detected_at    TEXT    NOT NULL,
  sent_at        TEXT    NOT NULL,
  latency_ms     INTEGER NOT NULL
);
CREATE INDEX deliveries_sent_at ON deliveries(sent_at);

CREATE TABLE altcha_used (
  signature  TEXT PRIMARY KEY,
  expires_at TEXT NOT NULL
);
