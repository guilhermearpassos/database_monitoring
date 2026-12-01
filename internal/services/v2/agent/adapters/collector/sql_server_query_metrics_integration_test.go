package collector

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/jmoiron/sqlx"
	_ "github.com/microsoft/go-mssqldb"
	"go.opentelemetry.io/otel/trace"
)

func openIntegrationMSSQL(t *testing.T) *sqlx.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("SQLSIGHTS_TEST_MSSQL_DSN"))
	if dsn == "" {
		t.Skip("SQLSIGHTS_TEST_MSSQL_DSN not set; skipping SQL Server integration test")
	}
	// Match production config (local/v2.yaml uses driver: "mssql", which supports '?' positional parameters).
	db, err := sqlx.Open("mssql", dsn)
	if err != nil {
		t.Fatalf("open sqlserver: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping sqlserver: %v", err)
	}
	return db
}

func findMetricsByTag(metrics []*common_domain.QueryMetric, needles ...string) []*common_domain.QueryMetric {
	var out []*common_domain.QueryMetric
	for _, m := range metrics {
		matched := true
		for _, needle := range needles {
			if !strings.Contains(m.Text, needle) {
				matched = false
				break
			}
		}
		if matched {
			out = append(out, m)
		}
	}
	return out
}

func TestCollectQueryMetricsIntegration_BaselineAndDelta(t *testing.T) {
	db := openIntegrationMSSQL(t)
	ctx := context.Background()
	ss := NewSqlServerSnapshotter(db, common_domain.ServerMeta{Host: "localhost", Type: "mssql"})

	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("db.Conn: %v", err)
	}
	defer conn.Close()

	// A uniquely named temp table guarantees a unique SQL Server query_hash per test run
	// (SQL Server ignores comments and column aliases when computing query_hash).
	tag := "sqlsights_delta_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	tbl := "#" + tag
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("CREATE TABLE %s (id int NOT NULL); INSERT INTO %s VALUES (1), (2);", tbl, tbl)); err != nil {
		t.Fatalf("create temp table: %v", err)
	}
	q := fmt.Sprintf("SELECT ? AS v, COUNT(*) AS obj_cnt FROM %s WHERE id > ?", tbl)

	runTagged := func(n int) {
		t.Helper()
		for i := 0; i < n; i++ {
			var v, cnt int
			if err := conn.QueryRowContext(ctx, q, i, 0).Scan(&v, &cnt); err != nil {
				t.Fatalf("exec tagged query: %v", err)
			}
		}
	}

	// Execute 2 times -> first CollectQueryMetrics should emit count=2.
	runTagged(2)
	m1, err := ss.CollectQueryMetrics(ctx, nil)
	if err != nil {
		t.Fatalf("CollectQueryMetrics #1: %v", err)
	}
	found1 := findMetricsByTag(m1, "COUNT(*)", tag)
	if len(found1) != 1 {
		t.Fatalf("expected 1 metric for tag %s on first poll, got %d", tag, len(found1))
	}
	got := found1[0]
	if got.Database.DatabaseName != "master" || got.Database.DatabaseID != "1" {
		t.Fatalf("unexpected database metadata: %+v", got.Database)
	}
	if got.QueryHash == "" {
		t.Fatalf("expected non-empty QueryHash")
	}
	if got.Counters["executionCount"] != 2 {
		t.Fatalf("expected executionCount=2, got %d", got.Counters["executionCount"])
	}
	if got.Counters["totalRows"] != 2 {
		t.Fatalf("expected totalRows=2, got %d", got.Counters["totalRows"])
	}
	if got.Counters["totalElapsedTime"] <= 0 {
		t.Fatalf("expected totalElapsedTime > 0, got %d", got.Counters["totalElapsedTime"])
	}
	if got.LastExecutionTime.IsZero() {
		t.Fatalf("expected non-zero LastExecutionTime")
	}

	// Poll again with no new executions -> zero delta must not be emitted.
	m2, err := ss.CollectQueryMetrics(ctx, nil)
	if err != nil {
		t.Fatalf("CollectQueryMetrics #2: %v", err)
	}
	if found2 := findMetricsByTag(m2, "COUNT(*)", tag); len(found2) != 0 {
		t.Fatalf("expected 0 metrics for idle query, got %d (%+v)", len(found2), found2[0].Counters)
	}

	// Execute 3 more times -> delta must be exactly 3.
	runTagged(3)
	m3, err := ss.CollectQueryMetrics(ctx, nil)
	if err != nil {
		t.Fatalf("CollectQueryMetrics #3: %v", err)
	}
	found3 := findMetricsByTag(m3, "COUNT(*)", tag)
	if len(found3) != 1 {
		t.Fatalf("expected 1 metric on third poll, got %d", len(found3))
	}
	if found3[0].Counters["executionCount"] != 3 {
		t.Fatalf("expected delta executionCount=3, got %d", found3[0].Counters["executionCount"])
	}
	if found3[0].Counters["totalRows"] != 3 {
		t.Fatalf("expected delta totalRows=3, got %d", found3[0].Counters["totalRows"])
	}
}

