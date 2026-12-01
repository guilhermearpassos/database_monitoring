create index if not exists snapshot_target_id_snap_time_index on snapshot (target_id, snap_time);
drop index if exists deadlocks_occurred_at_idx;
drop index if exists query_stat_snapshot_collected_at_idx;
drop index if exists snapshot_snap_time_idx;

alter table query_plans drop constraint if exists query_plans_target_id_plan_handle_unique;