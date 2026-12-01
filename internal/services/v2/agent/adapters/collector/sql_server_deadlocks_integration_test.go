package collector

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/jmoiron/sqlx"
	mssql "github.com/microsoft/go-mssqldb"
)

// triggerSyntheticDeadlock deterministically provokes a SQL Server Error 1205 deadlock
// between two connections using uniquely named tempdb tables and cleans up both tables.
func triggerSyntheticDeadlock(t *testing.T, db *sqlx.DB, tag string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	tblA := fmt.Sprintf("tempdb.dbo.sqlsights_dl_a_%s", tag)
	tblB := fmt.Sprintf("tempdb.dbo.sqlsights_dl_b_%s", tag)

	if _, err := db.ExecContext(ctx, fmt.Sprintf(`
		CREATE TABLE %s (id int PRIMARY KEY, v int NOT NULL);
		CREATE TABLE %s (id int PRIMARY KEY, v int NOT NULL);
		INSERT INTO %s VALUES (1, 0);
		INSERT INTO %s VALUES (1, 0);
	`, tblA, tblB, tblA, tblB)); err != nil {
		t.Fatalf("create deadlock test tables: %v", err)
	}
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanCancel()
		_, _ = db.ExecContext(cleanCtx, fmt.Sprintf("DROP TABLE IF EXISTS %s; DROP TABLE IF EXISTS %s;", tblA, tblB))
	})

	tx1, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx1: %v", err)
	}
	defer func() { _ = tx1.Rollback() }()

	tx2, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx2: %v", err)
	}
	defer func() { _ = tx2.Rollback() }()

	if _, err := tx1.ExecContext(ctx, fmt.Sprintf("UPDATE %s SET v = 1 WHERE id = 1", tblA)); err != nil {
		t.Fatalf("tx1 lock tblA: %v", err)
	}
	if _, err := tx2.ExecContext(ctx, fmt.Sprintf("UPDATE %s SET v = 1 WHERE id = 1", tblB)); err != nil {
		t.Fatalf("tx2 lock tblB: %v", err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, e := tx1.ExecContext(ctx, fmt.Sprintf("UPDATE %s SET v = 2 WHERE id = 1", tblB))
		errCh <- e
	}()
	go func() {
		defer wg.Done()
		_, e := tx2.ExecContext(ctx, fmt.Sprintf("UPDATE %s SET v = 2 WHERE id = 1", tblA))
		errCh <- e
	}()
	wg.Wait()
	close(errCh)

	saw1205 := false
	for e := range errCh {
		if e == nil {
			continue
		}
		var sqlErr mssql.Error
		if (errors.As(e, &sqlErr) && sqlErr.Number == 1205) || strings.Contains(e.Error(), "1205") || strings.Contains(strings.ToLower(e.Error()), "deadlock victim") {
			saw1205 = true
		}
	}
	if !saw1205 {
		t.Fatalf("expected SQL Server Error 1205 deadlock for tag %s", tag)
	}
	_ = tx1.Rollback()
	_ = tx2.Rollback()
}

type groundTruthDeadlock struct {
	occurredAt time.Time
	fileName   string
	fileOffset int64
}

// readUnfilteredFileTargetDeadlocks reads xml_deadlock_report metadata without any
// timestamp_utc WHERE clause so tests have ground truth to catch TVF predicate bugs.
func readUnfilteredFileTargetDeadlocks(t *testing.T, ctx context.Context, db *sqlx.DB) []groundTruthDeadlock {
	t.Helper()
	rows, err := db.QueryContext(ctx, `
		SELECT
			CAST(timestamp_utc AS datetime2(7)) AS occurred_at,
			file_name,
			file_offset
		FROM sys.fn_xe_file_target_read_file(N'system_health*.xel', NULL, NULL, NULL)
		WHERE object_name = 'xml_deadlock_report'
		OPTION (MAXDOP 1)
	`)
	if err != nil {
		t.Fatalf("unfiltered fn_xe_file_target_read_file: %v", err)
	}
	defer rows.Close()

	var out []groundTruthDeadlock
	for rows.Next() {
		var r groundTruthDeadlock
		if err := rows.Scan(&r.occurredAt, &r.fileName, &r.fileOffset); err != nil {
			t.Fatalf("scan ground truth deadlock: %v", err)
		}
		r.occurredAt = r.occurredAt.UTC()
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("ground truth rows.Err: %v", err)
	}
	return out
}

