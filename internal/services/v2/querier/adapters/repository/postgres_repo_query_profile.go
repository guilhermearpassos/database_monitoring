package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain/converters"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/domain"
	dbmv1 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/v1"
	"github.com/lib/pq"
	"go.opentelemetry.io/otel/attribute"
	"google.golang.org/protobuf/proto"
)

var _ domain.QueryProfileRepository = (*PostgresRepo)(nil)

func (p *PostgresRepo) ListQueryPlans(
	ctx context.Context,
	start time.Time,
	end time.Time,
	serverID string,
	queryHash string,
) ([]domain.QueryPlanSummary, error) {
	ctx, span := p.tracer.Start(ctx, "ListQueryPlans")
	defer span.End()

	targetID, err := p.getTargetID(ctx, p.db, serverID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return []domain.QueryPlanSummary{}, nil
		}
		return nil, fmt.Errorf("list query plans target id: %w", err)
	}

	// Keyed by planHandle when present, otherwise by "shape:" + queryPlanHash (or "legacy").
	byKey := make(map[string]*domain.QueryPlanSummary)
	ensureSummary := func(planHandle, planHash string) *domain.QueryPlanSummary {
		key := planHandle
		if key == "" {
			if planHash != "" {
				key = "shape:" + planHash
			} else {
				key = "legacy"
			}
		}
		s, ok := byKey[key]
		if !ok {
			s = &domain.QueryPlanSummary{
				PlanHandle:    planHandle,
				QueryPlanHash: planHash,
			}
			byKey[key] = s
		}
		if s.QueryPlanHash == "" && planHash != "" {
			s.QueryPlanHash = planHash
		}
		return s
	}

	// 1. Aggregate per-plan execution metrics from query_stat_sample (reuses indexed query)
	metricRows, err := p.GetQueryMetricsSlice(ctx, start, end, serverID, queryHash)
	if err != nil {
		return nil, fmt.Errorf("list query plans metrics: %w", err)
	}
	for _, m := range metricRows {
		if m == nil {
			continue
		}
		s := ensureSummary(m.PlanHandle, m.QueryPlanHash)
		ts := m.CollectionTime
		if !ts.IsZero() {
			if s.FirstSeen.IsZero() || ts.Before(s.FirstSeen) {
				s.FirstSeen = ts
			}
			if s.LastSeen.IsZero() || ts.After(s.LastSeen) {
				s.LastSeen = ts
			}
		}
		s.ExecutionCount += m.Counters["executionCount"]
		s.TotalWorkerTime += m.Counters["totalWorkerTime"]
		s.TotalElapsedTime += m.Counters["totalElapsedTime"]
		s.TotalLogicalReads += m.Counters["totalLogicalReads"]
		s.TotalSpills += m.Counters["totalSpills"]
		s.TotalGrantKb += m.Counters["totalGrantKb"]
		s.TotalUsedGrantKb += m.Counters["totalUsedGrantKb"]
		s.TotalDop += m.Counters["totalDop"]
	}

	// 2. Merge plan handles observed in active query_samples (fast SQL aggregate)
	qSamples := `
		SELECT qs.plan_handle, COUNT(*), MIN(s.snap_time), MAX(s.snap_time)
		FROM query_samples qs
		INNER JOIN snapshot s ON qs.snap_id = s.id
		WHERE s.target_id = $1
		  AND qs.query_hash = $2
		  AND s.snap_time BETWEEN $3 AND $4
		  AND qs.plan_handle IS NOT NULL
		  AND qs.plan_handle <> ''
		  AND qs.plan_handle <> 'AA=='
		GROUP BY qs.plan_handle
	`
	rows, err := p.db.QueryContext(ctx, qSamples, targetID, queryHash, start, end)
	if err != nil {
		return nil, fmt.Errorf("list query plans from samples: %w", err)
	}
	for rows.Next() {
		var handle string
		var cnt int64
		var minT, maxT time.Time
		if scanErr := rows.Scan(&handle, &cnt, &minT, &maxT); scanErr != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan sample plan summary: %w", scanErr)
		}
		s := ensureSummary(handle, "")
		s.SampleCount += cnt
		if s.FirstSeen.IsZero() || minT.Before(s.FirstSeen) {
			s.FirstSeen = minT
		}
		if s.LastSeen.IsZero() || maxT.After(s.LastSeen) {
			s.LastSeen = maxT
		}
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return nil, fmt.Errorf("sample plan summary rows: %w", rowsErr)
	}

	// 3. Batch-fetch lightweight query_plans metadata (NO plan_xml loaded on populated rows).
	// For pre-migration rows where query_plan_hash is NULL/empty and the handle has no hash
	// from query_stat_sample, fall back to extracting QueryPlanHash from plan_xml in SQL.
	handles := make([]string, 0, len(byKey))
	missingHashHandles := make([]string, 0)
	for _, s := range byKey {
		if s.PlanHandle != "" {
			handles = append(handles, s.PlanHandle)
			if s.QueryPlanHash == "" {
				missingHashHandles = append(missingHashHandles, s.PlanHandle)
			}
		}
	}
	if len(handles) > 0 {
		qMeta := `
			SELECT plan_handle,
			       (plan_xml IS NOT NULL AND plan_xml <> '') AS has_xml,
			       analyzed,
			       COALESCE(missing_indexes, 0),
			       COALESCE(implicit_conversions, 0),
			       COALESCE(large_table_scans, 0),
			       COALESCE(has_problems, false),
			       COALESCE(
			           NULLIF(query_plan_hash, ''),
			           CASE
			               WHEN plan_handle = ANY($3) AND plan_xml IS NOT NULL AND plan_xml <> '' THEN
			                   substring(plan_xml FROM '(?i)QueryPlanHash="(0x[0-9A-Fa-f]+)"')
			           END,
			           ''
			       ) AS query_plan_hash
			FROM query_plans
			WHERE target_id = $1
			  AND plan_handle = ANY($2)
		`
		mRows, mErr := p.db.QueryContext(ctx, qMeta, targetID, pq.Array(handles), pq.Array(missingHashHandles))
		if mErr != nil {
			return nil, fmt.Errorf("list query plans metadata: %w", mErr)
		}
		for mRows.Next() {
			var (
				handle      string
				hasXML      bool
				analyzed    bool
				missingIdx  int32
				implConv    int32
				largeScan   int32
				hasProblems bool
				planHash    string
			)
			if scanErr := mRows.Scan(&handle, &hasXML, &analyzed, &missingIdx, &implConv, &largeScan, &hasProblems, &planHash); scanErr != nil {
				_ = mRows.Close()
				return nil, fmt.Errorf("scan query plan metadata: %w", scanErr)
			}
			if s, ok := byKey[handle]; ok {
				s.HasXML = hasXML
				s.Analyzed = analyzed
				s.MissingIndexes = missingIdx
				s.ImplicitConversions = implConv
				s.LargeTableScans = largeScan
				s.HasProblems = hasProblems
				if s.QueryPlanHash == "" && planHash != "" {
					s.QueryPlanHash = common_domain.NormalizePlanHash(planHash)
				}
			}
		}
		mRowsErr := mRows.Err()
		_ = mRows.Close()
		if mRowsErr != nil {
			return nil, fmt.Errorf("query plan metadata rows: %w", mRowsErr)
		}
	}

	out := make([]domain.QueryPlanSummary, 0, len(byKey))
	for _, s := range byKey {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TotalWorkerTime != out[j].TotalWorkerTime {
			return out[i].TotalWorkerTime > out[j].TotalWorkerTime
		}
		if out[i].SampleCount != out[j].SampleCount {
			return out[i].SampleCount > out[j].SampleCount
		}
		return out[i].LastSeen.After(out[j].LastSeen)
	})
	span.SetAttributes(attribute.Int("plans_count", len(out)))
	return out, nil
}

