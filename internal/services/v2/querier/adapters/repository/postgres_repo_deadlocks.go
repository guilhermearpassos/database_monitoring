package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/guilhermearpassos/database-monitoring/internal/common/custom_errors"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/domain"
	"github.com/lib/pq"
)

var _ domain.DeadlockRepository = (*PostgresRepo)(nil)

func buildDeadlockWhere(params domain.DeadlockListParams, includeDatabases bool) (string, []any) {
	args := []any{params.Host, params.Start.UTC(), params.End.UTC()}
	where := `t.host = $1 AND d.occurred_at BETWEEN $2 AND $3`

	if includeDatabases && len(params.Databases) > 0 {
		args = append(args, pq.Array(params.Databases))
		where += fmt.Sprintf(` AND d.databases && $%d`, len(args))
	}
	if len(params.Patterns) > 0 {
		args = append(args, pq.Array(params.Patterns))
		where += fmt.Sprintf(` AND d.pattern = ANY($%d)`, len(args))
	}
	if qh := strings.TrimSpace(params.QueryHash); qh != "" {
		args = append(args, pq.Array([]string{qh}))
		where += fmt.Sprintf(` AND d.query_hashes @> $%d::text[]`, len(args))
	}
	if q := strings.TrimSpace(params.Search); q != "" {
		args = append(args, "%"+q+"%")
		idx := len(args)
		where += fmt.Sprintf(
			` AND (d.victim_spid ILIKE $%d OR d.pattern ILIKE $%d OR array_to_string(d.databases, ' ') ILIKE $%d OR array_to_string(d.query_hashes, ' ') ILIKE $%d OR d.xml_report ILIKE $%d)`,
			idx, idx, idx, idx, idx,
		)
	}
	return where, args
}

func normalizeDeadlockPagination(page, pageSize int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 25
	}
	if pageSize > 200 {
		pageSize = 200
	}
	return page, pageSize
}

func chooseDeadlockBucketSeconds(start, end time.Time) int64 {
	spanSec := end.Sub(start).Seconds()
	if spanSec < 60 {
		spanSec = 60
	}
	var bucketSec float64
	switch {
	case spanSec <= 15*60:
		bucketSec = 10
	case spanSec <= 2*3600:
		bucketSec = 60
	case spanSec <= 12*3600:
		bucketSec = 5 * 60
	case spanSec <= 48*3600:
		bucketSec = 15 * 60
	case spanSec <= 7*86400:
		bucketSec = 3600
	default:
		bucketSec = 6 * 3600
	}
	minBucket := math.Ceil(spanSec / 999.0)
	if minBucket > bucketSec {
		bucketSec = minBucket
	}
	if bucketSec < 1 {
		bucketSec = 1
	}
	return int64(bucketSec)
}

