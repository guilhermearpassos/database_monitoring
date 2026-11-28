package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/common/custom_errors"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain/converters"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/ingester/ports/tasks/parsers"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/domain"
	dbmv1 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/v1"
	"github.com/jmoiron/sqlx"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/exp/maps"
	"google.golang.org/protobuf/proto"
)

type PostgresRepo struct {
	db     *sqlx.DB
	tracer trace.Tracer
}

func NewPostgresRepo(db *sqlx.DB) *PostgresRepo {
	return &PostgresRepo{db: db, tracer: otel.Tracer("postgres-repo")}
}

var _ domain.SampleRepository = (*PostgresRepo)(nil)

func (p *PostgresRepo) ListServers(ctx context.Context, start time.Time, end time.Time) ([]domain.ServerSummary, error) {
	ctx, span := p.tracer.Start(ctx, "ListServers")
	defer span.End()
	q := `select distinct t.host, t.type_id  from snapshot s 
    inner join public.target t on t.id = s.target_id where snap_time between $1 and $2`
	rows, err := p.db.QueryContext(ctx, q, start, end)
	if err != nil {
		return nil, fmt.Errorf("listing servers: %w", err)
	}
	defer rows.Close()
	servers := make([]domain.ServerSummary, 0)
	for rows.Next() {
		var name string
		var typeID int
		err = rows.Scan(&name, &typeID)
		if err != nil {
			return nil, fmt.Errorf("listing servers scan: %w", err)
		}
		servers = append(servers, domain.ServerSummary{
			Name:             name,
			Type:             "mssql",
			Connections:      0,
			RequestRate:      0,
			ConnsByWaitGroup: make(map[string]int32),
		})
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("listing servers rows: %w", err)
	}
	return servers, nil
}