func (p *PostgresRepo) ListQuerySamplesByHash(
	ctx context.Context,
	start time.Time,
	end time.Time,
	serverID string,
	queryHash string,
	planHandle string,
	limit int,
) (domain.QuerySamplesByHashResult, error) {
	ctx, span := p.tracer.Start(ctx, "ListQuerySamplesByHash")
	defer span.End()

	if limit <= 0 {
		limit = 100
	}
	if limit > 200 {
		limit = 200
	}
	const maxScanRows = 2000

	targetID, err := p.getTargetID(ctx, p.db, serverID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.QuerySamplesByHashResult{}, nil
		}
		return domain.QuerySamplesByHashResult{}, fmt.Errorf("list query samples target id: %w", err)
	}

	args := []any{targetID, queryHash, start, end}
	q := `
		SELECT s.f_id, s.snap_time, qs.f_id, qs.plan_handle, qs.wait_event, qs.wait_time, qs.data
		FROM query_samples qs
		INNER JOIN snapshot s ON qs.snap_id = s.id
		WHERE s.target_id = $1
		  AND qs.query_hash = $2
		  AND s.snap_time BETWEEN $3 AND $4
	`
	if strings.TrimSpace(planHandle) != "" {
		q += ` AND qs.plan_handle = $5`
		args = append(args, strings.TrimSpace(planHandle))
	}
	q += fmt.Sprintf(` ORDER BY s.snap_time DESC LIMIT %d`, maxScanRows)

	rows, err := p.db.QueryContext(ctx, q, args...)
	if err != nil {
		return domain.QuerySamplesByHashResult{}, fmt.Errorf("list query samples by hash: %w", err)
	}
	defer func() { _ = rows.Close() }()

	samples := make([]*common_domain.QuerySample, 0, min(limit, 64))
	waitMap := make(map[string]*domain.QueryWaitEventStat)
	type callerAgg struct {
		stat    domain.QueryCallerStat
		handles map[string]struct{}
	}
	callerMap := make(map[string]*callerAgg)
	var totalSamples int64

	for rows.Next() {
		var (
			snapFID    string
			snapTime   time.Time
			sampleFID  string
			pHandle    sql.NullString
			waitEvent  sql.NullString
			waitTimeMs sql.NullInt64
			data       []byte
		)
		if scanErr := rows.Scan(&snapFID, &snapTime, &sampleFID, &pHandle, &waitEvent, &waitTimeMs, &data); scanErr != nil {
			return domain.QuerySamplesByHashResult{}, fmt.Errorf("scan query sample by hash: %w", scanErr)
		}
		totalSamples++

		protoSample := dbmv1.QuerySample{}
		if unmarshalErr := proto.Unmarshal(data, &protoSample); unmarshalErr != nil {
			return domain.QuerySamplesByHashResult{}, fmt.Errorf("unmarshal query sample: %w", unmarshalErr)
		}
		protoSample.Id = sampleFID
		ds := converters.SampleToDomain(&protoSample)
		if ds.Snapshot.ID == "" {
			ds.Snapshot.ID = snapFID
		}
		if ds.Snapshot.Timestamp.IsZero() {
			ds.Snapshot.Timestamp = snapTime
		}
		if ds.PlanHandle == "" && pHandle.Valid {
			ds.PlanHandle = pHandle.String
		}

		// Aggregate wait events
		wt := strings.TrimSpace(waitEvent.String)
		if wt == "" && ds.Wait.WaitType != nil {
			wt = strings.TrimSpace(*ds.Wait.WaitType)
		}
		if wt == "" {
			wt = "RUNNING / CPU"
		}
		ws, ok := waitMap[wt]
		if !ok {
			ws = &domain.QueryWaitEventStat{WaitType: wt}
			waitMap[wt] = ws
		}
		ws.SampleCount++
		if waitTimeMs.Valid && waitTimeMs.Int64 > 0 {
			ws.TotalWaitMs += waitTimeMs.Int64
		}

		// Aggregate callers
		prog := strings.TrimSpace(ds.Session.ProgramName)
		if prog == "" {
			prog = "(unknown)"
		}
		login := strings.TrimSpace(ds.Session.LoginName)
		host := strings.TrimSpace(ds.Session.HostName)
		dbName := strings.TrimSpace(ds.Database.DatabaseName)
		cKey := prog + "\x00" + login + "\x00" + host + "\x00" + dbName
		ca, ok := callerMap[cKey]
		if !ok {
			ca = &callerAgg{
				stat: domain.QueryCallerStat{
					ProgramName:  prog,
					LoginName:    login,
					HostName:     host,
					DatabaseName: dbName,
				},
				handles: make(map[string]struct{}),
			}
			callerMap[cKey] = ca
		}
		ca.stat.SampleCount++
		ca.stat.TotalElapsedMs += ds.TimeElapsedMs
		if ds.PlanHandle != "" {
			ca.handles[ds.PlanHandle] = struct{}{}
		}

		if len(samples) < limit {
			samples = append(samples, ds)
		}
	}
	if err := rows.Err(); err != nil {
		return domain.QuerySamplesByHashResult{}, fmt.Errorf("query samples by hash rows: %w", err)
	}

	waitEvents := make([]domain.QueryWaitEventStat, 0, len(waitMap))
	for _, ws := range waitMap {
		waitEvents = append(waitEvents, *ws)
	}
	sort.Slice(waitEvents, func(i, j int) bool {
		if waitEvents[i].SampleCount != waitEvents[j].SampleCount {
			return waitEvents[i].SampleCount > waitEvents[j].SampleCount
		}
		return waitEvents[i].TotalWaitMs > waitEvents[j].TotalWaitMs
	})

	callers := make([]domain.QueryCallerStat, 0, len(callerMap))
	for _, ca := range callerMap {
		handles := make([]string, 0, len(ca.handles))
		for h := range ca.handles {
			handles = append(handles, h)
		}
		slices.Sort(handles)
		ca.stat.PlanHandles = handles
		callers = append(callers, ca.stat)
	}
	sort.Slice(callers, func(i, j int) bool {
		return callers[i].SampleCount > callers[j].SampleCount
	})

	span.SetAttributes(
		attribute.Int64("total_samples", totalSamples),
		attribute.Int("returned_samples", len(samples)),
		attribute.Int("wait_event_types", len(waitEvents)),
		attribute.Int("callers_count", len(callers)),
	)
	return domain.QuerySamplesByHashResult{
		Samples:      samples,
		WaitEvents:   waitEvents,
		Callers:      callers,
		TotalSamples: totalSamples,
	}, nil
}
