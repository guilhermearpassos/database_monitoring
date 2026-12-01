-- Store normalized QueryPlanHash directly on query_plans at ingestion time
-- so read queries don't need to detoast or regex-scan plan_xml.
ALTER TABLE query_plans
    ADD COLUMN IF NOT EXISTS query_plan_hash VARCHAR(64) DEFAULT '';

CREATE INDEX IF NOT EXISTS query_plans_target_id_plan_hash_idx
    ON query_plans (target_id, query_plan_hash)
    WHERE query_plan_hash IS NOT NULL AND query_plan_hash <> '';
