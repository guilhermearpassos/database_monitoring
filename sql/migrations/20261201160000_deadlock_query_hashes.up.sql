-- Store resolved SQL Server query_hash values per deadlock and per execution frame
-- so deadlocks integrate bidirectionally with Query Metrics, Plan Analysis, and Snapshots.
ALTER TABLE deadlocks
    ADD COLUMN IF NOT EXISTS query_hashes text[] NOT NULL DEFAULT '{}';

ALTER TABLE deadlocks
    ADD COLUMN IF NOT EXISTS frame_query_hashes jsonb NOT NULL DEFAULT '{}'::jsonb;

CREATE INDEX IF NOT EXISTS idx_deadlocks_query_hashes
    ON deadlocks USING GIN (query_hashes);
