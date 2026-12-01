-- Track which query hashes were specifically the Error 1205 deadlock victim
-- so users can rank and filter the most frequently killed queries.
ALTER TABLE deadlocks
    ADD COLUMN IF NOT EXISTS victim_query_hashes text[] NOT NULL DEFAULT '{}';

CREATE INDEX IF NOT EXISTS idx_deadlocks_victim_query_hashes
    ON deadlocks USING GIN (victim_query_hashes);
