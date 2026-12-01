DROP INDEX IF EXISTS idx_deadlocks_victim_query_hashes;

ALTER TABLE deadlocks
    DROP COLUMN IF EXISTS victim_query_hashes;
