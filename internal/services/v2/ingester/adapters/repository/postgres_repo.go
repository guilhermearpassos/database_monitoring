package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain/converters"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/ingester/domain"
	dbmv1 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/v1"
)

// PostgresRepo persists v2 ingester data into the existing v1 tables.
// It reuses tables: target, snapshot, query_samples.
// Notes:
//  - target is keyed by host and a fixed type_id (1) for now
//  - snapshot is keyed by external id in column f_id
//  - query_samples stores various denormalized fields plus the original proto bytes in data
//    to keep full fidelity for downstream consumers
//
// Idempotency: SessionStore deduplicates per (snapshot_id, seq). We still structure operations
// to be safe for retries (e.g., EnsureSnapshot upserts by f_id).
//
// This adapter purposely depends only on v2 domain + v1 proto types.
// It does not reuse the v1 collector repository code to keep coupling minimal.

type PostgresRepo struct {
	db     *sqlx.DB
	tracer trace.Tracer
}

func NewPostgresRepo(db *sqlx.DB) *PostgresRepo {
	return &PostgresRepo{
		db:     db,
		tracer: otel.Tracer("ingesterRepo"),
	}
}

var _ domain.SnapshotRepository = (*PostgresRepo)(nil)

func (p *PostgresRepo) EnsureSnapshot(ctx context.Context, header domain.SnapshotHeader) (err error) {
	ctx, span := p.tracer.Start(ctx, "EnsureSnapshot")
	defer span.End()
	tx, err := p.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
			return
		}
		err = tx.Commit()
	}()

	// Upsert/ensure target
	tid, err := p.getOrCreateTargetID(ctx, tx, header.ServerHost)
	if err != nil {
		return fmt.Errorf("getOrCreateTargetID: %w", err)
	}

	// Insert snapshot if missing by f_id
	//language=SQL
	qIns := `
		INSERT INTO snapshot (f_id, snap_time, target_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (f_id) DO NOTHING
	`
	_, err = tx.ExecContext(ctx, qIns, header.SnapshotID, time.Unix(header.TimestampUnix, 0).In(time.UTC), tid)
	if err != nil {
		return fmt.Errorf("insert snapshot: %w", err)
	}
	return nil
}

func (p *PostgresRepo) SaveSamples(ctx context.Context, snapshotID string, seq uint32, samples []*dbmv1.QuerySample) (err error) {
	ctx, span := p.tracer.Start(ctx, "SaveSamples")
	defer span.End()
	span.SetAttributes(attribute.Int("samples_count", len(samples)))
	if len(samples) == 0 {
		return nil
	}
	tx, err := p.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
			return
		}
		err = tx.Commit()
	}()

	// Resolve snapshot PK
	var snapPK int
	row := tx.QueryRowContext(ctx, "select id from snapshot where f_id = $1", snapshotID)
	if row == nil {
		return fmt.Errorf("query snapshot row nil")
	}
	if err = row.Scan(&snapPK); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("unknown snapshot id %s", snapshotID)
		}
		return fmt.Errorf("scan snapshot id: %w", err)
	}

	// COPY INTO query_samples mirroring v1 columns
	stmt, err := tx.PrepareContext(ctx, pq.CopyIn(
		"query_samples",
		"f_id", "snap_id", "sql_handle",
		"blocked", "blocker", "plan_handle", "data", "wait_event", "wait_time",
		"sid", "connection_id", "transaction_id", "block_ms", "block_count", "query_hash", "trace_id",
	))
	if err != nil {
		return fmt.Errorf("prepare COPY: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	for _, s := range samples {
		var protoBytes []byte
		protoBytes, err = s.MarshalVT()
		if err != nil {
			return fmt.Errorf("marshal proto: %w", err)
		}
		// Defensive nil checks across nested optional messages
		var waitType string
		var waitTime int64
		if s.GetWaitInfo() != nil {
			waitType = s.GetWaitInfo().GetWaitType()
			waitTime = s.GetWaitInfo().GetWaitTime()
		}
		var sid, connID string
		if s.GetSession() != nil {
			sid = s.GetSession().GetSessionId()
			connID = s.GetSession().GetConnectionId()
		}
		var txID string
		if s.GetCommand() != nil {
			txID = s.GetCommand().GetTransactionId()
		}
		blockCount := 0
		if s.GetBlockInfo() != nil {
			blockCount = len(s.GetBlockInfo().GetBlockedSessions())
		}

		traceId := s.GetContext().GetTraceId()
		_, err = stmt.ExecContext(ctx,
			s.GetId(),         // f_id (row external id)
			snapPK,            // snap_id (FK)
			s.GetSqlHandle(),  // sql_handle
			s.GetBlocked(),    // blocked
			s.GetBlocker(),    // blocker
			s.GetPlanHandle(), // plan_handle
			protoBytes,        // data (protobuf)
			waitType,          // wait_event
			waitTime,          // wait_time
			sid,               // sid
			connID,            // connection_id
			txID,              // transaction_id
			-1,                // block_ms (not tracked in v2; keep -1 like v1)
			blockCount,        // block_count
			s.GetQueryHash(),  // query_hash
			traceId,
		)
		if err != nil {
			return fmt.Errorf("copy exec: %w", err)
		}
	}
	_, err = stmt.ExecContext(ctx)
	if err != nil {
		return fmt.Errorf("copy complete: %w", err)
	}
	if err = stmt.Close(); err != nil {
		return fmt.Errorf("copy close: %w", err)
	}
	return nil
}

