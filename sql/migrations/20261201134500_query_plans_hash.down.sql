DROP INDEX IF EXISTS query_plans_target_id_plan_hash_idx;

ALTER TABLE query_plans
    DROP COLUMN IF EXISTS query_plan_hash;
