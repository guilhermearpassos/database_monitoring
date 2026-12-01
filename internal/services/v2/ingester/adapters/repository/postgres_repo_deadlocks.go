package repository

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/guilhermearpassos/database-monitoring/internal/deadlock"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/ingester/domain"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

var _ domain.DeadlockRepository = (*PostgresRepo)(nil)

func (p *PostgresRepo) GetDeadlockCursor(ctx context.Context, serverMeta common_domain.ServerMeta) (common_domain.DeadlockCursor, error) {
	ctx, span := p.tracer.Start(ctx, "GetDeadlockCursor")
	defer span.End()

	targetID, err := p.getTargetID(ctx, p.db, serverMeta.Host)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return common_domain.DeadlockCursor{}, nil
		}
		return common_domain.DeadlockCursor{}, fmt.Errorf("get deadlock cursor target id: %w", err)
	}

	var (
		fileName       string
		fileOffset     int64
		lastOccurredAt sql.NullTime
	)
	err = p.db.QueryRowContext(ctx, `
		SELECT file_name, file_offset, last_occurred_at
		FROM deadlock_cursor
		WHERE target_id = $1
	`, targetID).Scan(&fileName, &fileOffset, &lastOccurredAt)
	if err == nil {
		var ts time.Time
		if lastOccurredAt.Valid {
			ts = lastOccurredAt.Time.UTC()
		}
		return common_domain.DeadlockCursor{
			FileName:       fileName,
			FileOffset:     fileOffset,
			LastOccurredAt: ts,
		}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return common_domain.DeadlockCursor{}, fmt.Errorf("query deadlock_cursor: %w", err)
	}

	// No persisted cursor row yet: seed from MAX(occurred_at) in deadlocks (uses idx_deadlocks_target_occurred).
	var maxOccurredAt sql.NullTime
	if err := p.db.QueryRowContext(ctx, `
		SELECT MAX(occurred_at)
		FROM deadlocks
		WHERE target_id = $1
	`, targetID).Scan(&maxOccurredAt); err != nil {
		return common_domain.DeadlockCursor{}, fmt.Errorf("query max deadlock occurred_at: %w", err)
	}
	var ts time.Time
	if maxOccurredAt.Valid {
		ts = maxOccurredAt.Time.UTC()
	}
	return common_domain.DeadlockCursor{LastOccurredAt: ts}, nil
}