func (p *PostgresRepo) FinalizeSnapshot(ctx context.Context, _ string) error {
	// v1 schema has no finalize marker; nothing to do for now.
	return nil
}

// getOrCreateTargetID resolves a target row id by host and a fixed type (1), creating if missing.
func (p *PostgresRepo) getOrCreateTargetID(ctx context.Context, tx *sqlx.Tx, host string) (int, error) {
	id, err := p.getTargetID(ctx, tx, host)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	// create (safe under concurrent inserts when UNIQUE (host, type_id) exists)
	//language=SQL
	qIns := `insert into target (host, type_id, agent_version) values ($1, $2, $3) on conflict (host, type_id) do nothing`
	if _, err = tx.ExecContext(ctx, qIns, host, 1, "-"); err != nil {
		return 0, fmt.Errorf("insert target: %w", err)
	}
	return p.getTargetID(ctx, tx, host)
}

func (p *PostgresRepo) getTargetID(ctx context.Context, tx sqlx.QueryerContext, host string) (int, error) {
	//language=SQL
	q := `select id from target where host = $1 and type_id = 1`
	row := tx.QueryRowxContext(ctx, q, host)
	if row == nil {
		return 0, fmt.Errorf("nil row")
	}
	var id int
	err := row.Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, nil
}

func (p *PostgresRepo) SaveExecutionPlans(ctx context.Context, executionPlans []*common_domain.ExecutionPlan) (err error) {
	ctx, span := p.tracer.Start(ctx, "StoreExecutionPlans")
	defer span.End()
	span.SetAttributes(attribute.Int("num_samples", len(executionPlans)))
	q := `insert into query_plans (plan_handle, plan_xml, target_id, query_plan_hash) VALUES `
	if len(executionPlans) == 0 {
		return nil
	}

	tx, err := p.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("transaction begin: %w", err)
	}
	defer func() {
		if err != nil {
			err2 := tx.Rollback()
			if err2 != nil {
				err = errors.Join(err, err2)
			}
			return
		}
		err2 := tx.Commit()
		if err2 != nil {
			err = errors.Join(err, err2)
			return
		}
	}()
	targetIDs := make(map[string]int)
	getTarget := func(host string) (int, error) {
		if tid, ok := targetIDs[host]; ok {
			return tid, nil
		}
		tid, err := p.getOrCreateTargetID(ctx, tx, host)
		if err != nil {
			return 0, err
		}
		targetIDs[host] = tid
		return tid, nil
	}

	chunks := slices.Chunk(executionPlans, 300)
	for chunk := range chunks {
		n := 1
		currentQuery := q
		args := make([]interface{}, 0, len(chunk)*4)
		for _, data := range chunk {
			var targetID int
			targetID, err = getTarget(data.Server.Host)
			if err != nil {
				return fmt.Errorf("get target id: %w", err)
			}
			currentQuery = currentQuery + fmt.Sprintf(" ($%d, $%d, $%d, $%d),", n, n+1, n+2, n+3)

			encodedHandle := data.PlanHandle
			planHash := common_domain.ExtractPlanHashFromXML(data.XmlData)
			args = append(args, encodedHandle, data.XmlData, targetID, planHash)
			n += 4
		}
		currentQuery = currentQuery[:len(currentQuery)-1] + " ON CONFLICT (target_id, plan_handle) DO NOTHING"
		_, err = tx.ExecContext(ctx, currentQuery, args...)
		if err != nil {
			return fmt.Errorf("exec query: %w", err)
		}
	}
	return nil
}

