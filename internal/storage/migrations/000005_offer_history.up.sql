-- One line per change of an offer (a provider's product in a location): its
-- state from observed_at until the pair's next line. availability_events
-- holds only the flips of `available`; this holds every change of stock,
-- delivery time and price as well. stock 'withdrawn' closes a history: the
-- provider stopped listing the offer.
CREATE TABLE offer_history (
  id            INTEGER PRIMARY KEY,
  provider      TEXT    NOT NULL,
  server_type   TEXT    NOT NULL,
  location      TEXT    NOT NULL,
  available     INTEGER NOT NULL,
  stock         TEXT    NOT NULL,
  lead_time     TEXT    NOT NULL,
  price_monthly TEXT    NOT NULL,
  observed_at   TEXT    NOT NULL
);
CREATE INDEX offer_history_pair_time ON offer_history (provider, server_type, location, observed_at);

-- Every pair already stored starts with its last known state, so no history
-- begins at a pair's next change with nothing before it.
INSERT INTO offer_history (provider, server_type, location, available, stock, lead_time, price_monthly, observed_at)
SELECT provider, server_type, location, available, stock, lead_time, price_monthly, strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
FROM pair_state;
