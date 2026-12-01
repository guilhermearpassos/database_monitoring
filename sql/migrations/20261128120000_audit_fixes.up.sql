-- Widen wait_event to accommodate SQL Server nvarchar(60) wait_type values and beyond
alter table query_samples
    alter column wait_event type varchar(128);

-- Add standalone timestamp indexes for retention purges and server listing; drop redundant snapshot index
create index if not exists snapshot_snap_time_idx on snapshot (snap_time);
create index if not exists query_stat_snapshot_collected_at_idx on query_stat_snapshot (collected_at);
create index if not exists deadlocks_occurred_at_idx on deadlocks (occurred_at);