func TestCollectQueryMetricsIntegration_MultiPlanSameQueryHashAggregated(t *testing.T) {
	db := openIntegrationMSSQL(t)
	ctx := context.Background()
	ss := NewSqlServerSnapshotter(db, common_domain.ServerMeta{Host: "localhost", Type: "mssql"})

	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("db.Conn: %v", err)
	}
	defer conn.Close()

	tag := "sqlsights_mp_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	tbl := "#" + tag
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("CREATE TABLE %s (name nvarchar(64) NOT NULL); INSERT INTO %s VALUES (N'x'), (N'y');", tbl, tbl)); err != nil {
		t.Fatalf("create temp table: %v", err)
	}
	// Different sp_executesql parameter lengths (@x nvarchar(10) vs nvarchar(200))
	// compile two distinct plan_handle rows in dm_exec_query_stats that share the exact same query_hash and dbid.
	stmt := fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE name <> @x", tbl)
	execWithParamType := func(paramDef, val string, n int) {
		t.Helper()
		for i := 0; i < n; i++ {
			var cnt int
			if err := conn.QueryRowContext(ctx,
				fmt.Sprintf("EXEC sp_executesql N'%s', N'%s', @x = ?", stmt, paramDef),
				val,
			).Scan(&cnt); err != nil {
				t.Fatalf("sp_executesql (%s): %v", paramDef, err)
			}
		}
	}

	// Plan A: 2 executions, Plan B: 3 executions -> must aggregate into ONE metric with executionCount=5.
	execWithParamType("@x nvarchar(10)", "a", 2)
	execWithParamType("@x nvarchar(200)", "b", 3)

	// Sanity check: confirm SQL Server actually cached >= 2 distinct plan_handles for this query_hash.
	var distinctPlans int
	err = db.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT qs.plan_handle)
		FROM sys.dm_exec_query_stats qs
		CROSS APPLY sys.dm_exec_sql_text(qs.sql_handle) st
		WHERE st.text LIKE ?
		  AND st.text LIKE '%COUNT(*)%'
		  AND st.text NOT LIKE '%dm_exec_query_stats%'
	`, "%"+tag+"%").Scan(&distinctPlans)
	if err != nil {
		t.Fatalf("check distinct plans: %v", err)
	}
	if distinctPlans < 2 {
		t.Fatalf("test setup failed: expected >= 2 distinct plan_handles for %s, got %d", tag, distinctPlans)
	}

	m1, err := ss.CollectQueryMetrics(ctx, nil)
	if err != nil {
		t.Fatalf("CollectQueryMetrics #1: %v", err)
	}
	found1 := findMetricsByTag(m1, "COUNT(*)", tag)
	if len(found1) != 1 {
		t.Fatalf("expected 1 aggregated metric across %d plans, got %d", distinctPlans, len(found1))
	}
	if found1[0].Counters["executionCount"] != 5 {
		t.Fatalf("expected aggregated executionCount=5 (2+3), got %d", found1[0].Counters["executionCount"])
	}

	// Execute 1 more on plan A and 2 more on plan B -> delta must be 3.
	execWithParamType("@x nvarchar(10)", "a", 1)
	execWithParamType("@x nvarchar(200)", "b", 2)

	m2, err := ss.CollectQueryMetrics(ctx, nil)
	if err != nil {
		t.Fatalf("CollectQueryMetrics #2: %v", err)
	}
	found2 := findMetricsByTag(m2, "COUNT(*)", tag)
	if len(found2) != 1 {
		t.Fatalf("expected 1 aggregated metric on delta poll, got %d", len(found2))
	}
	if found2[0].Counters["executionCount"] != 3 {
		t.Fatalf("expected aggregated delta executionCount=3 (1+2), got %d", found2[0].Counters["executionCount"])
	}
}

func TestCollectQueryMetricsIntegration_MultiStatementBatchExtractsStatementText(t *testing.T) {
	db := openIntegrationMSSQL(t)
	ctx := context.Background()
	ss := NewSqlServerSnapshotter(db, common_domain.ServerMeta{Host: "localhost", Type: "mssql"})

	tagA := "sqlsights_ba_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	tagB := "sqlsights_bb_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	batch := fmt.Sprintf("SELECT COUNT(*) AS [%s] FROM sys.databases; SELECT COUNT(*) AS [%s] FROM sys.objects;", tagA, tagB)

	rows, err := db.QueryContext(ctx, batch)
	if err != nil {
		t.Fatalf("exec multi-statement batch: %v", err)
	}
	for {
		for rows.Next() {
		}
		if !rows.NextResultSet() {
			break
		}
	}
	_ = rows.Close()

	metrics, err := ss.CollectQueryMetrics(ctx, nil)
	if err != nil {
		t.Fatalf("CollectQueryMetrics: %v", err)
	}
	foundA := findMetricsByTag(metrics, tagA)
	foundB := findMetricsByTag(metrics, tagB)
	if len(foundA) != 1 || len(foundB) != 1 {
		t.Fatalf("expected 1 metric each for tagA and tagB, got %d and %d", len(foundA), len(foundB))
	}
	if strings.Contains(foundA[0].Text, tagB) {
		t.Fatalf("expected statement A text to be sliced cleanly without statement B, got %q", foundA[0].Text)
	}
	if strings.Contains(foundB[0].Text, tagA) {
		t.Fatalf("expected statement B text to be sliced cleanly without statement A, got %q", foundB[0].Text)
	}
}

func TestCollectQueryMetricsIntegration_MultiDatabaseSameQueryHashSeparated(t *testing.T) {
	db := openIntegrationMSSQL(t)
	ctx := context.Background()
	ss := NewSqlServerSnapshotter(db, common_domain.ServerMeta{Host: "localhost", Type: "mssql"})

	tag := "sqlsights_mdb_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	stmt := fmt.Sprintf("SELECT COUNT(*) AS [%s] FROM sys.objects", tag)

	runInDB := func(dbName string) {
		t.Helper()
		conn, err := db.Conn(ctx)
		if err != nil {
			t.Fatalf("db.Conn: %v", err)
		}
		defer conn.Close()
		if _, err := conn.ExecContext(ctx, fmt.Sprintf("USE [%s]", dbName)); err != nil {
			t.Fatalf("USE %s: %v", dbName, err)
		}
		var cnt int
		if err := conn.QueryRowContext(ctx, stmt).Scan(&cnt); err != nil {
			t.Fatalf("exec in %s: %v", dbName, err)
		}
	}

	runInDB("master")
	runInDB("tempdb")

	metrics, err := ss.CollectQueryMetrics(ctx, nil)
	if err != nil {
		t.Fatalf("CollectQueryMetrics: %v", err)
	}
	found := findMetricsByTag(metrics, tag)
	if len(found) != 2 {
		t.Fatalf("expected 2 separate metrics for master and tempdb, got %d", len(found))
	}
	if found[0].QueryHash != found[1].QueryHash {
		t.Fatalf("expected identical query_hash across databases, got %q vs %q", found[0].QueryHash, found[1].QueryHash)
	}
	seenDBs := map[string]bool{
		found[0].Database.DatabaseName: true,
		found[1].Database.DatabaseName: true,
	}
	if !seenDBs["master"] || !seenDBs["tempdb"] {
		t.Fatalf("expected both master and tempdb in results, got %v", seenDBs)
	}

	// Also verify database filter parameter works properly.
	ss2 := NewSqlServerSnapshotter(db, common_domain.ServerMeta{Host: "localhost", Type: "mssql"})
	onlyTempDB, err := ss2.CollectQueryMetrics(ctx, []string{"tempdb"})
	if err != nil {
		t.Fatalf("CollectQueryMetrics(tempdb): %v", err)
	}
	for _, m := range onlyTempDB {
		if m.Database.DatabaseName != "tempdb" {
			t.Fatalf("expected only tempdb metrics, got %q", m.Database.DatabaseName)
		}
	}
	if got := findMetricsByTag(onlyTempDB, tag); len(got) != 1 {
		t.Fatalf("expected 1 tempdb metric for tag %s, got %d", tag, len(got))
	}
}

func TestCollectQueryMetricsIntegration_ZeroPlanWarningsAndZeroMemoryGrant(t *testing.T) {
	db := openIntegrationMSSQL(t)
	ctx := context.Background()
	ss := NewSqlServerSnapshotter(db, common_domain.ServerMeta{Host: "localhost", Type: "mssql"})

	// Execute CollectQueryMetrics so its plan is compiled and present in SQL Server's plan cache.
	if _, err := ss.CollectQueryMetrics(ctx, nil); err != nil {
		t.Fatalf("CollectQueryMetrics: %v", err)
	}

	var planXML string
	var totalGrantKB int64
	var totalLogicalReads int64
	err := db.QueryRowContext(ctx, `
		SELECT TOP 1
			CAST(qp.query_plan AS nvarchar(max)),
			qs.total_grant_kb,
			qs.total_logical_reads
		FROM sys.dm_exec_query_stats qs
		CROSS APPLY sys.dm_exec_sql_text(qs.sql_handle) st
		CROSS APPLY sys.dm_exec_query_plan(qs.plan_handle) qp
		WHERE st.text LIKE N'%sys.dm_exec_plan_attributes(qs.plan_handle)%'
		  AND st.text NOT LIKE N'%qstats_aggr%'
		  AND st.text NOT LIKE N'%dm_exec_query_plan%'
		ORDER BY qs.last_execution_time DESC
	`).Scan(&planXML, &totalGrantKB, &totalLogicalReads)
	if err != nil {
		t.Fatalf("lookup CollectQueryMetrics plan in cache: %v", err)
	}

	if strings.Contains(planXML, "PlanAffectingConvert") {
		idx := strings.Index(planXML, "PlanAffectingConvert")
		end := idx + 300
		if end > len(planXML) {
			end = len(planXML)
		}
		t.Fatalf("expected 0 PlanAffectingConvert warnings in CollectQueryMetrics plan, found: %s", planXML[idx:end])
	}
	if strings.Contains(planXML, "<MissingIndexes>") {
		t.Fatalf("expected 0 MissingIndexes warnings in CollectQueryMetrics plan")
	}
	if strings.Contains(planXML, "Hash Match") || strings.Contains(planXML, `PhysicalOp="Sort"`) {
		t.Fatalf("expected streaming plan without Hash Match or Sort operators")
	}
	if totalGrantKB != 0 {
		t.Fatalf("expected 0 KB memory grant for CollectQueryMetrics, got %d KB", totalGrantKB)
	}
	t.Logf("CollectQueryMetrics plan verified: 0 PlanAffectingConvert warnings, 0 KB memory grant, %d total logical reads", totalLogicalReads)
}

func TestAgentQueriesTraceContextIntegration(t *testing.T) {
	db := openIntegrationMSSQL(t)
	ss := NewSqlServerSnapshotter(db, common_domain.ServerMeta{Host: "localhost", Type: "mssql"})

	tid, _ := trace.TraceIDFromHex("abcdef0123456789abcdef0123456789")
	sid, _ := trace.SpanIDFromHex("1122334455667788")
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    tid,
		SpanID:     sid,
		TraceFlags: trace.FlagsSampled,
	})
	ctx := trace.ContextWithSpanContext(context.Background(), sc)

	// Verify TakeSnapshot succeeds and captures our packed OTel trace_id on its own session.
	snap, err := ss.TakeSnapshot(ctx, nil)
	if err != nil {
		t.Fatalf("TakeSnapshot: %v", err)
	}
	var foundTracedSelf bool
	var planHandles []string
	for _, sample := range snap.Samples {
		if sample.PlanHandle != "" {
			planHandles = append(planHandles, sample.PlanHandle)
		}
		if sample.Context.IsTraceParent && sample.Context.TraceId == tid.String() {
			foundTracedSelf = true
		}
	}
	if !foundTracedSelf {
		t.Fatalf("expected TakeSnapshot to observe its own packed trace_id %s in CONTEXT_INFO", tid.String())
	}

	// Verify FetchExecutionPlans (batch path), CollectDeadlocks, and CollectQueryMetrics all run cleanly with withTraceContext.
	if len(planHandles) > 0 {
		if _, err := ss.FetchExecutionPlans(ctx, planHandles[:1]); err != nil {
			t.Fatalf("FetchExecutionPlans: %v", err)
		}
	}
	if _, _, err := ss.CollectDeadlocks(ctx, nil, common_domain.DeadlockCursor{LastOccurredAt: time.Now().UTC().Add(-5 * time.Minute)}); err != nil {
		t.Fatalf("CollectDeadlocks: %v", err)
	}
	if _, err := ss.CollectQueryMetrics(ctx, nil); err != nil {
		t.Fatalf("CollectQueryMetrics: %v", err)
	}
}