func (p *PostgresRepo) ListSnapshots(ctx context.Context, databaseID string, start time.Time, end time.Time, pageNumber int, pageSize int, serverID string) ([]common_domain.DataBaseSnapshot, int, error) {
	ctx, span := p.tracer.Start(ctx, "ListSnapshots")
	defer span.End()
	if pageNumber < 1 {
		pageNumber = 1
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	//language=SQL
	q := fmt.Sprintf(`
with snapinfos as (
	select s.id, s.f_id, s.snap_time, t.host, t.type_id, count(*) OVER() AS full_count from snapshot s
	inner join public.target t on t.id = s.target_id
	where s.snap_time between $1 and $2 and t.host = $3
	order by s.snap_time desc
	offset %d rows limit %d
)

select si.f_id, si.snap_time, si.host, si.type_id, qs.f_id as qfid, qs.data, full_count from snapinfos si
inner join query_samples qs on qs.snap_id = si.id


`, pageSize*(pageNumber-1), pageSize)
	rows, err := p.db.QueryContext(ctx, q, start, end, serverID)
	if err != nil {
		return nil, 0, err
	}
	defer func(rows *sql.Rows) {
		_ = rows.Close()
	}(rows)

	fullCount, snapshots, err2 := p.parseSnapshotRows(ctx, rows)
	if err2 != nil {
		return snapshots, fullCount, fmt.Errorf("parsing snapshots: %w", err2)
	}
	slices.SortFunc(snapshots, func(a, b common_domain.DataBaseSnapshot) int {
		return b.SnapInfo.Timestamp.Compare(a.SnapInfo.Timestamp)
	})
	span.SetAttributes(attribute.Int("snapshots_count", len(snapshots)), attribute.Int("full_count", fullCount))
	return snapshots, fullCount, nil

}

func (p *PostgresRepo) GetSnapshot(ctx context.Context, id string) (common_domain.DataBaseSnapshot, error) {
	ctx, span := p.tracer.Start(ctx, "GetSnapshot")
	defer span.End()
	q := `select s.f_id, s.snap_time, t.host, t.type_id, qs.f_id as sid, qs.data, count(*) OVER() AS full_count from snapshot s
inner join public.target t on t.id = s.target_id
inner join public.query_samples qs on s.id = qs.snap_id
where s.f_id = $1`
	rows, err := p.db.QueryContext(ctx, q, id)
	if err != nil {
		return common_domain.DataBaseSnapshot{}, fmt.Errorf("getting snapshot %s: %w", id, err)
	}
	defer func(rows *sql.Rows) {
		_ = rows.Close()
	}(rows)
	_, snapshots, err2 := p.parseSnapshotRows(ctx, rows)

	if err2 != nil {
		return common_domain.DataBaseSnapshot{}, fmt.Errorf("getting snapshot %s: %w", id, err2)
	}
	if len(snapshots) == 0 {
		return common_domain.DataBaseSnapshot{}, custom_errors.NotFoundErr{Message: fmt.Sprintf("snapshot %s not found", id)}
	}
	span.SetAttributes(attribute.Int("samples_count", len(snapshots[0].Samples)))
	return snapshots[0], nil
}

func (p *PostgresRepo) ListSnapshotSummaries(ctx context.Context, serverID string, start time.Time, end time.Time) ([]common_domain.SnapshotSummary, error) {
	ctx, span := p.tracer.Start(ctx, "ListSnapshotSummaries")
	defer span.End()
	q := `select s.snap_time, s.f_id, t.host, t.type_id, qs.wait_event, count(qs.id), sum(qs.wait_time),
       sum(case when blocked=true then 1 else 0 end) as waiters,
       sum(case when blocker=true then 1 else 0 end) as blockers ,
       sum(case when blocked=true then wait_time else 0 end) as waiter_time,
       sum(case when blocker=true then block_ms else 0 end) as blocker_time from snapshot s
inner join public.query_samples qs on s.id = qs.snap_id
         inner join target t on s.target_id = t.id
where t.host = $1 and snap_time between $2 and $3
group by s.snap_time, s.f_id, t.host, t.type_id, qs.wait_event`
	rows, err := p.db.QueryContext(ctx, q, serverID, start, end)
	if err != nil {
		return nil, fmt.Errorf("listing snapshot summaries: %w", err)
	}
	defer rows.Close()
	ret := make([]common_domain.SnapshotSummary, 0)
	detailsMapByID := make(map[string]struct {
		id        string
		timestamp time.Time
		server    common_domain.ServerMeta
	})
	connsMapByID := make(map[string]map[string]int64)
	timeMsMapByID := make(map[string]map[string]int64)
	baseCountByID := make(map[string]*struct {
		waiters     int64
		blockers    int64
		waiterTime  int64
		blockerTime int64
		connections int64
	})
	for rows.Next() {
		var snapTime time.Time
		var snapID string
		var host string
		var typeID int
		var waitEvent string
		var count int64
		var waitTime int64
		var waiters int64
		var blockers int64
		var waiterTime int64
		var blockerTime int64
		err = rows.Scan(&snapTime, &snapID, &host, &typeID, &waitEvent, &count, &waitTime,
			&waiters, &blockers, &waiterTime, &blockerTime)
		if err != nil {
			return nil, fmt.Errorf("listing snapshot summaries scan: %w", err)
		}
		if _, ok := detailsMapByID[snapID]; !ok {
			detailsMapByID[snapID] = struct {
				id        string
				timestamp time.Time
				server    common_domain.ServerMeta
			}{
				id:        snapID,
				timestamp: snapTime,
				server: common_domain.ServerMeta{
					Host: host,
					Type: "mssql",
				},
			}
		}
		if _, ok := baseCountByID[snapID]; !ok {
			baseCountByID[snapID] = &struct {
				waiters     int64
				blockers    int64
				waiterTime  int64
				blockerTime int64
				connections int64
			}{waiters: waiters, blockers: blockers, waiterTime: waiterTime, blockerTime: blockerTime, connections: count}
		} else {
			baseCountByID[snapID].waiters += waiters
			baseCountByID[snapID].waiterTime += waiterTime
			baseCountByID[snapID].blockers += blockers
			baseCountByID[snapID].blockerTime += blockerTime
			baseCountByID[snapID].connections += count
		}
		if _, ok := connsMapByID[snapID]; !ok {
			connsMapByID[snapID] = make(map[string]int64)
		}
		if _, ok := timeMsMapByID[snapID]; !ok {
			timeMsMapByID[snapID] = make(map[string]int64)
		}
		connsMapByID[snapID][waitEvent] = count
		timeMsMapByID[snapID][waitEvent] = waitTime
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("listing snapshot summaries rows: %w", err)
	}
	for k, v := range detailsMapByID {
		connMap := connsMapByID[k]
		TimeMap := timeMsMapByID[k]
		baseCount := baseCountByID[k]
		ret = append(ret, common_domain.SnapshotSummary{
			ID:               v.id,
			Timestamp:        v.timestamp,
			Server:           v.server,
			ConnsByWaitType:  connMap,
			TimeMsByWaitType: TimeMap,
			Connections:      int(baseCount.connections),
			Waiters:          int(baseCount.waiters),
			Blockers:         int(baseCount.blockers),
			WaitDuration:     float64(baseCount.waiterTime),
			AvgDuration:      0,
			MaxDuration:      0,
		})
	}
	slices.SortFunc(ret, func(a, b common_domain.SnapshotSummary) int {
		return b.Timestamp.Compare(a.Timestamp)
	})
	return ret, nil
}

func (p *PostgresRepo) parseSnapshotRows(ctx context.Context, rows *sql.Rows) (int, []common_domain.DataBaseSnapshot, error) {
	_, span := p.tracer.Start(ctx, "parseSnapshotRows")
	defer span.End()
	var err error
	queriesBySnapId := make(map[string][]*common_domain.QuerySample)
	snapInfos := make(map[string]common_domain.SnapInfo)
	var fullCount int
	for rows.Next() {
		var sId string
		var qId string
		var snapTime time.Time
		var host string
		var typeID int
		var queryData []byte
		err = rows.Scan(&sId, &snapTime, &host, &typeID, &qId, &queryData, &fullCount)
		if err != nil {
			return 0, nil, fmt.Errorf("listing snapshots: %w", err)
		}
		snapInfos[sId] = common_domain.SnapInfo{
			ID:        sId,
			Timestamp: snapTime,
			Server: common_domain.ServerMeta{
				Host: host,
				Type: "mssql",
			},
		}
		proto := dbmv1.QuerySample{}
		err = proto.UnmarshalVT(queryData)
		if err != nil {
			return 0, nil, fmt.Errorf("listing snapshots unmarshal proto: %w", err)
		}
		proto.Id = qId
		toDomain := converters.SampleToDomain(&proto)
		_, ok := queriesBySnapId[sId]
		if !ok {
			queriesBySnapId[sId] = []*common_domain.QuerySample{toDomain}
		} else {
			queriesBySnapId[sId] = append(queriesBySnapId[sId], toDomain)
		}

	}
	err = rows.Err()
	if err != nil {
		return 0, nil, fmt.Errorf("listing snapshots rows: %w", err)
	}
	ret := make([]common_domain.DataBaseSnapshot, 0, len(snapInfos))
	for k, v := range snapInfos {
		samples := queriesBySnapId[k]
		ret = append(ret, common_domain.DataBaseSnapshot{
			SnapInfo: v,
			Samples:  samples,
		})
	}
	return fullCount, ret, nil
}

func (p *PostgresRepo) GetExecutionPlan(ctx context.Context, planHandle string, server common_domain.ServerMeta) (*common_domain.ExecutionPlan, error) {
	ctx, span := p.tracer.Start(ctx, "GetExecutionPlan")
	defer span.End()
	targetId, err := p.getTargetID(ctx, p.db, server.Host)
	if err != nil {
		return nil, fmt.Errorf("getting target id: %w", err)
	}
	q := "select plan_xml from query_plans where plan_handle = $1 and target_id = $2"
	result := p.db.QueryRowContext(ctx, q, planHandle, targetId)
	err = result.Err()
	if err != nil {
		return nil, fmt.Errorf("getting query plan: %w", err)
	}
	var planXML string
	err = result.Scan(&planXML)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, custom_errors.NotFoundErr{Message: "plan not found"}
		}
		return nil, fmt.Errorf("scanning query plan: %w", err)
	}
	return &common_domain.ExecutionPlan{
		PlanHandle: planHandle,
		Server:     server,
		XmlData:    planXML,
	}, nil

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

