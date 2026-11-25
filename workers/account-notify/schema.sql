CREATE TABLE subscribers (
  email TEXT PRIMARY KEY NOT NULL,
  consent_at INTEGER NOT NULL,
  confirmed INTEGER NOT NULL DEFAULT 0 CHECK (confirmed IN (0, 1))
) STRICT;
