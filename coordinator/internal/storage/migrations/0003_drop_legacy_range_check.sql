-- Older databases carry an unnamed range_to check that predates 0002 and
-- rejects the open range_to = 0 sentinel even after 0002 is applied.

ALTER TABLE jobs DROP CONSTRAINT IF EXISTS jobs_check;
