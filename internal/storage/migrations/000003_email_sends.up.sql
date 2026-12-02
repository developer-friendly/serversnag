-- Confirmation emails sent in the last day, one row each, so the per-address
-- and global daily limits survive a restart. key_hash is a hash of the
-- normalized address, never the address; rows are pruned after a day.
CREATE TABLE email_sends (
  key_hash TEXT NOT NULL,
  sent_at  TEXT NOT NULL
);
CREATE INDEX email_sends_key ON email_sends(key_hash, sent_at);
CREATE INDEX email_sends_time ON email_sends(sent_at);