func TestCollectDeadlocksIntegration_FileTargetAndIncrementalCursor(t *testing.T) {
	db := openIntegrationMSSQL(t)
	ctx := context.Background()
	ss := NewSqlServerSnapshotter(db, common_domain.ServerMeta{Host: "localhost", Type: "mssql"})

	// Verify system_health event_file target is active on this SQL Server instance.
	var hasFileTarget int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM sys.dm_xe_sessions xs
		INNER JOIN sys.dm_xe_session_targets xet ON xs.address = xet.event_session_address
		WHERE xs.name = N'system_health' AND xet.target_name = N'event_file'
	`).Scan(&hasFileTarget); err != nil {
		t.Fatalf("check system_health event_file target: %v", err)
	}
	if hasFileTarget == 0 {
		t.Skip("system_health event_file target is not enabled on this SQL Server instance")
	}

	// Ensure at least 2 deadlock rows exist in system_health*.xel so we can test both
	// cold-start timestamp filtering and incremental (file_name, file_offset) cursoring.
	truth := readUnfilteredFileTargetDeadlocks(t, ctx, db)
	if len(truth) < 2 {
		var dispatchLatencyMs int
		_ = db.QueryRowContext(ctx, `SELECT max_dispatch_latency FROM sys.server_event_sessions WHERE name = N'system_health'`).Scan(&dispatchLatencyMs)
		waitBudget := time.Duration(dispatchLatencyMs)*time.Millisecond + 15*time.Second
		if waitBudget < 30*time.Second {
			waitBudget = 30 * time.Second
		}
		needed := 2 - len(truth)
		for i := 0; i < needed; i++ {
			triggerSyntheticDeadlock(t, db, strings.ReplaceAll(uuid.NewString(), "-", "")[:12])
		}
		deadline := time.Now().Add(waitBudget)
		for time.Now().Before(deadline) {
			truth = readUnfilteredFileTargetDeadlocks(t, ctx, db)
			if len(truth) >= 2 {
				break
			}
			time.Sleep(1 * time.Second)
		}
		if len(truth) < 2 {
			t.Fatalf("expected >= 2 deadlock rows in system_health*.xel after triggering synthetic deadlocks, got %d", len(truth))
		}
	}

	// Pick a cutoff window that covers the latest deadlocks in system_health*.xel.
	latest := truth[len(truth)-1]
	prev := truth[len(truth)-2]
	since := prev.occurredAt.Add(-1 * time.Second)

	expectedInWindow := 0
	for _, r := range truth {
		if !r.occurredAt.Before(since) {
			expectedInWindow++
		}
	}
	if expectedInWindow < 2 {
		t.Fatalf("expected at least 2 ground-truth deadlocks >= %s, got %d", since, expectedInWindow)
	}

	// 1. Direct file-target query with timestamp_utc filter MUST match ground truth
	// (catches SQL Server's broken TVF timestamp_utc pushdown that silently returns 0 rows).
	rawRows, nextFile, nextOffset, err := ss.queryDeadlocksFromFileTarget(ctx, "", 0, since)
	if err != nil {
		t.Fatalf("queryDeadlocksFromFileTarget cold start: %v", err)
	}
	if len(rawRows) < expectedInWindow {
		t.Fatalf("queryDeadlocksFromFileTarget returned %d rows, expected >= %d (ground truth >= %s); possible timestamp_utc filter regression", len(rawRows), expectedInWindow, since)
	}
	if nextFile == "" || nextOffset <= 0 {
		t.Fatalf("expected non-empty file target cursor, got file=%q offset=%d", nextFile, nextOffset)
	}
	for _, rr := range rawRows {
		if rr.occurredAt.Before(since) {
			t.Fatalf("returned row occurredAt %s is before cutoff %s", rr.occurredAt, since)
		}
	}

	// 2. Incremental resume from prev's (file_name, file_offset) MUST return latest and skip rows <= prev.
	incRows, incFile, incOffset, err := ss.queryDeadlocksFromFileTarget(ctx, prev.fileName, prev.fileOffset, since)
	if err != nil {
		t.Fatalf("queryDeadlocksFromFileTarget incremental: %v", err)
	}
	foundLatest := false
	for _, rr := range incRows {
		if rr.fileName == prev.fileName && rr.fileOffset == prev.fileOffset {
			t.Fatalf("incremental cursor unexpectedly re-returned cursor row (%s, %d)", prev.fileName, prev.fileOffset)
		}
		if rr.fileName == latest.fileName && rr.fileOffset == latest.fileOffset {
			foundLatest = true
		}
	}
	if !foundLatest {
		t.Fatalf("incremental cursor from (%s, %d) missed latest deadlock (%s, %d); got %d rows",
			prev.fileName, prev.fileOffset, latest.fileName, latest.fileOffset, len(incRows))
	}
	if incFile != latest.fileName || incOffset < latest.fileOffset {
		t.Fatalf("expected incremental cursor >= (%s, %d), got (%s, %d)", latest.fileName, latest.fileOffset, incFile, incOffset)
	}

	// 3. End-to-end stateless CollectDeadlocks starting from prev's cursor populates parsed reports
	// and returns an advanced event_file cursor without mutating any in-memory state.
	startCursor := common_domain.DeadlockCursor{
		FileName:       prev.fileName,
		FileOffset:     prev.fileOffset,
		LastOccurredAt: since,
	}

	reports1, nextCursor, err := ss.CollectDeadlocks(ctx, nil, startCursor)
	if err != nil {
		t.Fatalf("CollectDeadlocks #1: %v", err)
	}
	if len(reports1) == 0 {
		t.Fatalf("CollectDeadlocks #1 returned 0 reports when latest deadlock (%s, %d) was pending", latest.fileName, latest.fileOffset)
	}
	r := reports1[len(reports1)-1]
	if r.XMLHash == "" || r.Fingerprint == "" || r.Pattern == "" {
		t.Fatalf("expected parsed deadlock metadata, got hash=%q fingerprint=%q pattern=%q", r.XMLHash, r.Fingerprint, r.Pattern)
	}
	if r.VictimSPID == "" || r.ProcessCount < 2 {
		t.Fatalf("expected non-empty VictimSPID and ProcessCount >= 2, got victim=%q processes=%d", r.VictimSPID, r.ProcessCount)
	}
	if nextCursor.FileName == prev.fileName && nextCursor.FileOffset == prev.fileOffset {
		t.Fatalf("expected nextCursor to advance past (%s, %d)", prev.fileName, prev.fileOffset)
	}

	// 4. Immediately calling CollectDeadlocks again with nextCursor must not re-emit the already-consumed deadlock.
	seenHashes := make(map[string]struct{}, len(reports1))
	for _, rep := range reports1 {
		seenHashes[rep.OccurredAt.UTC().Format(time.RFC3339Nano)+"|"+rep.XMLHash] = struct{}{}
	}
	reports2, _, err := ss.CollectDeadlocks(ctx, nil, nextCursor)
	if err != nil {
		t.Fatalf("CollectDeadlocks #2: %v", err)
	}
	for _, rep := range reports2 {
		k := rep.OccurredAt.UTC().Format(time.RFC3339Nano) + "|" + rep.XMLHash
		if _, dup := seenHashes[k]; dup {
			t.Fatalf("CollectDeadlocks #2 unexpectedly re-emitted deadlock %s", k)
		}
	}

	// 5. Verify ring_buffer fallback query executes cleanly with CAST(? AS datetime2(7)).
	if _, err := ss.queryDeadlocksFromRingBuffer(ctx, since); err != nil {
		t.Fatalf("queryDeadlocksFromRingBuffer: %v", err)
	}
}

func TestCollectDeadlocksIntegration_FileTargetShowplanHasNoWarnings(t *testing.T) {
	db := openIntegrationMSSQL(t)
	ctx := context.Background()

	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("db.Conn: %v", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "SET STATISTICS XML ON"); err != nil {
		t.Fatalf("SET STATISTICS XML ON: %v", err)
	}
	defer func() { _, _ = conn.ExecContext(ctx, "SET STATISTICS XML OFF") }()

	since := time.Now().UTC().Add(-1 * time.Hour)
	rows, err := conn.QueryContext(ctx, `
SELECT
    CAST(timestamp_utc AS datetime2(7)) AS occurred_at,
    file_name,
    file_offset,
    event_data AS deadlock_xml
FROM sys.fn_xe_file_target_read_file(N'system_health*.xel', NULL, NULLIF(?, N''), ?)
WHERE object_name = 'xml_deadlock_report'
  AND CAST(timestamp_utc AS datetime2(7)) >= CAST(? AS datetime2(7))
OPTION (MAXDOP 1)
`, mssql.NVarCharMax(""), sql.NullInt64{Valid: false}, since)
	if err != nil {
		t.Fatalf("query with STATISTICS XML: %v", err)
	}
	defer rows.Close()

	for rows.Next() {
	}
	var xmlPlan string
	for rows.NextResultSet() {
		for rows.Next() {
			var s string
			if scanErr := rows.Scan(&s); scanErr == nil && strings.Contains(s, "<ShowPlanXML") {
				xmlPlan = s
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows.Err: %v", err)
	}
	if xmlPlan == "" {
		t.Fatalf("expected ShowPlanXML output from SET STATISTICS XML ON")
	}
	if strings.Contains(xmlPlan, "<Warnings") {
		t.Fatalf("unexpected execution plan warning in deadlock file target query:\n%s", xmlPlan)
	}
	if strings.Contains(xmlPlan, "PlanAffectingConvert") {
		t.Fatalf("unexpected PlanAffectingConvert in deadlock file target query:\n%s", xmlPlan)
	}
}