func (p *PostgresRepo) GetMissingPlans(ctx context.Context, server common_domain.ServerMeta, start time.Time, end time.Time) ([]string, error) {
	ctx, span := p.tracer.Start(ctx, "GetMissingPlans")
	defer span.End()
	targetId, err := p.getTargetID(ctx, p.db, server.Host)
	if err != nil {
		return nil, fmt.Errorf("missing plans target id: %w", err)
	}
	q := `select plan_handle from (
	select qs.plan_handle
	from query_samples qs
	inner join snapshot s on qs.snap_id = s.id
	left join query_plans qp on qp.plan_handle = qs.plan_handle and qp.target_id = s.target_id
	where qp.plan_handle is null
	  and qs.plan_handle is not null
	  and qs.plan_handle <> ''
	  and qs.plan_handle <> 'AA=='
	  and s.target_id = $1
	  and s.snap_time between $2 and $3
	union all
	select qss.plan_handle
	from query_stat_sample qss
	inner join query_stat_snapshot qsnap on qss.snap_id = qsnap.id
	left join query_plans qp on qp.plan_handle = qss.plan_handle and qp.target_id = qsnap.target_id
	where qp.plan_handle is null
	  and qss.plan_handle is not null
	  and qss.plan_handle <> ''
	  and qss.plan_handle <> 'AA=='
	  and qsnap.target_id = $1
	  and qsnap.collected_at between $2 and $3
) missing
group by plan_handle`

	rows, err := p.db.QueryContext(ctx, q, targetId, start, end)
	if err != nil {
		return nil, fmt.Errorf("missing plans query: %w", err)
	}
	defer func(rows *sql.Rows) {
		_ = rows.Close()
	}(rows)
	missingPlans := make([]string, 0)
	for rows.Next() {
		var handle string
		if err := rows.Scan(&handle); err != nil {
			return nil, fmt.Errorf("missing plans scan row: %w", err)
		}
		missingPlans = append(missingPlans, handle)
	}
	if err := rows.Err(); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("missing plans rows: %w", err)
	}
	span.SetAttributes(attribute.Int("missing_plans_count", len(missingPlans)))
	return missingPlans, nil
}

