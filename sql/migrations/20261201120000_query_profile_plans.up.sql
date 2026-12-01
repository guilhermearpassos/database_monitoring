-- Store plan_handle and query_plan_hash alongside query_stat_sample so fast queries
-- captured via dm_exec_query_stats also get their Showplan XML collected and can be
-- grouped/diffed by plan shape without scanning protobuf blobs.
ALTER TABLE query_stat_sample
    ADD COLUMN IF NOT EXISTS plan_handle VARCHAR(128) DEFAULT '';

ALTER TABLE query_stat_sample
    ADD COLUMN IF NOT EXISTS query_plan_hash VARCHAR(64) DEFAULT '';

-- Accelerate query-scoped sample & wait-event lookups by (query_hash, snap_id)
CREATE INDEX IF NOT EXISTS query_samples_query_hash_snap_id_idx
    ON query_samples (query_hash, snap_id);

-- Accelerate missing plan discovery from recent query_stat_sample rows
CREATE INDEX IF NOT EXISTS query_stat_sample_plan_handle_idx
    ON query_stat_sample (plan_handle)
    WHERE plan_handle IS NOT NULL AND plan_handle <> '';