// enrichDeadlockHashesFromSamples fills in any unresolved deadlock frame sql_handles using
// previously captured query_samples in Postgres (fallback when a plan was evicted from SQL Server).
func (p *PostgresRepo) enrichDeadlockHashesFromSamples(ctx context.Context, tx *sqlx.Tx, targetID int, deadlocks []*common_domain.DeadlockReport) {
	type frameRef struct {
		reportIdx int
		key       string
		b64Handle string
		isVictim  bool
	}
	var refs []frameRef
	neededB64 := make(map[string]struct{})

	for idx, d := range deadlocks {
		if d == nil || d.XMLReport == "" {
			continue
		}
		parsed, err := deadlock.ParseXML(d.XMLReport)
		if err != nil || parsed == nil {
			continue
		}
		for _, proc := range parsed.Processes {
			for _, f := range proc.Frames {
				norm, raw, ok := deadlock.NormalizeSQLHandleHex(f.SQLHandle)
				if !ok {
					continue
				}
				key := fmt.Sprintf("%s:%d", norm, f.StmtStart)
				if d.FrameQueryHashes != nil && (d.FrameQueryHashes[key] != "" || d.FrameQueryHashes[norm] != "") {
					continue
				}
				b64 := base64.StdEncoding.EncodeToString(raw)
				refs = append(refs, frameRef{reportIdx: idx, key: key, b64Handle: b64, isVictim: proc.IsVictim})
				neededB64[b64] = struct{}{}
			}
		}
	}
	if len(neededB64) == 0 {
		return
	}

	b64List := make([]string, 0, len(neededB64))
	for h := range neededB64 {
		b64List = append(b64List, h)
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT ON (qs.sql_handle) qs.sql_handle, qs.query_hash
		FROM query_samples qs
		INNER JOIN snapshot s ON s.id = qs.snap_id
		WHERE s.target_id = $1
		  AND qs.sql_handle = ANY($2)
		  AND qs.query_hash IS NOT NULL
		  AND qs.query_hash <> ''
		ORDER BY qs.sql_handle, qs.id DESC
	`, targetID, pq.Array(b64List))
	if err != nil {
		return
	}
	resolvedByB64 := make(map[string]string)
	for rows.Next() {
		var sqlHandle, queryHash string
		if scanErr := rows.Scan(&sqlHandle, &queryHash); scanErr == nil && queryHash != "" {
			resolvedByB64[sqlHandle] = queryHash
		}
	}
	_ = rows.Close()
	if len(resolvedByB64) == 0 {
		return
	}

	touched := make(map[int]struct{})
	touchedVictims := make(map[int]map[string]struct{})
	for _, ref := range refs {
		qh := resolvedByB64[ref.b64Handle]
		if qh == "" {
			continue
		}
		d := deadlocks[ref.reportIdx]
		if d.FrameQueryHashes == nil {
			d.FrameQueryHashes = make(map[string]string)
		}
		d.FrameQueryHashes[ref.key] = qh
		touched[ref.reportIdx] = struct{}{}
		if ref.isVictim {
			if touchedVictims[ref.reportIdx] == nil {
				touchedVictims[ref.reportIdx] = make(map[string]struct{})
			}
			touchedVictims[ref.reportIdx][qh] = struct{}{}
		}
	}
	for idx := range touched {
		d := deadlocks[idx]
		uniq := make(map[string]struct{}, len(d.QueryHashes)+len(d.FrameQueryHashes))
		for _, h := range d.QueryHashes {
			if h != "" {
				uniq[h] = struct{}{}
			}
		}
		for _, h := range d.FrameQueryHashes {
			if h != "" {
				uniq[h] = struct{}{}
			}
		}
		merged := make([]string, 0, len(uniq))
		for h := range uniq {
			merged = append(merged, h)
		}
		slices.Sort(merged)
		d.QueryHashes = merged

		if vSet := touchedVictims[idx]; len(vSet) > 0 {
			for _, h := range d.VictimQueryHashes {
				if h != "" {
					vSet[h] = struct{}{}
				}
			}
			vMerged := make([]string, 0, len(vSet))
			for h := range vSet {
				vMerged = append(vMerged, h)
			}
			slices.Sort(vMerged)
			d.VictimQueryHashes = vMerged
		}
	}
}

func (p *PostgresRepo) SaveDeadlocks(
	ctx context.Context,
	serverMeta common_domain.ServerMeta,
	deadlocks []*common_domain.DeadlockReport,
	cursor *common_domain.DeadlockCursor,
) (stored int, err error) {
	ctx, span := p.tracer.Start(ctx, "SaveDeadlocks")
	defer span.End()

	if len(deadlocks) == 0 && cursor == nil {
		return 0, nil
	}

	tx, err := p.db.BeginTxx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
			return
		}
		err = tx.Commit()
	}()

	targetID, err := p.getOrCreateTargetID(ctx, tx, serverMeta.Host)
	if err != nil {
		return 0, fmt.Errorf("getOrCreateTargetID: %w", err)
	}

	if len(deadlocks) > 0 {
		p.enrichDeadlockHashesFromSamples(ctx, tx, targetID, deadlocks)
	}

	const qIns = `
		INSERT INTO deadlocks (
			f_id, target_id, occurred_at, xml_hash, fingerprint, pattern,
			databases, victim_spid, max_wait_ms, process_count, resource_count,
			query_hashes, victim_query_hashes, frame_query_hashes, xml_report
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::jsonb, $15)
		ON CONFLICT (target_id, occurred_at, xml_hash) DO NOTHING
	`

	for _, d := range deadlocks {
		if d == nil || d.XMLReport == "" {
			continue
		}
		fid := d.ID
		if _, parseErr := uuid.Parse(fid); parseErr != nil {
			fid = uuid.NewString()
		}
		xmlHash := d.XMLHash
		if xmlHash == "" {
			xmlHash = deadlock.HashXML(d.XMLReport)
		}
		dbs := d.Databases
		if dbs == nil {
			dbs = []string{}
		}
		qHashes := d.QueryHashes
		if qHashes == nil {
			qHashes = []string{}
		}
		vHashes := d.VictimQueryHashes
		if vHashes == nil {
			vHashes = []string{}
		}
		frameJSON := "{}"
		if len(d.FrameQueryHashes) > 0 {
			if rawJSON, mErr := json.Marshal(d.FrameQueryHashes); mErr == nil {
				frameJSON = string(rawJSON)
			}
		}
		occurredAt := d.OccurredAt.UTC()
		if occurredAt.IsZero() {
			occurredAt = time.Now().UTC()
		}

		res, execErr := tx.ExecContext(ctx, qIns,
			fid,
			targetID,
			occurredAt,
			xmlHash,
			d.Fingerprint,
			d.Pattern,
			pq.Array(dbs),
			d.VictimSPID,
			d.MaxWaitMs,
			d.ProcessCount,
			d.ResourceCount,
			pq.Array(qHashes),
			pq.Array(vHashes),
			frameJSON,
			d.XMLReport,
		)
		if execErr != nil {
			err = fmt.Errorf("insert deadlock: %w", execErr)
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			stored += int(n)
		}
	}

	if cursor != nil {
		var lastOcc sql.NullTime
		if !cursor.LastOccurredAt.IsZero() {
			lastOcc = sql.NullTime{Time: cursor.LastOccurredAt.UTC(), Valid: true}
		}
		const qCursor = `
			INSERT INTO deadlock_cursor (target_id, file_name, file_offset, last_occurred_at, updated_at)
			VALUES ($1, $2, $3, $4, NOW() AT TIME ZONE 'utc')
			ON CONFLICT (target_id) DO UPDATE SET
				file_name = EXCLUDED.file_name,
				file_offset = EXCLUDED.file_offset,
				last_occurred_at = COALESCE(EXCLUDED.last_occurred_at, deadlock_cursor.last_occurred_at),
				updated_at = NOW() AT TIME ZONE 'utc'
		`
		if _, execErr := tx.ExecContext(ctx, qCursor, targetID, cursor.FileName, cursor.FileOffset, lastOcc); execErr != nil {
			err = fmt.Errorf("upsert deadlock_cursor: %w", execErr)
			return 0, err
		}
	}

	return stored, nil
}

func (p *PostgresRepo) PurgeDeadlocks(ctx context.Context, start time.Time, end time.Time, batchSize int) error {
	ctx, span := p.tracer.Start(ctx, "PurgeDeadlocks")
	defer span.End()

	const q = `
		WITH rows_to_delete AS (
			SELECT CTID FROM deadlocks
			WHERE occurred_at BETWEEN $1 AND $2
			LIMIT $3
		)
		DELETE FROM deadlocks USING rows_to_delete
		WHERE deadlocks.CTID = rows_to_delete.CTID
	`
	rowsAffected := int64(1)
	for rowsAffected > 0 {
		r, err := p.db.ExecContext(ctx, q, start, end, batchSize)
		if err != nil {
			return fmt.Errorf("purgeDeadlocks: %w", err)
		}
		rowsAffected, err = r.RowsAffected()
		if err != nil {
			return fmt.Errorf("purgeDeadlocks rows affected: %w", err)
		}
	}
	return nil
}
