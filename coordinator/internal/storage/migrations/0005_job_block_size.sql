ALTER TABLE jobs ADD COLUMN IF NOT EXISTS block_size integer NOT NULL DEFAULT 0
    CHECK (block_size >= 0);