func (p *PostgresRepo) StoreQueryMetrics(ctx context.Context, metrics []*common_domain.QueryMetric, serverMeta common_domain.ServerMeta, timestamp time.Time) (err error) {
	ctx, span := p.tracer.Start(ctx, "StoreQueryMetrics")
	defer span.End()
	tx, err := p.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("start transaction: %w", err)
	}
	defer func() {
		if err != nil {
			err2 := tx.Rollback()
			if err2 != nil {
				err = errors.Join(err, err2)
			}
			return
		}
		err2 := tx.Commit()
		if err2 != nil {
			err = errors.Join(err, err2)
			return
		}
	}()
	var snapId int
	snapId, err = p.insertQueryStatSnapshot(ctx, tx, serverMeta, timestamp)
	if err != nil {
		return fmt.Errorf("insert snapshot: %w", err)
	}
	err = p.bulkInsertQueryStatSamples(ctx, tx, metrics, snapId)
	if err != nil {
		return fmt.Errorf("bulk insert stat samples: %w", err)
	}
	return nil
}
func (p *PostgresRepo) PurgeQueryMetrics(ctx context.Context, start time.Time, end time.Time, batchSize int) error {
	ctx, span := p.tracer.Start(ctx, "PurgeQueryMetrics")
	defer span.End()
	// language=SQL
	query := `
with rows_to_delete as (
    select qss.CTID from query_stat_sample qss
inner join query_stat_snapshot qsnap on qss.snap_id = qsnap.id
where collected_at between  $1 and $2
limit $3
)
delete from query_stat_sample using rows_to_delete where query_stat_sample.CTID = rows_to_delete.CTID`
	rowsAffected := int64(1)
	for rowsAffected > 0 {
		r, err := p.db.ExecContext(ctx, query, start, end, batchSize)
		if err != nil {
			return fmt.Errorf("purgeQueryMetrics: %w", err)
		}
		rowsAffected, err = r.RowsAffected()
		if err != nil {
			return fmt.Errorf("purgeQueryMetrics rows affected: %w", err)
		}
	}
	// language=SQL
	querySnap := `
with rows_to_delete as (
    select CTID from query_stat_snapshot 
where collected_at between  $1 and $2
limit $3
)
delete from query_stat_snapshot using rows_to_delete where query_stat_snapshot.CTID = rows_to_delete.CTID`
	rowsAffected = int64(1)
	for rowsAffected > 0 {
		r, err := p.db.ExecContext(ctx, querySnap, start, end, batchSize)
		if err != nil {
			return fmt.Errorf("purgeQueryMetrics: %w", err)
		}
		rowsAffected, err = r.RowsAffected()
		if err != nil {
			return fmt.Errorf("purgeQueryMetrics snap rows affected: %w", err)
		}
	}
	return nil
}
func (p *PostgresRepo) PurgeAllQueryMetrics(ctx context.Context) error {
	ctx, span := p.tracer.Start(ctx, "PurgeAllQueryMetrics")
	defer span.End()
	// language=SQL
	query := `
truncate table query_stat_snapshot cascade`
	r, err := p.db.ExecContext(ctx, query)
	if err != nil {
		return fmt.Errorf("purgeQueryMetrics: %w", err)
	}
	rowsAffected, _ := r.RowsAffected()
	span.SetAttributes(attribute.Int64("rows_affected", rowsAffected))
	return nil
}

// insertQueryStatSnapshot inserts a single query stat snapshot and returns the generated ID
func (p *PostgresRepo) insertQueryStatSnapshot(ctx context.Context, tx *sqlx.Tx, meta common_domain.ServerMeta, collectedAt time.Time) (int, error) {
	ctx, span := p.tracer.Start(ctx, "insertQueryStatSnapshot")
	defer span.End()
	query := `
		INSERT INTO query_stat_snapshot (f_id, target_id, collected_at)
		VALUES ($1, $2, $3)
		RETURNING id
	`

	var id int
	newUuid, err := uuid.NewUUID()
	if err != nil {
		return 0, fmt.Errorf("insertQueryStatSnapshot uuid: %w", err)
	}

	targetId, err := p.getOrCreateTargetID(ctx, tx, meta.Host)
	if err != nil {
		return 0, fmt.Errorf("get target id: %w", err)
	}
	err = tx.QueryRowxContext(ctx, query, newUuid, targetId, collectedAt).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insertQueryStatSnapshot scan: %w", err)
	}

	return id, nil
}

