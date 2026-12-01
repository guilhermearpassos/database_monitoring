package collector

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/guilhermearpassos/database-monitoring/internal/deadlock"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/agent/domain/collector"
	"github.com/jmoiron/sqlx"
	mssql "github.com/microsoft/go-mssqldb"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// Since CONTEXT_INFO is a raw binary slab, adding a 4-byte signature allows your monitoring tool to distinguish trace data from other garbage or different uses of the context.
// Proposed Structure (30 bytes total):
// 1.Magic Header (4 bytes): 0x54505243 (ASCII for TPRC - Trace PaRent Context).
// 2.Version (1 byte): 0x00 (Standard W3C version).
// 3.Trace ID (16 bytes).
// 4.Span ID (8 bytes).
// 5.Flags (1 byte).
var MagicTraceparent = []byte("TPRC")

type queryCounterState struct {
	counters map[string]int64
	lastSeen time.Time
}

type SqlServerSnapshotter struct {
	db                *sqlx.DB
	Server            common_domain.ServerMeta
	tracer            trace.Tracer
	metricsMu         *sync.Mutex
	lastQueryCounters map[string]queryCounterState
	waitResolver      *WaitResourceResolver
	lockMetrics       *LockMetricsRecorder
}

func NewSqlServerSnapshotter(db *sqlx.DB, server common_domain.ServerMeta) *SqlServerSnapshotter {
	return &SqlServerSnapshotter{
		db:                db,
		tracer:            otel.Tracer("SQLServerSnapshotter"),
		Server:            server,
		metricsMu:         &sync.Mutex{},
		lastQueryCounters: make(map[string]queryCounterState),
		waitResolver:      NewWaitResourceResolver(sqlServerLockMetadataLookup{db: db}),
		lockMetrics:       defaultLockMetrics,
	}
}

var _ collector.Snapshotter = (*SqlServerSnapshotter)(nil)

func parseContext(raw []byte) common_domain.ContextInfo {
	// Check that raw starts with MagicTraceparent and contains full TraceID + SpanID
	if len(raw) >= 29 && bytes.HasPrefix(raw, MagicTraceparent) {
		return common_domain.ContextInfo{
			// Trace ID: 16 bytes starting at index 5
			TraceId: hex.EncodeToString(raw[5:21]),
			// Span ID: 8 bytes starting at index 21
			SpanId:        hex.EncodeToString(raw[21:29]),
			IsTraceParent: true,
			Raw:           raw,
		}
	}
	return common_domain.ContextInfo{Raw: raw}
}

// isValidPlanHandle reports whether raw bytes can be a valid SQL Server plan_handle
// for sys.dm_exec_query_plan (non-empty, <= 64 bytes, and not all zeroes like 0x0 or 0x00...00).
func isValidPlanHandle(raw []byte) bool {
	if len(raw) == 0 || len(raw) > 64 {
		return false
	}
	for _, b := range raw {
		if b != 0 {
			return true
		}
	}
	return false
}

func encodeValidPlanHandle(raw []byte) string {
	if !isValidPlanHandle(raw) {
		return ""
	}
	return base64.StdEncoding.EncodeToString(raw)
}

const (
	monitoringSessionPrefix = "SET TRANSACTION ISOLATION LEVEL READ UNCOMMITTED; SET DEADLOCK_PRIORITY LOW; SET LOCK_TIMEOUT 2000; "
	tracedSessionPrefix     = monitoringSessionPrefix + "SET CONTEXT_INFO ?; "
	maxPlansPerFetch        = 50
)

// withTraceContext prepends the monitoring session settings and SET CONTEXT_INFO ?
// with the packed OpenTelemetry span context bound as the first positional parameter.
func withTraceContext(ctx context.Context, queryBody string, args ...any) (string, []any) {
	fullArgs := make([]any, 0, len(args)+1)
	fullArgs = append(fullArgs, PackTraceContext(ctx))
	fullArgs = append(fullArgs, args...)
	return tracedSessionPrefix + queryBody, fullArgs
}

func isInvalidPlanHandleErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "handle that was passed to dm_exec_query_plan was invalid") ||
		strings.Contains(msg, "handle that was passed to dm_exec_text_query_plan was invalid")
}