func (p *PostgresRepo) ListDeadlocks(
	ctx context.Context,
	params domain.DeadlockListParams,
) (domain.DeadlockListResult, error) {
	ctx, span := p.tracer.Start(ctx, "ListDeadlocks")
	defer span.End()

	page, pageSize := normalizeDeadlockPagination(params.Page, params.PageSize)
	offset := (page - 1) * pageSize
	viewMode := strings.ToLower(strings.TrimSpace(params.ViewMode))
	if viewMode != "patterns" {
		viewMode = "events"
	}
	dir := "DESC"
	if strings.EqualFold(strings.TrimSpace(params.SortDir), "asc") {
		dir = "ASC"
	}
	sortField := strings.ToLower(strings.TrimSpace(params.SortField))

	where, args := buildDeadlockWhere(params, true)
	args = append(args, pageSize, offset)
	limitIdx := len(args) - 1
	offsetIdx := len(args)

	var query string
	if viewMode == "patterns" {
		var orderExpr string
		switch sortField {
		case "timestamp":
			orderExpr = fmt.Sprintf("l.occurred_at %s, l.id %s", dir, dir)
		case "max_wait_ms":
			orderExpr = fmt.Sprintf("l.max_wait_ms %s, l.occurred_at DESC, l.id DESC", dir)
		case "pattern":
			orderExpr = fmt.Sprintf("l.pattern %s, l.occurred_at DESC, l.id DESC", dir)
		case "occurrences":
			fallthrough
		default:
			orderExpr = fmt.Sprintf("a.occ %s, l.occurred_at DESC, l.id DESC", dir)
		}

		query = fmt.Sprintf(`
			WITH filtered AS (
				SELECT d.id, d.occurred_at, COALESCE(NULLIF(d.fingerprint, ''), d.f_id::text) AS fp, d.pattern, d.max_wait_ms
				FROM deadlocks d
				INNER JOIN public.target t ON t.id = d.target_id
				WHERE %s
			),
			fp_agg AS (
				SELECT fp, COUNT(*)::int AS occ
				FROM filtered
				GROUP BY fp
			),
			latest_per_fp AS (
				SELECT DISTINCT ON (fp)
					id, occurred_at, fp, pattern, max_wait_ms
				FROM filtered
				ORDER BY fp, occurred_at DESC, id DESC
			),
			paged AS (
				SELECT
					l.id,
					a.occ,
					COUNT(*) OVER()::bigint AS total_count,
					ROW_NUMBER() OVER(ORDER BY %s) AS rn
				FROM latest_per_fp l
				INNER JOIN fp_agg a ON a.fp = l.fp
				ORDER BY %s
				LIMIT $%d OFFSET $%d
			)
			SELECT
				d.f_id::text,
				t.host,
				d.occurred_at,
				d.xml_report,
				d.xml_hash,
				d.fingerprint,
				d.pattern,
				d.databases,
				d.victim_spid,
				d.max_wait_ms,
				d.process_count,
				d.resource_count,
				d.query_hashes,
				d.victim_query_hashes,
				d.frame_query_hashes::text,
				p.occ,
				p.total_count
			FROM paged p
			INNER JOIN deadlocks d ON d.id = p.id
			INNER JOIN public.target t ON t.id = d.target_id
			ORDER BY p.rn ASC
		`, where, orderExpr, orderExpr, limitIdx, offsetIdx)
	} else {
		var orderExpr string
		switch sortField {
		case "max_wait_ms":
			orderExpr = fmt.Sprintf("f.max_wait_ms %s, f.occurred_at DESC, f.id DESC", dir)
		case "pattern":
			orderExpr = fmt.Sprintf("f.pattern %s, f.occurred_at DESC, f.id DESC", dir)
		case "occurrences":
			orderExpr = fmt.Sprintf("COALESCE(fc.occ, 1) %s, f.occurred_at DESC, f.id DESC", dir)
		case "timestamp":
			fallthrough
		default:
			orderExpr = fmt.Sprintf("f.occurred_at %s, f.id %s", dir, dir)
		}

		query = fmt.Sprintf(`
			WITH filtered AS (
				SELECT d.id, d.occurred_at, COALESCE(NULLIF(d.fingerprint, ''), d.f_id::text) AS fp, d.pattern, d.max_wait_ms
				FROM deadlocks d
				INNER JOIN public.target t ON t.id = d.target_id
				WHERE %s
			),
			fp_counts AS (
				SELECT fp, COUNT(*)::int AS occ
				FROM filtered
				GROUP BY fp
			),
			paged AS (
				SELECT
					f.id,
					COALESCE(fc.occ, 1) AS occ,
					COUNT(*) OVER()::bigint AS total_count,
					ROW_NUMBER() OVER(ORDER BY %s) AS rn
				FROM filtered f
				LEFT JOIN fp_counts fc ON fc.fp = f.fp
				ORDER BY %s
				LIMIT $%d OFFSET $%d
			)
			SELECT
				d.f_id::text,
				t.host,
				d.occurred_at,
				d.xml_report,
				d.xml_hash,
				d.fingerprint,
				d.pattern,
				d.databases,
				d.victim_spid,
				d.max_wait_ms,
				d.process_count,
				d.resource_count,
				d.query_hashes,
				d.victim_query_hashes,
				d.frame_query_hashes::text,
				p.occ,
				p.total_count
			FROM paged p
			INNER JOIN deadlocks d ON d.id = p.id
			INNER JOIN public.target t ON t.id = d.target_id
			ORDER BY p.rn ASC
		`, where, orderExpr, orderExpr, limitIdx, offsetIdx)
	}

	rows, err := p.db.QueryContext(ctx, query, args...)
	if err != nil {
		return domain.DeadlockListResult{}, fmt.Errorf("listing deadlocks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	results := make([]*common_domain.DeadlockReport, 0, pageSize)
	var totalCount int64
	for rows.Next() {
		var (
			id            string
			srvHost       string
			occurredAt    time.Time
			xmlReport     string
			xmlHash       string
			fingerprint   string
			pattern       string
			dbs           pq.StringArray
			victimSPID    string
			maxWaitMs     int64
			processCount  int32
			resourceCount int32
			qHashes       pq.StringArray
			vHashes       pq.StringArray
			frameJSON     string
			occ           int32
			rowTotal      int64
		)
		if err := rows.Scan(
			&id,
			&srvHost,
			&occurredAt,
			&xmlReport,
			&xmlHash,
			&fingerprint,
			&pattern,
			&dbs,
			&victimSPID,
			&maxWaitMs,
			&processCount,
			&resourceCount,
			&qHashes,
			&vHashes,
			&frameJSON,
			&occ,
			&rowTotal,
		); err != nil {
			return domain.DeadlockListResult{}, fmt.Errorf("scan deadlock row: %w", err)
		}
		totalCount = rowTotal
		var frameMap map[string]string
		if frameJSON != "" && frameJSON != "{}" {
			_ = json.Unmarshal([]byte(frameJSON), &frameMap)
		}
		results = append(results, &common_domain.DeadlockReport{
			ID:                 id,
			Server:             common_domain.ServerMeta{Host: srvHost, Type: "mssql"},
			OccurredAt:         occurredAt.UTC(),
			XMLReport:          xmlReport,
			XMLHash:            xmlHash,
			Fingerprint:        fingerprint,
			Pattern:            pattern,
			Databases:          []string(dbs),
			VictimSPID:         victimSPID,
			MaxWaitMs:          maxWaitMs,
			ProcessCount:       processCount,
			ResourceCount:      resourceCount,
			QueryHashes:        []string(qHashes),
			VictimQueryHashes:  []string(vHashes),
			FrameQueryHashes:   frameMap,
			PatternOccurrences: occ,
		})
	}
	if err := rows.Err(); err != nil {
		return domain.DeadlockListResult{}, fmt.Errorf("deadlocks rows.Err: %w", err)
	}

	// If OFFSET is past the end of matching rows, report accurate total_count so UI can clamp page cleanly.
	if len(results) == 0 && offset > 0 {
		countWhere, countArgs := buildDeadlockWhere(params, true)
		var countQuery string
		if viewMode == "patterns" {
			countQuery = fmt.Sprintf(`
				SELECT COUNT(DISTINCT COALESCE(NULLIF(d.fingerprint, ''), d.f_id::text))::bigint
				FROM deadlocks d
				INNER JOIN public.target t ON t.id = d.target_id
				WHERE %s
			`, countWhere)
		} else {
			countQuery = fmt.Sprintf(`
				SELECT COUNT(*)::bigint
				FROM deadlocks d
				INNER JOIN public.target t ON t.id = d.target_id
				WHERE %s
			`, countWhere)
		}
		_ = p.db.QueryRowContext(ctx, countQuery, countArgs...).Scan(&totalCount)
	}

	return domain.DeadlockListResult{
		Deadlocks:  results,
		TotalCount: totalCount,
		Page:       page,
		PageSize:   pageSize,
	}, nil
}

func (p *PostgresRepo) GetDeadlocksSummary(
	ctx context.Context,
	params domain.DeadlockListParams,
) (domain.DeadlocksSummary, error) {
	ctx, span := p.tracer.Start(ctx, "GetDeadlocksSummary")
	defer span.End()

	summary := domain.DeadlocksSummary{
		AvailableDatabases: []string{},
		Timeline:           []domain.DeadlockTimelineBucket{},
		TopVictimQueries:   []domain.DeadlockVictimQueryStat{},
	}

	// 1. Available databases (unfiltered by databases so dropdown always shows all databases in window).
	dbWhere, dbArgs := buildDeadlockWhere(params, false)
	dbQuery := fmt.Sprintf(`
		SELECT DISTINCT db
		FROM deadlocks d
		INNER JOIN public.target t ON t.id = d.target_id
		CROSS JOIN LATERAL unnest(d.databases) AS db
		WHERE %s AND db <> ''
		ORDER BY db ASC
	`, dbWhere)
	dbRows, err := p.db.QueryContext(ctx, dbQuery, dbArgs...)
	if err != nil {
		return summary, fmt.Errorf("deadlocks summary databases: %w", err)
	}
	for dbRows.Next() {
		var db string
		if err := dbRows.Scan(&db); err != nil {
			_ = dbRows.Close()
			return summary, fmt.Errorf("scan deadlock summary db: %w", err)
		}
		summary.AvailableDatabases = append(summary.AvailableDatabases, db)
	}
	if err := dbRows.Err(); err != nil {
		_ = dbRows.Close()
		return summary, fmt.Errorf("deadlocks summary db rows: %w", err)
	}
	_ = dbRows.Close()

	// 2. KPI aggregates (with all filters).
	where, args := buildDeadlockWhere(params, true)
	kpiQuery := fmt.Sprintf(`
		SELECT
			COUNT(*)::bigint,
			COUNT(DISTINCT COALESCE(NULLIF(d.fingerprint, ''), d.f_id::text))::bigint,
			COALESCE(MAX(d.max_wait_ms), 0)::bigint
		FROM deadlocks d
		INNER JOIN public.target t ON t.id = d.target_id
		WHERE %s
	`, where)
	if err := p.db.QueryRowContext(ctx, kpiQuery, args...).Scan(
		&summary.TotalCount,
		&summary.DistinctPatterns,
		&summary.MaxWaitMs,
	); err != nil {
		return summary, fmt.Errorf("deadlocks summary kpis: %w", err)
	}
	if summary.TotalCount == 0 {
		return summary, nil
	}

	// 3. Time-bucketed timeline counts by pattern.
	bucketSec := chooseDeadlockBucketSeconds(params.Start, params.End)
	tlArgs := make([]any, len(args)+1)
	copy(tlArgs, args)
	tlArgs[len(args)] = bucketSec
	bucketIdx := len(tlArgs)
	tlQuery := fmt.Sprintf(`
		SELECT
			to_timestamp(floor(extract(epoch from d.occurred_at) / $%d) * $%d) AT TIME ZONE 'UTC' AS bucket_ts,
			COALESCE(NULLIF(d.pattern, ''), 'generic_cycle') AS pattern,
			COUNT(*)::bigint AS cnt
		FROM deadlocks d
		INNER JOIN public.target t ON t.id = d.target_id
		WHERE %s
		GROUP BY 1, 2
		ORDER BY 1 ASC, 2 ASC
	`, bucketIdx, bucketIdx, where)
	tlRows, err := p.db.QueryContext(ctx, tlQuery, tlArgs...)
	if err != nil {
		return summary, fmt.Errorf("deadlocks summary timeline: %w", err)
	}
	for tlRows.Next() {
		var ts time.Time
		var pattern string
		var cnt int64
		if err := tlRows.Scan(&ts, &pattern, &cnt); err != nil {
			_ = tlRows.Close()
			return summary, fmt.Errorf("scan deadlock timeline bucket: %w", err)
		}
		summary.Timeline = append(summary.Timeline, domain.DeadlockTimelineBucket{
			Timestamp: ts.UTC(),
			Pattern:   pattern,
			Count:     cnt,
		})
	}
	if err := tlRows.Err(); err != nil {
		_ = tlRows.Close()
		return summary, fmt.Errorf("deadlocks summary timeline rows: %w", err)
	}
	_ = tlRows.Close()

	// 4. Top 5 most frequent deadlock victim query hashes across the entire filtered window.
	vqQuery := fmt.Sprintf(`
		WITH filtered AS (
			SELECT d.id, d.databases, d.query_hashes, d.victim_query_hashes
			FROM deadlocks d
			INNER JOIN public.target t ON t.id = d.target_id
			WHERE %s
		),
		victim_counts AS (
			SELECT
				qh,
				COUNT(*)::bigint AS victim_cnt,
				MIN(COALESCE(f.databases[1], '')) AS db
			FROM filtered f
			CROSS JOIN LATERAL unnest(f.victim_query_hashes) AS qh
			WHERE qh <> ''
			GROUP BY qh
		),
		total_counts AS (
			SELECT
				qh,
				COUNT(*)::bigint AS total_cnt
			FROM filtered f
			CROSS JOIN LATERAL unnest(f.query_hashes) AS qh
			WHERE qh <> ''
			GROUP BY qh
		)
		SELECT
			v.qh,
			v.db,
			v.victim_cnt,
			GREATEST(v.victim_cnt, COALESCE(tc.total_cnt, v.victim_cnt)) AS total_cnt
		FROM victim_counts v
		LEFT JOIN total_counts tc ON tc.qh = v.qh
		ORDER BY v.victim_cnt DESC, total_cnt DESC, v.qh ASC
		LIMIT 5
	`, where)
	vqRows, err := p.db.QueryContext(ctx, vqQuery, args...)
	if err != nil {
		return summary, fmt.Errorf("deadlocks summary top victim queries: %w", err)
	}
	for vqRows.Next() {
		var stat domain.DeadlockVictimQueryStat
		if err := vqRows.Scan(&stat.QueryHash, &stat.Database, &stat.VictimCount, &stat.TotalCount); err != nil {
			_ = vqRows.Close()
			return summary, fmt.Errorf("scan deadlock victim query stat: %w", err)
		}
		summary.TopVictimQueries = append(summary.TopVictimQueries, stat)
	}
	if err := vqRows.Err(); err != nil {
		_ = vqRows.Close()
		return summary, fmt.Errorf("deadlocks summary victim query rows: %w", err)
	}
	_ = vqRows.Close()

	return summary, nil
}

func (p *PostgresRepo) GetDeadlock(ctx context.Context, id string) (*common_domain.DeadlockReport, error) {
	ctx, span := p.tracer.Start(ctx, "GetDeadlock")
	defer span.End()

	parsedUUID, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return nil, custom_errors.NotFoundErr{Message: fmt.Sprintf("deadlock %s not found", id)}
	}

	const query = `
		SELECT
			d.f_id::text,
			t.host,
			d.occurred_at,
			d.xml_report,
			d.xml_hash,
			d.fingerprint,
			d.pattern,
			d.databases,
			d.victim_spid,
			d.max_wait_ms,
			d.process_count,
			d.resource_count,
			d.query_hashes,
			d.victim_query_hashes,
			d.frame_query_hashes::text
		FROM deadlocks d
		INNER JOIN public.target t ON t.id = d.target_id
		WHERE d.f_id = $1::uuid
		LIMIT 1
	`

	var (
		rowID         string
		srvHost       string
		occurredAt    time.Time
		xmlReport     string
		xmlHash       string
		fingerprint   string
		pattern       string
		dbs           pq.StringArray
		victimSPID    string
		maxWaitMs     int64
		processCount  int32
		resourceCount int32
		qHashes       pq.StringArray
		vHashes       pq.StringArray
		frameJSON     string
	)
	err = p.db.QueryRowContext(ctx, query, parsedUUID.String()).Scan(
		&rowID,
		&srvHost,
		&occurredAt,
		&xmlReport,
		&xmlHash,
		&fingerprint,
		&pattern,
		&dbs,
		&victimSPID,
		&maxWaitMs,
		&processCount,
		&resourceCount,
		&qHashes,
		&vHashes,
		&frameJSON,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, custom_errors.NotFoundErr{Message: fmt.Sprintf("deadlock %s not found", id)}
		}
		return nil, fmt.Errorf("getting deadlock %s: %w", id, err)
	}

	var frameMap map[string]string
	if frameJSON != "" && frameJSON != "{}" {
		_ = json.Unmarshal([]byte(frameJSON), &frameMap)
	}
	return &common_domain.DeadlockReport{
		ID:                rowID,
		Server:            common_domain.ServerMeta{Host: srvHost, Type: "mssql"},
		OccurredAt:        occurredAt.UTC(),
		XMLReport:         xmlReport,
		XMLHash:           xmlHash,
		Fingerprint:       fingerprint,
		Pattern:           pattern,
		Databases:         []string(dbs),
		VictimSPID:        victimSPID,
		MaxWaitMs:         maxWaitMs,
		ProcessCount:      processCount,
		ResourceCount:     resourceCount,
		QueryHashes:       []string(qHashes),
		VictimQueryHashes: []string(vHashes),
		FrameQueryHashes:  frameMap,
	}, nil
}
