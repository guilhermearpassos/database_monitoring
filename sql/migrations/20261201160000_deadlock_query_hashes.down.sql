DROP INDEX IF EXISTS idx_deadlocks_query_hashes;

ALTER TABLE deadlocks
    DROP COLUMN IF EXISTS frame_query_hashes,
    DROP COLUMN IF EXISTS query_hashes;