func PackTraceContext(ctx context.Context) []byte {
	sc := trace.SpanFromContext(ctx).SpanContext()
	buf := make([]byte, 128)
	if !sc.IsValid() {
		return buf
	}

	// 1. Add Magic Header 'TPRC'
	copy(buf[0:4], MagicTraceparent)
	// 2. Version
	buf[4] = 0
	// 3. TraceID (16 bytes)
	tid := sc.TraceID()
	copy(buf[5:21], tid[:])
	// 4. SpanID (8 bytes)
	sid := sc.SpanID()
	copy(buf[21:29], sid[:])
	// 5. Flags (1 byte)
	buf[29] = byte(sc.TraceFlags())

	return buf
}
func (s SqlServerSnapshotter) TakeSnapshot(ctx context.Context, databases []string) (*common_domain.DataBaseSnapshot, error) {
	ctx, span := s.tracer.Start(ctx, "TakeSnapshot")
	defer span.End()
	db := s.db
	var dbInfo map[string]common_domain.DataBaseMetadata
	var err error
	{
		dbMetaCtx, dbMetaSpan := s.tracer.Start(ctx, "getDatabaseMetadata")
		if s.waitResolver != nil {
			dbInfo, err = s.waitResolver.GetDatabaseMetadataMap(dbMetaCtx)
			if err != nil {
				dbMetaSpan.RecordError(err)
				dbMetaSpan.End()
				return nil, fmt.Errorf("queryDatabases: %w", err)
			}
		} else {
			qDBName, qDBArgs := withTraceContext(dbMetaCtx, `select database_id, name from sys.databases OPTION (MAXDOP 1)`)
			rowsDB, qErr := db.QueryContext(dbMetaCtx, qDBName, qDBArgs...)
			if qErr != nil {
				dbMetaSpan.RecordError(qErr)
				dbMetaSpan.End()
				return nil, fmt.Errorf("queryDatabases: %w", qErr)
			}
			dbInfo = make(map[string]common_domain.DataBaseMetadata)
			for rowsDB.Next() {
				var dbID string
				var name string
				if err = rowsDB.Scan(&dbID, &name); err != nil {
					_ = rowsDB.Close()
					dbMetaSpan.RecordError(err)
					dbMetaSpan.End()
					return nil, fmt.Errorf("queryDatabases scan: %w", err)
				}
				dbInfo[dbID] = common_domain.DataBaseMetadata{
					DatabaseID:   dbID,
					DatabaseName: name,
				}
			}
			rowsErr := rowsDB.Err()
			_ = rowsDB.Close()
			if rowsErr != nil {
				dbMetaSpan.RecordError(rowsErr)
				dbMetaSpan.End()
				return nil, fmt.Errorf("queryDatabases orwsErr: %w", rowsErr)
			}
		}
		dbMetaSpan.SetAttributes(attribute.Int("database_count", len(dbInfo)))
		dbMetaSpan.End()
	}
	snapID := uuid.NewString()
	snapTime := time.Now().In(time.UTC)
	activeCtx, activeSpan := s.tracer.Start(ctx, "queryActiveSessions")
	query, queryArgs := withTraceContext(activeCtx, `
SELECT s.session_id,
       s.login_time,
       s.host_name,
       s.program_name,
       s.login_name,
       s.status,
       s.cpu_time,
       s.memory_usage,
       p.total_elapsed_time,
       s.last_request_start_time,
       s.last_request_end_time,
       s.reads,
       s.writes,
       s.logical_reads,
       s.row_count,
       s.database_id,
       p.blocking_session_id,
       p.wait_type,
       p.wait_time,
       p.last_wait_type,
       p.wait_resource,
       p.status,
       sql_handle,
  	   plan_handle,
       text, p.request_id, p.transaction_id, p.connection_id, p.percent_complete, p.estimated_completion_time, s.transaction_isolation_level,
       query_hash, isnull(c.client_net_address, '') as client_net_address,
       p.context_info,
       s.context_info
FROM sys.dm_exec_sessions s
         inner join sys.dm_exec_requests  p on p.session_id = s.session_id
left JOIN sys.dm_exec_connections AS c on p.connection_id = c.connection_id
         CROSS APPLY sys.dm_exec_sql_text(sql_handle)
	 where text is not null
OPTION (MAXDOP 1)
`)
	rows, err := db.QueryxContext(activeCtx, query, queryArgs...)
	if err != nil {
		activeSpan.RecordError(err)
		activeSpan.End()
		return nil, err
	}
	querySamplesByDB := make(map[string][]*common_domain.QuerySample)
	blockingMap := make(map[int][]string)
	for rows.Next() {
		var sessionID int
		var loginTime sql.NullTime
		var hostName sql.NullString
		var programName sql.NullString
		var loginName sql.NullString
		var status sql.NullString
		var cpuTime int
		var memoryUsage int
		var totalElapsedTime int
		var lastRequestStartTime sql.NullTime
		var lastRequestEndTime sql.NullTime
		var reads string
		var writes string
		var logicalReads string
		var rowCount int
		var databaseId int
		var blockingSessionId int
		var waitType *string
		var waitTime int
		var lastWaitType sql.NullString
		var waitResource sql.NullString
		var pStatus sql.NullString
		var sqlHandle []byte
		var planHandle []byte
		var text string
		var requestId int
		var transactionId int
		var connectionId mssql.UniqueIdentifier
		var percentComplete float64
		var estimatedCompletionTime int
		var transactionIsolationLevel int
		var queryHash []byte
		var clientNetAddress string
		var reqContext []byte
		var sesContext []byte
		err = rows.Scan(&sessionID,
			&loginTime,
			&hostName,
			&programName,
			&loginName,
			&status,
			&cpuTime,
			&memoryUsage,
			&totalElapsedTime,
			&lastRequestStartTime,
			&lastRequestEndTime,
			&reads,
			&writes,
			&logicalReads,
			&rowCount,
			&databaseId,
			&blockingSessionId,
			&waitType,
			&waitTime,
			&lastWaitType,
			&waitResource,
			&pStatus,
			&sqlHandle,
			&planHandle,
			&text,
			&requestId,
			&transactionId,
			&connectionId,
			&percentComplete,
			&estimatedCompletionTime,
			&transactionIsolationLevel,
			&queryHash,
			&clientNetAddress,
			&reqContext,
			&sesContext,
		)
		if err != nil {
			_ = rows.Close()
			activeSpan.RecordError(err)
			activeSpan.End()
			return nil, err
		}
		if len(databases) > 0 && !slices.Contains(databases, dbInfo[strconv.Itoa(databaseId)].DatabaseName) {
			continue
		}
		var blockedBy string
		if blockingSessionId != 0 {
			blockedBy = strconv.Itoa(blockingSessionId)
			bl, ok := blockingMap[blockingSessionId]
			if !ok {
				bl = make([]string, 0)
			}
			bl = append(bl, strconv.Itoa(sessionID))
			blockingMap[blockingSessionId] = bl
		}
		sampleId := []byte(fmt.Sprintf("%s_%d_%d_%d", connectionId, sessionID, transactionId, requestId))
		qs := common_domain.QuerySample{
			Id:         base64.StdEncoding.EncodeToString(sampleId),
			Status:     pStatus.String,
			Cmd:        "",
			SqlHandle:  base64.StdEncoding.EncodeToString(sqlHandle),
			PlanHandle: encodeValidPlanHandle(planHandle),
			QueryHash:  base64.StdEncoding.EncodeToString(queryHash),
			Text:       text,
			IsBlocked:  blockingSessionId != 0,
			IsBlocker:  false,
			Session: common_domain.SessionMetadata{
				SessionID:            strconv.Itoa(sessionID),
				LoginTime:            loginTime.Time,
				HostName:             hostName.String,
				ProgramName:          programName.String,
				LoginName:            loginName.String,
				Status:               status.String,
				LastRequestStartTime: lastRequestStartTime.Time,
				LastRequestEndTime:   lastRequestEndTime.Time,
				ConnectionId:         connectionId.String(),
				ClientIP:             clientNetAddress,
				Context:              parseContext(sesContext),
			},
			Database: common_domain.DataBaseMetadata{
				DatabaseID:   strconv.Itoa(databaseId),
				DatabaseName: dbInfo[strconv.Itoa(databaseId)].DatabaseName,
			},
			Block: common_domain.BlockMetadata{
				BlockedBy:       blockedBy,
				BlockedSessions: make([]string, 0),
			},
			Wait: common_domain.WaitMetadata{
				WaitType:     waitType,
				WaitTime:     waitTime,
				LastWaitType: lastWaitType.String,
				WaitResource: waitResource.String,
			},
			Snapshot: common_domain.SnapshotMetadata{
				ID:        snapID,
				Timestamp: snapTime,
			},
			TimeElapsedMs: int64(totalElapsedTime),
			CommandMetadata: common_domain.CommandMetadata{
				TransactionId:           strconv.Itoa(transactionId),
				RequestId:               strconv.Itoa(requestId),
				EstimatedCompletionTime: int64(estimatedCompletionTime),
				PercentComplete:         percentComplete,
			},
			Context: parseContext(reqContext),
		}
		if _, ok := querySamplesByDB[strconv.Itoa(databaseId)]; !ok {
			querySamplesByDB[strconv.Itoa(databaseId)] = make([]*common_domain.QuerySample, 0)
		}
		querySamplesByDB[strconv.Itoa(databaseId)] = append(querySamplesByDB[strconv.Itoa(databaseId)], &qs)

	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		activeSpan.RecordError(err)
		activeSpan.End()
		return nil, err
	}
	querySamples := make([]*common_domain.QuerySample, 0)
	for _, qs2 := range querySamplesByDB {
		for _, qs := range qs2 {
			sessionID, convErr := strconv.Atoi(qs.Session.SessionID)
			if convErr != nil {
				slog.WarnContext(ctx, "invalid session id in snapshot", "session_id", qs.Session.SessionID, "error", convErr)
				continue
			}
			if bl, ok := blockingMap[sessionID]; ok {
				qs.SetBlockedIds(bl)
				delete(blockingMap, sessionID)
			}
		}
		querySamples = append(querySamples, qs2...)
	}
	activeSpan.SetAttributes(attribute.Int("active_samples", len(querySamples)))
	activeSpan.End()
	missingBlockingSessionIds := make([]int, 0, len(blockingMap))
	for i := range blockingMap {
		missingBlockingSessionIds = append(missingBlockingSessionIds, i)
	}

	sleepingSamples, err := s.getSleepingBlockingSessions(ctx, missingBlockingSessionIds, dbInfo,
		snapID,
		snapTime)
	if err != nil {
		return nil, fmt.Errorf("getSleepingBlockingSessions: %w", err)
	}
	for _, qs := range sleepingSamples {
		sessionID, convErr := strconv.Atoi(qs.Session.SessionID)
		if convErr != nil {
			slog.WarnContext(ctx, "invalid session id in sleeping snapshot", "session_id", qs.Session.SessionID, "error", convErr)
			continue
		}
		if bl, ok := blockingMap[sessionID]; ok {
			qs.SetBlockedIds(bl)
			delete(blockingMap, sessionID)
		}
	}
	querySamples = append(querySamples, sleepingSamples...)
	if s.lockMetrics != nil {
		lmCtx, lmSpan := s.tracer.Start(ctx, "recordLockMetrics")
		s.lockMetrics.RecordSnapshot(lmCtx, s.Server.Host, querySamples, s.waitResolver)
		lmSpan.End()
	}
	span.SetAttributes(
		attribute.Int("samples_count", len(querySamples)),
		attribute.Int("sleeping_blockers_count", len(sleepingSamples)),
	)
	return &common_domain.DataBaseSnapshot{
		Samples: querySamples,
		SnapInfo: common_domain.SnapInfo{
			ID:        snapID,
			Timestamp: snapTime,
			Server:    s.Server,
		},
	}, nil
}
func (s SqlServerSnapshotter) getSleepingBlockingSessions(ctx context.Context, ids []int, dbInfo map[string]common_domain.DataBaseMetadata, snapID string, snapTime time.Time) ([]*common_domain.QuerySample, error) {
	if len(ids) == 0 {
		return []*common_domain.QuerySample{}, nil
	}
	ctx, span := s.tracer.Start(ctx, "getSleepingBlockingSessions")
	defer span.End()
	span.SetAttributes(attribute.Int("session_ids_count", len(ids)))
	placeholders := make([]string, len(ids))
	args := make([]interface{}, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}

	query, queryArgs := withTraceContext(ctx, fmt.Sprintf(`
SELECT s.session_id,
       s.login_time,
       s.host_name,
       s.program_name,
       s.login_name,
       s.status,
       s.cpu_time,
       s.memory_usage,
       0 AS total_elapsed_time,
       s.last_request_start_time,
       s.last_request_end_time,
       s.reads,
       s.writes,
       s.logical_reads,
       s.row_count,
       s.database_id,
       0 AS blocking_session_id,
       NULL AS wait_type,
       0 AS wait_time,
       '' AS last_wait_type,
       '' AS wait_resource,
       s.status,
       c.most_recent_sql_handle AS sql_handle,
       0x0 AS plan_handle,
       t.text,
       0 AS request_id,
       0 AS transaction_id,
       c.connection_id,
       0 AS percent_complete,
       0 AS estimated_completion_time,
       s.transaction_isolation_level,
       0x0 as query_hash,
       isnull(c.client_net_address, '') as client_net_address 

FROM sys.dm_exec_sessions s
INNER JOIN sys.dm_exec_connections c
    ON s.session_id = c.session_id
CROSS APPLY sys.dm_exec_sql_text(c.most_recent_sql_handle) t
WHERE s.status = 'sleeping'
  AND c.most_recent_sql_handle IS NOT NULL
  AND t.text IS NOT NULL
    AND s.session_id IN (%s)
OPTION (MAXDOP 1)`, strings.Join(placeholders, ",")), args...)

	rows, err := s.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, fmt.Errorf("error querying sleeping sessions: %w", err)
	}
	defer rows.Close()

	var result []*common_domain.QuerySample
	for rows.Next() {

		var sessionID int
		var loginTime sql.NullTime
		var hostName sql.NullString
		var programName sql.NullString
		var loginName sql.NullString
		var status sql.NullString
		var cpuTime int
		var memoryUsage int
		var totalElapsedTime int
		var lastRequestStartTime sql.NullTime
		var lastRequestEndTime sql.NullTime
		var reads string
		var writes string
		var logicalReads string
		var rowCount int
		var databaseId int
		var blockingSessionId int
		var waitType *string
		var waitTime int
		var lastWaitType sql.NullString
		var waitResource sql.NullString
		var pStatus sql.NullString
		var sqlHandle []byte
		var planHandle []byte
		var text string
		var requestId int
		var transactionId int
		var connectionId mssql.UniqueIdentifier
		var percentComplete float64
		var estimatedCompletionTime int
		var transactionIsolationLevel int
		var queryHash []byte
		var clientNetAddress string
		err = rows.Scan(&sessionID,
			&loginTime,
			&hostName,
			&programName,
			&loginName,
			&status,
			&cpuTime,
			&memoryUsage,
			&totalElapsedTime,
			&lastRequestStartTime,
			&lastRequestEndTime,
			&reads,
			&writes,
			&logicalReads,
			&rowCount,
			&databaseId,
			&blockingSessionId,
			&waitType,
			&waitTime,
			&lastWaitType,
			&waitResource,
			&pStatus,
			&sqlHandle,
			&planHandle,
			&text,
			&requestId,
			&transactionId,
			&connectionId,
			&percentComplete,
			&estimatedCompletionTime,
			&transactionIsolationLevel,
			&queryHash,
			&clientNetAddress,
		)
		if err != nil {
			return nil, err
		}
		var blockedBy string
		sampleId := []byte(fmt.Sprintf("%s_%d_%d_%d", connectionId, sessionID, transactionId, requestId))
		qs := common_domain.QuerySample{
			Id:         base64.StdEncoding.EncodeToString(sampleId),
			Status:     pStatus.String,
			Cmd:        "",
			SqlHandle:  base64.StdEncoding.EncodeToString(sqlHandle),
			PlanHandle: encodeValidPlanHandle(planHandle),
			QueryHash:  base64.StdEncoding.EncodeToString(queryHash),
			Text:       text,
			IsBlocked:  blockingSessionId != 0,
			IsBlocker:  false,
			Session: common_domain.SessionMetadata{
				SessionID:            strconv.Itoa(sessionID),
				LoginTime:            loginTime.Time,
				HostName:             hostName.String,
				ProgramName:          programName.String,
				LoginName:            loginName.String,
				Status:               status.String,
				LastRequestStartTime: lastRequestStartTime.Time,
				LastRequestEndTime:   lastRequestEndTime.Time,
				ConnectionId:         connectionId.String(),
				ClientIP:             clientNetAddress,
			},
			Database: common_domain.DataBaseMetadata{
				DatabaseID:   strconv.Itoa(databaseId),
				DatabaseName: dbInfo[strconv.Itoa(databaseId)].DatabaseName,
			},
			Block: common_domain.BlockMetadata{
				BlockedBy:       blockedBy,
				BlockedSessions: make([]string, 0),
			},
			Wait: common_domain.WaitMetadata{
				WaitType:     waitType,
				WaitTime:     waitTime,
				LastWaitType: lastWaitType.String,
				WaitResource: waitResource.String,
			},
			Snapshot: common_domain.SnapshotMetadata{
				ID:        snapID,
				Timestamp: snapTime,
			},
			TimeElapsedMs: int64(totalElapsedTime),
			CommandMetadata: common_domain.CommandMetadata{
				TransactionId:           strconv.Itoa(transactionId),
				RequestId:               strconv.Itoa(requestId),
				EstimatedCompletionTime: int64(estimatedCompletionTime),
				PercentComplete:         percentComplete,
			},
		}
		result = append(result, &qs)
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("row scan failed: %v", err)
	}
	return result, nil
}

