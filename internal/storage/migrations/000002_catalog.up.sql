-- The last server types and locations Hetzner returned, as one JSON row, so a
-- restart serves the board and replays alerts before the first poll answers.
CREATE TABLE catalog (
  id         INTEGER PRIMARY KEY CHECK (id = 1),
  body       TEXT    NOT NULL,
  updated_at TEXT    NOT NULL
);
