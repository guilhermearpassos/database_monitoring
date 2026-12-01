-- Persist per-target deadlock collection cursor (event_file name/offset + last_occurred_at)
-- so agent deadlock collection is completely stateless across restarts and survives retention purges.
CREATE TABLE IF NOT EXISTS deadlock_cursor (
    target_id        int PRIMARY KEY REFERENCES target (id) ON DELETE CASCADE,
    file_name        varchar(512) NOT NULL DEFAULT '',
    file_offset      bigint NOT NULL DEFAULT 0,
    last_occurred_at timestamp NULL,
    updated_at       timestamp NOT NULL DEFAULT (NOW() AT TIME ZONE 'utc')
);