func (p *PostgresRepo) ListPlansWithIssues(ctx context.Context, ServerID string, Start, End time.Time, pageSize, pageNumber int) ([]*domain.PlanWithIssue, error) {
	ctx, span := p.tracer.Start(ctx, "ListPlansWithIssues")
	defer span.End()
	targetId, err := p.getTargetID(ctx, p.db, ServerID)
	if err != nil {
		return nil, fmt.Errorf("getting target id: %w", err)
	}
	q := `

select qs.query_hash,
       qs.sql_handle,
       qs.plan_handle,
       qs.data,
       qs.blocker,
       plan_xml,
       missing_indexes,
       implicit_conversions,
       large_table_scans
from query_plans qp
         inner join query_samples qs on qs.plan_handle = qp.plan_handle
         inner join snapshot s on qs.snap_id = s.id
where s.snap_time between $1 and $2
  and s.target_id = $3
  and qp.target_id = $3
  and analyzed = true
  and has_problems = true
order by s.snap_time desc
	`
	rows, err := p.db.QueryContext(ctx, q, Start, End, targetId)
	if err != nil {
		return nil, fmt.Errorf("query plans with issues: %w", err)
	}
	defer rows.Close()
	ret := make(map[string]*domain.PlanWithIssue)

	for rows.Next() {
		var queryHash string
		var sqlHandle string
		var planHandle string
		var data []byte
		var blocker bool
		var planXml string
		var missingIndexes int
		var implicitConversions int
		var largeTableScans int
		err = rows.Scan(&queryHash,
			&sqlHandle,
			&planHandle,
			&data,
			&blocker,
			&planXml,
			&missingIndexes,
			&implicitConversions,
			&largeTableScans)
		if err != nil {
			return nil, fmt.Errorf("scan plans with issues: %w", err)
		}
		issueCount := missingIndexes + implicitConversions + largeTableScans
		if pwi, ok := ret[planHandle]; ok {
			if blocker {
				pwi.LockCount++
			}
			pwi.Occurrences++
			continue
		}
		parsedPlan, err := parsers.ParseExecutionPlan(planXml)
		if err != nil {
			return nil, fmt.Errorf("parsing plan with issues: %w", err)
		}
		qs := &dbmv1.QuerySample{}
		err = proto.Unmarshal(data, qs)
		if err != nil {
			return nil, fmt.Errorf("unmarshalling sample on plan with issues: %w", err)
		}
		domainSample := converters.SampleToDomain(qs)
		lc := 0
		if blocker {
			lc++
		}
		issueTags := extractPlanIssueTags(parsedPlan, missingIndexes, implicitConversions, largeTableScans)
		pwi := &domain.PlanWithIssue{
			ParsedPlan:  parsedPlan,
			Sample:      domainSample,
			IssueCount:  issueCount,
			LockCount:   lc,
			Occurrences: 1,
			IssueTags:   issueTags,
		}
		ret[planHandle] = pwi

	}
	err = rows.Err()
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("query plans with issues rows: %w", err)
	}
	return maps.Values(ret), nil
}

