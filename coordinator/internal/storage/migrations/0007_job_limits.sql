ALTER TABLE jobs ADD COLUMN IF NOT EXISTS time_limit_seconds integer NOT NULL DEFAULT 0
    CHECK (time_limit_seconds >= 0);
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS max_identifiers integer NOT NULL DEFAULT 0
    CHECK (max_identifiers >= 0);