// bulkInsertQueryStatSamples performs bulk insert of query stat samples using PostgreSQL COPY
func (p *PostgresRepo) bulkInsertQueryStatSamples(ctx context.Context, tx *sqlx.Tx, samples []*common_domain.QueryMetric, snapId int) error {
	ctx, span := p.tracer.Start(ctx, "bulkInsertQueryStatSamples")
	defer span.End()
	// Prepare the COPY statement
	stmt, err := tx.PrepareContext(ctx, pq.CopyIn("query_stat_sample", "snap_id", "sql_handle", "data", "plan_handle", "query_plan_hash"))
	if err != nil {
		return fmt.Errorf("failed to prepare COPY statement: %w", err)
	}
	defer func(stmt *sql.Stmt) {
		_ = stmt.Close()
	}(stmt)

	// Execute COPY for each sample
	for _, sample := range samples {
		sample.QueryPlanHash = common_domain.NormalizePlanHash(sample.QueryPlanHash)

		proto, err2 := converters.QueryMetricToProto(sample)
		if err2 != nil {
			return fmt.Errorf("convert to proto: %w", err2)
		}
		var protoBytes []byte
		protoBytes, err = proto.MarshalVT()
		if err != nil {
			return fmt.Errorf("marshal proto: %w", err)
		}

		_, err = stmt.ExecContext(ctx, snapId, sample.QueryHash, protoBytes, sample.PlanHandle, sample.QueryPlanHash)
		if err != nil {
			return fmt.Errorf("failed to execute COPY for sample: %w", err)
		}
	}

	// Execute the final COPY command
	_, err = stmt.ExecContext(ctx)
	if err != nil {
		return fmt.Errorf("failed to complete COPY operation: %w", err)
	}
	if err = stmt.Close(); err != nil {
		return fmt.Errorf("failed to close COPY statement: %w", err)
	}

	return nil
}

func (p *PostgresRepo) GetUnanalizedPlans(ctx context.Context, size int) ([]*common_domain.ExecutionPlan, error) {
	ctx, span := p.tracer.Start(ctx, "GetUnanalizedPlans")
	defer span.End()
	q := fmt.Sprintf(`select  plan_handle, plan_xml, target_id, t.host
from query_plans qs
	inner join target t on qs.target_id = t.id where analyzed = false limit %d`, size)
	rows, err := p.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()
	var plans []*common_domain.ExecutionPlan
	for rows.Next() {
		var planHandle string
		var planXML string
		var targetID string
		var tHost string
		err = rows.Scan(&planHandle, &planXML, &targetID, &tHost)
		if err != nil {
			return nil, fmt.Errorf("scan row: %w", err)
		}
		plan := &common_domain.ExecutionPlan{
			PlanHandle: planHandle,
			Server: common_domain.ServerMeta{
				Host: tHost,
				Type: "mssql",
			},
			XmlData: planXML,
		}
		plans = append(plans, plan)
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("rows: %w", err)
	}
	span.SetAttributes(attribute.Int("plan_count", len(plans)))
	return plans, nil
}

