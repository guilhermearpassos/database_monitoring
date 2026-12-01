DROP INDEX IF EXISTS query_stat_sample_plan_handle_idx;
DROP INDEX IF EXISTS query_samples_query_hash_snap_id_idx;

ALTER TABLE query_stat_sample
    DROP COLUMN IF EXISTS query_plan_hash;

ALTER TABLE query_stat_sample
    DROP COLUMN IF EXISTS plan_handle;