func encodePlanHandlesJSON(rawHandles [][]byte) (string, error) {
	hexHandles := make([]string, len(rawHandles))
	for i, raw := range rawHandles {
		hexHandles[i] = "0x" + hex.EncodeToString(raw)
	}
	b, err := json.Marshal(hexHandles)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (s SqlServerSnapshotter) FetchExecutionPlans(ctx context.Context, handles []string) (*collector.ExecPlanChunk, error) {
	ctx, span := s.tracer.Start(ctx, "GetPlanHandles")
	defer span.End()

	type validHandle struct {
		encoded string
		raw     []byte
	}
	seen := make(map[string]struct{}, len(handles))
	validHandles := make([]validHandle, 0, len(handles))
	for _, handle := range handles {
		if handle == "" {
			continue
		}
		if _, dup := seen[handle]; dup {
			continue
		}
		decoded, err := base64.StdEncoding.DecodeString(handle)
		if err != nil || !isValidPlanHandle(decoded) {
			continue
		}
		seen[handle] = struct{}{}
		validHandles = append(validHandles, validHandle{encoded: handle, raw: decoded})
	}
	if len(validHandles) == 0 {
		return &collector.ExecPlanChunk{Server: s.Server}, nil
	}
	span.SetAttributes(
		attribute.Int("requested_handles", len(handles)),
		attribute.Int("valid_handles", len(validHandles)),
	)

	ret := make(map[string]*common_domain.ExecutionPlan, len(validHandles))

	for chunk := range slices.Chunk(validHandles, maxPlansPerFetch) {
		rawChunk := make([][]byte, len(chunk))
		for i, h := range chunk {
			rawChunk[i] = h.raw
		}
		chunkRes, err3 := s.batchFetchPlanHandles(ctx, s.db, rawChunk, s.Server)
		if err3 != nil {
			span.RecordError(err3)
			fbCtx, fbSpan := s.tracer.Start(ctx, "fallbackFetchPlanHandles")
			chunkRes = make(map[string]*common_domain.ExecutionPlan)
			// Fallback to 1-by-1 strategy if OPENJSON is unavailable (e.g. compat level < 130) or a single invalid handle broke the batch.
			for _, h := range chunk {
				query, queryArgs := withTraceContext(fbCtx, "select query_plan from sys.dm_exec_text_query_plan(?, 0, -1) OPTION (MAXDOP 1)", h.raw)
				row := s.db.QueryRowContext(fbCtx, query, queryArgs...)
				if err := row.Err(); err != nil {
					if isInvalidPlanHandleErr(err) {
						fbSpan.RecordError(err)
						continue
					}
					fbSpan.RecordError(err)
					fbSpan.End()
					return &collector.ExecPlanChunk{Server: s.Server, Plans: ret}, fmt.Errorf("fetch plan handle - %w", err)
				}
				var queryPlan *string
				if err := row.Scan(&queryPlan); err != nil {
					if errors.Is(err, sql.ErrNoRows) {
						continue
					}
					if isInvalidPlanHandleErr(err) {
						fbSpan.RecordError(err)
						continue
					}
					fbSpan.RecordError(err)
					fbSpan.End()
					return &collector.ExecPlanChunk{Server: s.Server, Plans: ret}, fmt.Errorf("fetch plan handle scan - %w", err)
				}
				if queryPlan == nil || *queryPlan == "" {
					continue
				}
				chunkRes[h.encoded] = &common_domain.ExecutionPlan{
					PlanHandle: h.encoded,
					XmlData:    *queryPlan,
					Server:     s.Server,
				}
			}
			fbSpan.SetAttributes(attribute.Int("fetched_plans", len(chunkRes)))
			fbSpan.End()
		}
		for k, v := range chunkRes {
			ret[k] = v
		}
	}

	span.SetAttributes(attribute.Int("fetched_plans", len(ret)))
	return &collector.ExecPlanChunk{Server: s.Server, Plans: ret}, nil
}

func (s SqlServerSnapshotter) batchFetchPlanHandles(ctx context.Context, db *sqlx.DB, rawHandles [][]byte, server common_domain.ServerMeta) (map[string]*common_domain.ExecutionPlan, error) {
	ctx, span := s.tracer.Start(ctx, "batchFetchPlanHandles")
	defer span.End()
	span.SetAttributes(attribute.Int("handles_count", len(rawHandles)))
	handlesJSON, err := encodePlanHandlesJSON(rawHandles)
	if err != nil {
		return nil, fmt.Errorf("encode handles json: %w", err)
	}
	// Bind as nvarchar(max) so go-mssqldb does not emit a distinct nvarchar(N)
	// parameter length per batch size and pollute the SQL Server plan cache.
	query, queryArgs := withTraceContext(ctx, `
select h.handle, p.query_plan
from OPENJSON(?) j
cross apply (select CONVERT(varbinary(64), j.[value], 1) as handle) h
cross apply sys.dm_exec_text_query_plan(h.handle, 0, -1) p
OPTION (MAXDOP 1)
`, mssql.NVarCharMax(handlesJSON))
	rows, err2 := db.QueryContext(ctx, query, queryArgs...)
	if err2 != nil {
		return nil, fmt.Errorf("fetch plans: %w", err2)
	}
	defer func(rows *sql.Rows) {
		_ = rows.Close()
	}(rows)
	ret := make(map[string]*common_domain.ExecutionPlan)
	for rows.Next() {
		var handle []byte
		var queryPlan *string
		err = rows.Scan(&handle, &queryPlan)
		if err != nil {
			return nil, fmt.Errorf("fetch plans - scan: %w", err)
		}
		if queryPlan == nil {
			continue
		}
		b64Handle := base64.StdEncoding.EncodeToString(handle)
		ret[b64Handle] = &common_domain.ExecutionPlan{
			PlanHandle: b64Handle,
			XmlData:    *queryPlan,
			Server:     server,
		}

	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("fetch plans - err: %w", err)
	}
	return ret, nil
}

// computeQueryMetricDelta computes per-interval counter deltas from cumulative sys.dm_exec_query_stats counters.
// Returns (delta, true) when a sample should be emitted, or (nil, false) when only the baseline should be updated.
func computeQueryMetricDelta(prev, curr map[string]int64) (map[string]int64, bool) {
	currExec := curr["executionCount"]
	if currExec <= 0 {
		return nil, false
	}
	if prev == nil {
		// On first observation, skip very old cached queries with large cumulative counts to avoid startup spikes.
		if currExec > 30 {
			return nil, false
		}
		out := make(map[string]int64, len(curr))
		for k, v := range curr {
			out[k] = v
		}
		return out, true
	}

	prevExec := prev["executionCount"]
	if currExec == prevExec {
		return nil, false
	}
	if currExec < prevExec {
		// Plan cache entry was evicted/reset and recreated; emit only if small, otherwise reset baseline.
		if currExec > 30 {
			return nil, false
		}
		out := make(map[string]int64, len(curr))
		for k, v := range curr {
			out[k] = v
		}
		return out, true
	}

	out := make(map[string]int64, len(curr))
	for k, v := range curr {
		diff := v - prev[k]
		if diff < 0 {
			diff = 0
		}
		out[k] = diff
	}
	return out, true
}

type rawQueryMetricRow struct {
	queryHash         string
	queryPlanHash     string
	planHandle        string
	dbID              int
	text              string
	lastExecutionTime time.Time
	lastElapsedTime   int64
	counters          map[string]int64
}

type aggregatedQueryMetric struct {
	queryHash         string
	queryPlanHash     string
	planHandle        string
	dbID              int
	text              string
	lastExecutionTime time.Time
	lastElapsedTime   int64
	counters          map[string]int64
}

// aggregateQueryMetricRows merges dm_exec_query_stats rows that share the same
// (query_hash, query_plan_hash, dbid) key so SQL Server does not need binary offset
// packing or a Hash Aggregate memory grant, while preserving distinct execution plans
// running concurrently for the same query_hash.
func aggregateQueryMetricRows(rows []rawQueryMetricRow) []*aggregatedQueryMetric {
	byKey := make(map[string]*aggregatedQueryMetric, len(rows))
	ordered := make([]*aggregatedQueryMetric, 0, len(rows))
	for _, r := range rows {
		key := fmt.Sprintf("%s:%s:%d", r.queryHash, r.queryPlanHash, r.dbID)
		agg, exists := byKey[key]
		if !exists {
			countersCopy := make(map[string]int64, len(r.counters))
			for k, v := range r.counters {
				countersCopy[k] = v
			}
			agg = &aggregatedQueryMetric{
				queryHash:         r.queryHash,
				queryPlanHash:     r.queryPlanHash,
				planHandle:        r.planHandle,
				dbID:              r.dbID,
				text:              r.text,
				lastExecutionTime: r.lastExecutionTime,
				lastElapsedTime:   r.lastElapsedTime,
				counters:          countersCopy,
			}
			byKey[key] = agg
			ordered = append(ordered, agg)
			continue
		}
		for k, v := range r.counters {
			agg.counters[k] += v
		}
		if r.lastExecutionTime.After(agg.lastExecutionTime) {
			agg.lastExecutionTime = r.lastExecutionTime
			if r.text != "" {
				agg.text = r.text
			}
			if r.planHandle != "" {
				agg.planHandle = r.planHandle
			}
		} else if agg.planHandle == "" && r.planHandle != "" {
			agg.planHandle = r.planHandle
		}
		if r.lastElapsedTime > agg.lastElapsedTime {
			agg.lastElapsedTime = r.lastElapsedTime
		}
	}
	return ordered
}

func (s SqlServerSnapshotter) resolveQueryMetricDBName(ctx context.Context, dbID int) string {
	// dbID 0 = unknown/unset plan attribute; 32767 = hidden mssqlsystemresource DB (absent from sys.databases).
	if dbID <= 0 || dbID == 32767 || s.waitResolver == nil {
		return ""
	}
	return s.waitResolver.resolveDBName(ctx, dbID)
}

func (s SqlServerSnapshotter) CollectQueryMetrics(ctx context.Context, databases []string) ([]*common_domain.QueryMetric, error) {
	ctx, span := s.tracer.Start(ctx, "CollectQueryMetrics")
	defer span.End()

	collectionTime := time.Now().UTC()
	qCtx, qSpan := s.tracer.Start(ctx, "queryDMVStats")
	// Stream active dm_exec_query_stats rows without SQL GROUP BY, binary offset
	// packing, or sys.databases join so SQL Server uses a warning-free, zero-memory-grant
	// streaming plan; aggregate by (query_hash, query_plan_hash, dbid) and resolve db_name in Go.
	query, queryArgs := withTraceContext(qCtx, `
SELECT qs.query_hash,
       qs.query_plan_hash,
       qs.plan_handle,
       pa.value AS dbid,
       qs.last_execution_time,
       qs.last_elapsed_time,
       qs.execution_count,
       qs.total_worker_time,
       qs.total_physical_reads,
       qs.total_logical_writes,
       qs.total_logical_reads,
       qs.total_clr_time,
       qs.total_elapsed_time,
       qs.total_rows,
       qs.total_dop,
       qs.total_grant_kb,
       qs.total_used_grant_kb,
       qs.total_ideal_grant_kb,
       qs.total_reserved_threads,
       qs.total_used_threads,
       qs.total_columnstore_segment_reads,
       qs.total_columnstore_segment_skips,
       qs.total_spills,
       CASE
           WHEN qs.statement_start_offset >= 0 AND DATALENGTH(st.text) > 0 THEN
               SUBSTRING(
                   st.text,
                   (qs.statement_start_offset / 2) + 1,
                   ((CASE qs.statement_end_offset
                       WHEN -1 THEN DATALENGTH(st.text)
                       ELSE qs.statement_end_offset
                     END - qs.statement_start_offset) / 2) + 1
               )
           ELSE st.text
       END AS statement_text
FROM sys.dm_exec_query_stats qs
         OUTER APPLY (
             SELECT value
             FROM sys.dm_exec_plan_attributes(qs.plan_handle)
             WHERE attribute = 'dbid'
         ) pa
         CROSS APPLY sys.dm_exec_sql_text(qs.sql_handle) st
WHERE qs.last_execution_time > DATEADD(second, -120, GETDATE())
  AND st.text IS NOT NULL
OPTION (MAXDOP 1)
`)
	rows, err := s.db.QueryContext(qCtx, query, queryArgs...)
	if err != nil {
		qSpan.RecordError(err)
		qSpan.End()
		return nil, fmt.Errorf("collecting query metrics: %w", err)
	}

	rawRows := make([]rawQueryMetricRow, 0)
	for rows.Next() {
		var queryHash []byte
		var queryPlanHash []byte
		var planHandle []byte
		var dbId sql.NullInt64
		var lastExecutionTime time.Time
		var lastElapsedTime int64
		var executionCount int64
		var totalWorkerTime int64
		var totalPhysicalReads int64
		var totalLogicalWrites int64
		var totalLogicalReads int64
		var totalClrTime int64
		var totalElapsedTime int64
		var totalRows int64
		var totalDop int64
		var totalGrantKb int64
		var totalUsedGrantKb int64
		var totalIdealGrantKb int64
		var totalReservedThreads int64
		var totalUsedThreads int64
		var totalColumnstoreSegmentReads int64
		var totalColumnstoreSegmentSkips int64
		var totalSpills int64
		var text sql.NullString

		err = rows.Scan(
			&queryHash,
			&queryPlanHash,
			&planHandle,
			&dbId,
			&lastExecutionTime,
			&lastElapsedTime,
			&executionCount,
			&totalWorkerTime,
			&totalPhysicalReads,
			&totalLogicalWrites,
			&totalLogicalReads,
			&totalClrTime,
			&totalElapsedTime,
			&totalRows,
			&totalDop,
			&totalGrantKb,
			&totalUsedGrantKb,
			&totalIdealGrantKb,
			&totalReservedThreads,
			&totalUsedThreads,
			&totalColumnstoreSegmentReads,
			&totalColumnstoreSegmentSkips,
			&totalSpills,
			&text,
		)
		if err != nil {
			_ = rows.Close()
			qSpan.RecordError(err)
			qSpan.End()
			return nil, fmt.Errorf("collecting query metrics - scan: %w", err)
		}
		trimmedText := strings.TrimSpace(text.String)
		if len(queryHash) == 0 || !text.Valid || trimmedText == "" {
			continue
		}

		parsedDBID := 0
		if dbId.Valid {
			parsedDBID = int(dbId.Int64)
		}

		planHashHex := ""
		if len(queryPlanHash) > 0 {
			planHashHex = "0x" + strings.ToUpper(hex.EncodeToString(queryPlanHash))
		}

		rawRows = append(rawRows, rawQueryMetricRow{
			queryHash:         base64.StdEncoding.EncodeToString(queryHash),
			queryPlanHash:     planHashHex,
			planHandle:        encodeValidPlanHandle(planHandle),
			dbID:              parsedDBID,
			text:              trimmedText,
			lastExecutionTime: lastExecutionTime,
			lastElapsedTime:   lastElapsedTime,
			counters: map[string]int64{
				"executionCount":               executionCount,
				"totalWorkerTime":              totalWorkerTime,
				"totalPhysicalReads":           totalPhysicalReads,
				"totalLogicalWrites":           totalLogicalWrites,
				"totalLogicalReads":            totalLogicalReads,
				"totalClrTime":                 totalClrTime,
				"totalElapsedTime":             totalElapsedTime,
				"totalRows":                    totalRows,
				"totalDop":                     totalDop,
				"totalGrantKb":                 totalGrantKb,
				"totalUsedGrantKb":             totalUsedGrantKb,
				"totalIdealGrantKb":            totalIdealGrantKb,
				"totalReservedThreads":         totalReservedThreads,
				"totalUsedThreads":             totalUsedThreads,
				"totalColumnstoreSegmentReads": totalColumnstoreSegmentReads,
				"totalColumnstoreSegmentSkips": totalColumnstoreSegmentSkips,
				"totalSpills":                  totalSpills,
			},
		})
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		qSpan.RecordError(rowsErr)
		qSpan.End()
		return nil, fmt.Errorf("collecting query metrics - rows.Err: %w", rowsErr)
	}
	qSpan.SetAttributes(attribute.Int("raw_rows", len(rawRows)))
	qSpan.End()

	aggCtx, aggSpan := s.tracer.Start(ctx, "aggregateAndComputeDeltas")
	aggregated := aggregateQueryMetricRows(rawRows)
	ret := make([]*common_domain.QueryMetric, 0, len(aggregated))
	for _, agg := range aggregated {
		dbName := s.resolveQueryMetricDBName(aggCtx, agg.dbID)
		if len(databases) > 0 && !slices.Contains(databases, dbName) {
			continue
		}

		counterKey := fmt.Sprintf("%s:%s:%d", agg.queryHash, agg.queryPlanHash, agg.dbID)
		var prev map[string]int64
		if s.metricsMu != nil {
			s.metricsMu.Lock()
			if state, ok := s.lastQueryCounters[counterKey]; ok {
				prev = state.counters
			}
			s.lastQueryCounters[counterKey] = queryCounterState{
				counters: agg.counters,
				lastSeen: collectionTime,
			}
			s.metricsMu.Unlock()
		}

		digestedCounters, emit := computeQueryMetricDelta(prev, agg.counters)
		if !emit {
			continue
		}

		ret = append(ret, &common_domain.QueryMetric{
			QueryHash:     agg.queryHash,
			QueryPlanHash: agg.queryPlanHash,
			PlanHandle:    agg.planHandle,
			Text:          agg.text,
			Database: common_domain.DataBaseMetadata{
				DatabaseID:   strconv.Itoa(agg.dbID),
				DatabaseName: dbName,
			},
			LastExecutionTime: agg.lastExecutionTime,
			LastElapsedTime:   time.Duration(agg.lastElapsedTime) * time.Microsecond,
			Counters:          digestedCounters,
			CollectionTime:    collectionTime,
		})
	}
	s.pruneStaleQueryCounters(collectionTime, 15*time.Minute)
	aggSpan.SetAttributes(
		attribute.Int("aggregated_rows", len(aggregated)),
		attribute.Int("emitted_metrics", len(ret)),
	)
	aggSpan.End()
	return ret, nil
}

func (s SqlServerSnapshotter) pruneStaleQueryCounters(now time.Time, maxAge time.Duration) {
	if s.metricsMu == nil {
		return
	}
	cutoff := now.Add(-maxAge)
	s.metricsMu.Lock()
	for k, state := range s.lastQueryCounters {
		if state.lastSeen.Before(cutoff) {
			delete(s.lastQueryCounters, k)
		}
	}
	s.metricsMu.Unlock()
}

type rawDeadlockRow struct {
	occurredAt time.Time
	fileName   string
	fileOffset int64
	xmlReport  string
}

// CollectDeadlocks reads xml_deadlock_report events from SQL Server's system_health
// Extended Events session starting from the caller-supplied persistent cursor.
// It prefers the persistent event_file target using incremental (file_name, file_offset)
// cursoring and falls back to the in-memory ring_buffer target if event_file is unavailable.
// CollectDeadlocks is stateless and returns the next cursor for atomic persistence by the ingester.
func (s SqlServerSnapshotter) CollectDeadlocks(
	ctx context.Context,
	databases []string,
	cursor common_domain.DeadlockCursor,
) ([]*common_domain.DeadlockReport, common_domain.DeadlockCursor, error) {
	ctx, span := s.tracer.Start(ctx, "CollectDeadlocks")
	defer span.End()

	curFile := cursor.FileName
	curOffset := cursor.FileOffset
	since := cursor.LastOccurredAt.UTC()
	if cursor.LastOccurredAt.IsZero() {
		since = time.Now().UTC().Add(-2 * time.Hour)
	}

	cursorReset := false
	rawRows, nextFile, nextOffset, err := s.queryDeadlocksFromFileTarget(ctx, curFile, curOffset, since)
	if err != nil && curFile != "" {
		// Saved .xel file may have rolled over; reset file cursor and retry filtered by last_occurred_at.
		slog.WarnContext(ctx, "deadlock file target query failed, resetting cursor", "server", s.Server.Host, "file", curFile, "error", err)
		cursorReset = true
		rawRows, nextFile, nextOffset, err = s.queryDeadlocksFromFileTarget(ctx, "", 0, since)
	}
	if err != nil {
		// Fallback to ring_buffer if event_file is disabled or inaccessible.
		slog.WarnContext(ctx, "deadlock file target unavailable, falling back to ring_buffer", "server", s.Server.Host, "error", err)
		span.RecordError(err)
		rbRows, rbErr := s.queryDeadlocksFromRingBuffer(ctx, since)
		if rbErr != nil {
			return nil, cursor, fmt.Errorf("collecting deadlocks (file target err: %v; ring_buffer err: %w)", err, rbErr)
		}
		rawRows = rbRows
	}

	latestTime := since
	reports := make([]*common_domain.DeadlockReport, 0, len(rawRows))
	parsedList := make([]*deadlock.ParsedDeadlock, 0, len(rawRows))
	if len(rawRows) > 0 {
		parseCtx, parseSpan := s.tracer.Start(ctx, "parseDeadlockReports")
		for _, rr := range rawRows {
			if rr.occurredAt.After(latestTime) {
				latestTime = rr.occurredAt
			}
			report, parsed := buildDeadlockReport(parseCtx, s.Server, rr.occurredAt, rr.xmlReport)
			if report == nil {
				continue
			}
			if len(databases) > 0 && !deadlockMatchesDatabases(report.Databases, databases) {
				continue
			}
			reports = append(reports, report)
			parsedList = append(parsedList, parsed)
		}
		parseSpan.SetAttributes(
			attribute.Int("raw_count", len(rawRows)),
			attribute.Int("report_count", len(reports)),
		)
		parseSpan.End()

		s.resolveDeadlockQueryHashes(ctx, reports, parsedList)
	}

	nextCursor := cursor
	if nextFile != "" {
		nextCursor.FileName = nextFile
		nextCursor.FileOffset = nextOffset
	} else if cursorReset {
		nextCursor.FileName = ""
		nextCursor.FileOffset = 0
	}
	if !latestTime.IsZero() {
		nextCursor.LastOccurredAt = latestTime.UTC()
	}

	return reports, nextCursor, nil
}

func advanceDeadlockCursor(curFile string, curOffset int64, candFile string, candOffset int64) (string, int64) {
	if candFile == "" {
		return curFile, curOffset
	}
	if curFile == "" || candFile > curFile || (candFile == curFile && candOffset > curOffset) {
		return candFile, candOffset
	}
	return curFile, curOffset
}

func (s SqlServerSnapshotter) queryDeadlocksFromFileTarget(
	ctx context.Context,
	initialFile string,
	initialOffset int64,
	since time.Time,
) ([]rawDeadlockRow, string, int64, error) {
	ctx, span := s.tracer.Start(ctx, "queryDeadlocksFromFileTarget")
	defer span.End()
	offsetArg := sql.NullInt64{Int64: initialOffset, Valid: initialFile != ""}

	// Omit ORDER BY so SQL Server streams rows from fn_xe_file_target_read_file
	// without materializing NVARCHAR(MAX) event_data into a TempDB Sort worktable,
	// bind initialFile as nvarchar(max) to avoid per-length plan cache entries,
	// and when filtering by timestamp_utc wrap both sides in CAST(... AS datetime2(7)):
	//   1) timestamp_utc is datetime2(7) (while go-mssqldb binds time.Time as datetimeoffset(7));
	//   2) a bare `timestamp_utc >= ...` predicate gets pushed down into the
	//      fn_xe_file_target_read_file TVF where SQL Server mis-evaluates it and silently returns 0 rows.
	var query string
	var queryArgs []any
	if since.IsZero() {
		query, queryArgs = withTraceContext(ctx, `
SELECT
    CAST(timestamp_utc AS datetime2(7)) AS occurred_at,
    file_name,
    file_offset,
    event_data AS deadlock_xml
FROM sys.fn_xe_file_target_read_file(N'system_health*.xel', NULL, NULLIF(?, N''), ?)
WHERE object_name = 'xml_deadlock_report'
OPTION (MAXDOP 1)
`, mssql.NVarCharMax(initialFile), offsetArg)
	} else {
		query, queryArgs = withTraceContext(ctx, `
SELECT
    CAST(timestamp_utc AS datetime2(7)) AS occurred_at,
    file_name,
    file_offset,
    event_data AS deadlock_xml
FROM sys.fn_xe_file_target_read_file(N'system_health*.xel', NULL, NULLIF(?, N''), ?)
WHERE object_name = 'xml_deadlock_report'
  AND CAST(timestamp_utc AS datetime2(7)) >= CAST(? AS datetime2(7))
OPTION (MAXDOP 1)
`, mssql.NVarCharMax(initialFile), offsetArg, since.UTC())
	}
	rows, err := s.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, "", 0, err
	}
	defer func(rows *sql.Rows) {
		_ = rows.Close()
	}(rows)

	var out []rawDeadlockRow
	lastFile := initialFile
	lastOffset := initialOffset
	for rows.Next() {
		var occurredAt time.Time
		var fileName sql.NullString
		var fileOffset sql.NullInt64
		var xmlText sql.NullString
		if err := rows.Scan(&occurredAt, &fileName, &fileOffset, &xmlText); err != nil {
			return nil, "", 0, fmt.Errorf("scan deadlock file target row: %w", err)
		}
		var rowFile string
		var rowOffset int64
		if fileName.Valid && fileName.String != "" {
			rowFile = fileName.String
			if fileOffset.Valid {
				rowOffset = fileOffset.Int64
			}
			lastFile, lastOffset = advanceDeadlockCursor(lastFile, lastOffset, rowFile, rowOffset)
		}
		if !xmlText.Valid || strings.TrimSpace(xmlText.String) == "" {
			continue
		}
		out = append(out, rawDeadlockRow{
			occurredAt: occurredAt.UTC(),
			fileName:   rowFile,
			fileOffset: rowOffset,
			xmlReport:  xmlText.String,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, "", 0, fmt.Errorf("deadlock file target rows.Err: %w", err)
	}
	slices.SortFunc(out, func(a, b rawDeadlockRow) int {
		if a.occurredAt.Before(b.occurredAt) {
			return -1
		}
		if a.occurredAt.After(b.occurredAt) {
			return 1
		}
		if a.fileName != b.fileName {
			return strings.Compare(a.fileName, b.fileName)
		}
		if a.fileOffset < b.fileOffset {
			return -1
		}
		if a.fileOffset > b.fileOffset {
			return 1
		}
		return 0
	})
	return out, lastFile, lastOffset, nil
}

func (s SqlServerSnapshotter) queryDeadlocksFromRingBuffer(ctx context.Context, since time.Time) ([]rawDeadlockRow, error) {
	ctx, span := s.tracer.Start(ctx, "queryDeadlocksFromRingBuffer")
	defer span.End()
	var query string
	var queryArgs []any
	if since.IsZero() {
		query, queryArgs = withTraceContext(ctx, `
WITH xe AS (
    SELECT CAST(xet.target_data AS xml) AS target_data
    FROM sys.dm_xe_sessions AS xs
    INNER JOIN sys.dm_xe_session_targets AS xet
        ON xs.address = xet.event_session_address
    WHERE xs.name = N'system_health'
      AND xet.target_name = N'ring_buffer'
)
SELECT
    evt.value('(@timestamp)[1]', 'datetime2(7)') AS occurred_at,
    COALESCE(
        NULLIF(CAST(evt.query('./data/value/deadlock') AS nvarchar(max)), N''),
        evt.value('(./data/value)[1]', 'nvarchar(max)')
    ) AS deadlock_xml
FROM xe
CROSS APPLY xe.target_data.nodes('RingBufferTarget/event[@name="xml_deadlock_report"]') AS T(evt)
ORDER BY occurred_at ASC
OPTION (MAXDOP 1)
`)
	} else {
		query, queryArgs = withTraceContext(ctx, `
WITH xe AS (
    SELECT CAST(xet.target_data AS xml) AS target_data
    FROM sys.dm_xe_sessions AS xs
    INNER JOIN sys.dm_xe_session_targets AS xet
        ON xs.address = xet.event_session_address
    WHERE xs.name = N'system_health'
      AND xet.target_name = N'ring_buffer'
)
SELECT
    evt.value('(@timestamp)[1]', 'datetime2(7)') AS occurred_at,
    COALESCE(
        NULLIF(CAST(evt.query('./data/value/deadlock') AS nvarchar(max)), N''),
        evt.value('(./data/value)[1]', 'nvarchar(max)')
    ) AS deadlock_xml
FROM xe
CROSS APPLY xe.target_data.nodes('RingBufferTarget/event[@name="xml_deadlock_report"]') AS T(evt)
WHERE evt.value('(@timestamp)[1]', 'datetime2(7)') >= CAST(? AS datetime2(7))
ORDER BY occurred_at ASC
OPTION (MAXDOP 1)
`, since.UTC())
	}
	rows, err := s.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, err
	}
	defer func(rows *sql.Rows) {
		_ = rows.Close()
	}(rows)

	var out []rawDeadlockRow
	for rows.Next() {
		var occurredAt time.Time
		var xmlText sql.NullString
		if err := rows.Scan(&occurredAt, &xmlText); err != nil {
			return nil, fmt.Errorf("scan deadlock ring_buffer row: %w", err)
		}
		if !xmlText.Valid || strings.TrimSpace(xmlText.String) == "" {
			continue
		}
		out = append(out, rawDeadlockRow{
			occurredAt: occurredAt.UTC(),
			xmlReport:  xmlText.String,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("deadlock ring_buffer rows.Err: %w", err)
	}
	return out, nil
}

func buildDeadlockReport(ctx context.Context, server common_domain.ServerMeta, occurredAt time.Time, rawXML string) (*common_domain.DeadlockReport, *deadlock.ParsedDeadlock) {
	cleanXML := deadlock.ExtractDeadlockElement(rawXML)
	if cleanXML == "" {
		return nil, nil
	}
	report := &common_domain.DeadlockReport{
		ID:         uuid.NewString(),
		Server:     server,
		OccurredAt: occurredAt.UTC(),
		XMLReport:  cleanXML,
		XMLHash:    deadlock.HashXML(cleanXML),
	}
	parsed, err := deadlock.ParseXML(cleanXML)
	if err != nil {
		slog.WarnContext(ctx, "failed to parse deadlock XML", "server", server.Host, "xml_hash", report.XMLHash, "error", err)
	} else if parsed != nil {
		report.XMLHash = parsed.XMLHash
		report.Fingerprint = parsed.Fingerprint
		report.Pattern = parsed.Diagnosis.Pattern
		report.Databases = parsed.Databases
		report.VictimSPID = parsed.VictimSPID
		report.MaxWaitMs = parsed.MaxWaitMs
		report.ProcessCount = int32(len(parsed.Processes))
		report.ResourceCount = int32(len(parsed.Resources))
	}
	return report, parsed
}

// resolveDeadlockQueryHashes enriches deadlock reports with SQL Server's canonical base64 query_hash
// by batch-looking up distinct execution-stack sql_handle values in sys.dm_exec_query_stats.
// Lookup errors are logged and ignored so deadlock collection never fails due to enrichment.
func (s SqlServerSnapshotter) resolveDeadlockQueryHashes(
	ctx context.Context,
	reports []*common_domain.DeadlockReport,
	parsedList []*deadlock.ParsedDeadlock,
) {
	if len(reports) == 0 || s.db == nil {
		return
	}
	type handleEntry struct {
		hex string
		raw []byte
	}
	seenHandles := make(map[string]struct{})
	handles := make([]handleEntry, 0)
	for _, parsed := range parsedList {
		if parsed == nil {
			continue
		}
		for _, p := range parsed.Processes {
			for _, f := range p.Frames {
				norm, raw, ok := deadlock.NormalizeSQLHandleHex(f.SQLHandle)
				if !ok {
					continue
				}
				if _, dup := seenHandles[norm]; dup {
					continue
				}
				seenHandles[norm] = struct{}{}
				handles = append(handles, handleEntry{hex: norm, raw: raw})
			}
		}
	}
	if len(handles) == 0 {
		return
	}

	ctx, span := s.tracer.Start(ctx, "resolveDeadlockQueryHashes")
	defer span.End()
	span.SetAttributes(attribute.Int("distinct_sql_handles", len(handles)))

	byHandleOffset := make(map[string]string)
	byHandle := make(map[string]string)

	for chunk := range slices.Chunk(handles, 50) {
		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk))
		for i, h := range chunk {
			placeholders[i] = "?"
			args[i] = h.raw
		}
		body := fmt.Sprintf(`
SELECT qs.sql_handle, qs.statement_start_offset, qs.query_hash
FROM sys.dm_exec_query_stats qs
WHERE qs.sql_handle IN (%s)
OPTION (MAXDOP 1)
`, strings.Join(placeholders, ","))
		query, queryArgs := withTraceContext(ctx, body, args...)
		rows, err := s.db.QueryContext(ctx, query, queryArgs...)
		if err != nil {
			slog.WarnContext(ctx, "resolveDeadlockQueryHashes query failed", "server", s.Server.Host, "error", err)
			span.RecordError(err)
			return
		}
		for rows.Next() {
			var rawHandle []byte
			var stmtStart int
			var rawQueryHash []byte
			if scanErr := rows.Scan(&rawHandle, &stmtStart, &rawQueryHash); scanErr != nil {
				continue
			}
			if len(rawHandle) == 0 || len(rawQueryHash) == 0 {
				continue
			}
			normHex := "0x" + strings.ToLower(hex.EncodeToString(rawHandle))
			b64Hash := base64.StdEncoding.EncodeToString(rawQueryHash)
			byHandleOffset[fmt.Sprintf("%s:%d", normHex, stmtStart)] = b64Hash
			if _, exists := byHandle[normHex]; !exists {
				byHandle[normHex] = b64Hash
			}
		}
		_ = rows.Close()
	}

	resolvedTotal := 0
	for i, report := range reports {
		parsed := parsedList[i]
		if report == nil || parsed == nil {
			continue
		}
		frameMap := make(map[string]string)
		uniqHashes := make(map[string]struct{})
		victimHashes := make(map[string]struct{})
		for _, p := range parsed.Processes {
			for _, f := range p.Frames {
				norm, _, ok := deadlock.NormalizeSQLHandleHex(f.SQLHandle)
				if !ok {
					continue
				}
				key := fmt.Sprintf("%s:%d", norm, f.StmtStart)
				qh := byHandleOffset[key]
				if qh == "" {
					qh = byHandle[norm]
				}
				if qh != "" {
					frameMap[key] = qh
					uniqHashes[qh] = struct{}{}
					if p.IsVictim {
						victimHashes[qh] = struct{}{}
					}
				}
			}
		}
		if len(frameMap) > 0 {
			report.FrameQueryHashes = frameMap
			hashes := make([]string, 0, len(uniqHashes))
			for qh := range uniqHashes {
				hashes = append(hashes, qh)
			}
			slices.Sort(hashes)
			report.QueryHashes = hashes
			if len(victimHashes) > 0 {
				vHashes := make([]string, 0, len(victimHashes))
				for qh := range victimHashes {
					vHashes = append(vHashes, qh)
				}
				slices.Sort(vHashes)
				report.VictimQueryHashes = vHashes
			}
			resolvedTotal += len(hashes)
		}
	}
	span.SetAttributes(attribute.Int("resolved_query_hashes", resolvedTotal))
}

func deadlockMatchesDatabases(reportDBs []string, filterDBs []string) bool {
	if len(filterDBs) == 0 || len(reportDBs) == 0 {
		return true
	}
	for _, db := range reportDBs {
		if slices.Contains(filterDBs, db) {
			return true
		}
	}
	return false
}
