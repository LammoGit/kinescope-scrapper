-- Videos discovered by parse jobs do not have a file size yet.
-- Keep the non-negative invariant instead of requiring a positive size.

ALTER TABLE videos DROP CONSTRAINT IF EXISTS videos_file_size_check;
ALTER TABLE videos ADD CONSTRAINT videos_file_size_check CHECK (file_size >= 0);