func (p *PostgresRepo) SetPlanAnalisysBatch(ctx context.Context, results []domain.PlanAnalisysBatchResult) error {
	ctx, span := p.tracer.Start(ctx, "SetPlanAnalisysBatch")
	defer span.End()
	if len(results) == 0 {
		return nil
	}

	tx, err := p.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Create temporary table
	_, err = tx.ExecContext(ctx, `
		CREATE TEMPORARY TABLE temp_plan_analysis (
			plan_handle TEXT,
			missing_indexes INT,
			implicit_conversions INT,
			large_table_scans INT,
			has_problems BOOLEAN
		) ON COMMIT DROP
	`)
	if err != nil {
		return fmt.Errorf("create temporary table: %w", err)
	}

	// Use COPY to populate temporary table
	stmt, err := tx.PrepareContext(ctx, pq.CopyIn("temp_plan_analysis", "plan_handle", "missing_indexes", "implicit_conversions", "large_table_scans", "has_problems"))
	if err != nil {
		return fmt.Errorf("prepare copy: %w", err)
	}

	for _, res := range results {
		_, err = stmt.ExecContext(ctx, res.PlanHandle, res.Results.MissingIndexes, res.Results.ImplicitConversions, res.Results.LargeTableScans, res.Results.HasProblems())
		if err != nil {
			_ = stmt.Close()
			return fmt.Errorf("exec copy: %w", err)
		}
	}

	_, err = stmt.ExecContext(ctx)
	if err != nil {
		_ = stmt.Close()
		return fmt.Errorf("finalize copy: %w", err)
	}
	if err = stmt.Close(); err != nil {
		return fmt.Errorf("close copy stmt: %w", err)
	}

	// Batch update from temporary table
	_, err = tx.ExecContext(ctx, `
		UPDATE query_plans
		SET 
			analyzed = true,
			missing_indexes = t.missing_indexes,
			implicit_conversions = t.implicit_conversions,
			large_table_scans = t.large_table_scans,
			has_problems = t.has_problems
		FROM temp_plan_analysis t
		WHERE query_plans.plan_handle = t.plan_handle AND query_plans.analyzed = false
	`)
	if err != nil {
		return fmt.Errorf("batch update: %w", err)
	}

	return tx.Commit()
}

func (p *PostgresRepo) PurgeSnapshots(ctx context.Context, start time.Time, end time.Time, size int) error {
	ctx, span := p.tracer.Start(ctx, "PurgeSnapshots")
	defer span.End()
	q := `with rows_to_delete as (
    select CTID from snapshot
where snap_time between  $1 and $2
limit $3
)
delete from snapshot using rows_to_delete where snapshot.CTID = rows_to_delete.CTID`
	rowsAffected := int64(1)
	for rowsAffected > 0 {
		r, err := p.db.ExecContext(ctx, q, start, end, size)
		if err != nil {
			return fmt.Errorf("purgeSnapshots: %w", err)
		}
		rowsAffected, err = r.RowsAffected()
		if err != nil {
			return fmt.Errorf("purgeSnapshots rows affected: %w", err)
		}
	}
	return nil
}

func (p *PostgresRepo) PurgeAllSnapshots(ctx context.Context) error {
	ctx, span := p.tracer.Start(ctx, "PurgeAllSnapshots")
	defer span.End()
	// language=SQL
	query := `
truncate table snapshot cascade`
	r, err := p.db.ExecContext(ctx, query)
	if err != nil {
		return fmt.Errorf("purgeSnapshots: %w", err)
	}
	rowsAffected, _ := r.RowsAffected()
	span.SetAttributes(attribute.Int64("rows_affected", rowsAffected))
	return nil
}

func (p *PostgresRepo) PurgeUnboundedPlans(ctx context.Context, batchSize int) error {
	ctx, span := p.tracer.Start(ctx, "PurgeUnboundedPlans")
	defer span.End()
	if batchSize <= 0 {
		batchSize = 1000
	}
	q := `
with rows_to_delete as (
    select qp.CTID
    from query_plans qp
    where not exists (
        select 1
        from query_samples qs
        inner join snapshot s on s.id = qs.snap_id
        where qs.plan_handle = qp.plan_handle
          and s.target_id = qp.target_id
    )
      and not exists (
        select 1
        from query_stat_sample qss
        inner join query_stat_snapshot qsnap on qsnap.id = qss.snap_id
        where qss.plan_handle = qp.plan_handle
          and qsnap.target_id = qp.target_id
    )
    limit $1
)
delete from query_plans using rows_to_delete where query_plans.CTID = rows_to_delete.CTID`
	rowsAffected := int64(1)
	for rowsAffected > 0 {
		r, err := p.db.ExecContext(ctx, q, batchSize)
		if err != nil {
			return fmt.Errorf("purgeUnboundedPlans: %w", err)
		}
		rowsAffected, err = r.RowsAffected()
		if err != nil {
			return fmt.Errorf("purgeUnboundedPlans rows affected: %w", err)
		}
	}
	return nil
}