func extractPlanIssueTags(parsedPlan *parsers.ParsedExecutionPlan, missingIndexes, implicitConversions, largeTableScans int) []string {
	tagSet := make(map[string]struct{}, 4)
	if missingIndexes > 0 {
		tagSet["missing_index"] = struct{}{}
	}
	if largeTableScans > 0 {
		tagSet["large_table_scan"] = struct{}{}
	}
	foundConvertKind := false
	if parsedPlan != nil {
		for _, batch := range parsedPlan.Batches {
			for _, stmt := range parsers.CollectAllStatements(batch.Statements) {
				if stmt.QueryPlan == nil {
					continue
				}
				for _, conv := range stmt.QueryPlan.PlanAffectingConvert {
					issue := strings.ToLower(conv.ConvertIssue)
					switch {
					case strings.Contains(issue, "seek"):
						tagSet["seek_plan_convert"] = struct{}{}
						foundConvertKind = true
					case strings.Contains(issue, "cardinality"):
						tagSet["cardinality_convert"] = struct{}{}
						foundConvertKind = true
					default:
						tagSet["implicit_conversion"] = struct{}{}
						foundConvertKind = true
					}
				}
			}
		}
	}
	if implicitConversions > 0 && !foundConvertKind {
		tagSet["implicit_conversion"] = struct{}{}
	}
	tags := make([]string, 0, len(tagSet))
	for tag := range tagSet {
		tags = append(tags, tag)
	}
	slices.Sort(tags)
	return tags
}
