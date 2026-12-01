package tasks

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/agent/domain/collector"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/agent/domain/ingestor"
	ingestorv2 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/ingestor/v2"
)

type stubDeadlockSnapshotter struct {
	receivedCursors []common_domain.DeadlockCursor
	reportsToReturn []*common_domain.DeadlockReport
	nextCursor      common_domain.DeadlockCursor
}

func (s *stubDeadlockSnapshotter) TakeSnapshot(context.Context, []string) (*common_domain.DataBaseSnapshot, error) {
	return nil, nil
}
func (s *stubDeadlockSnapshotter) FetchExecutionPlans(context.Context, []string) (*collector.ExecPlanChunk, error) {
	return nil, nil
}
func (s *stubDeadlockSnapshotter) CollectQueryMetrics(context.Context, []string) ([]*common_domain.QueryMetric, error) {
	return nil, nil
}
func (s *stubDeadlockSnapshotter) CollectDeadlocks(_ context.Context, _ []string, cursor common_domain.DeadlockCursor) ([]*common_domain.DeadlockReport, common_domain.DeadlockCursor, error) {
	s.receivedCursors = append(s.receivedCursors, cursor)
	return s.reportsToReturn, s.nextCursor, nil
}

type stubDeadlockIngestorClient struct {
	cursor      common_domain.DeadlockCursor
	sendCalls   int
	lastReports []*common_domain.DeadlockReport
	lastCursor  *common_domain.DeadlockCursor
}

func (c *stubDeadlockIngestorClient) SendSnapshot(context.Context, *common_domain.DataBaseSnapshot, ingestor.SendOptions) (*ingestorv2.SnapshotUploadResult, error) {
	return nil, nil
}
func (c *stubDeadlockIngestorClient) SendExecutionPlans(context.Context, []*common_domain.ExecutionPlan, common_domain.ServerMeta, ingestor.SendOptions) (*ingestorv2.ExecutionPlanUploadResult, error) {
	return nil, nil
}
func (c *stubDeadlockIngestorClient) GetMissingPlansHandles(context.Context, common_domain.ServerMeta, time.Time, time.Time) ([]string, error) {
	return nil, nil
}
func (c *stubDeadlockIngestorClient) SendQueryMetrics(context.Context, []*common_domain.QueryMetric, common_domain.ServerMeta, time.Time) error {
	return nil
}
func (c *stubDeadlockIngestorClient) GetDeadlockCursor(context.Context, common_domain.ServerMeta) (common_domain.DeadlockCursor, error) {
	return c.cursor, nil
}
func (c *stubDeadlockIngestorClient) SendDeadlocks(_ context.Context, deadlocks []*common_domain.DeadlockReport, _ common_domain.ServerMeta, cursor *common_domain.DeadlockCursor) error {
	c.sendCalls++
	c.lastReports = deadlocks
	c.lastCursor = cursor
	if cursor != nil {
		c.cursor = *cursor
	}
	return nil
}

func TestCollectDeadlocksTaskUsesPersistentCursor(t *testing.T) {
	t1 := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 1, 15, 5, 0, 0, time.UTC)

	initialCursor := common_domain.DeadlockCursor{
		FileName:       "system_health_0_1.xel",
		FileOffset:     1024,
		LastOccurredAt: t1,
	}
	advancedCursor := common_domain.DeadlockCursor{
		FileName:       "system_health_0_1.xel",
		FileOffset:     2048,
		LastOccurredAt: t2,
	}

	ic := &stubDeadlockIngestorClient{cursor: initialCursor}
	ss := &stubDeadlockSnapshotter{
		reportsToReturn: []*common_domain.DeadlockReport{{ID: "dl-1", OccurredAt: t2}},
		nextCursor:      advancedCursor,
	}
	task := NewCollectDeadlocksTask("localhost", common_domain.ServerMeta{Host: "localhost", Type: "mssql"}, nil, 30*time.Second, ss, ic, slog.Default())

	// 1. Run with new deadlocks: fetches cursor, sends deadlocks + nextCursor atomically.
	if err := task.Run(context.Background()); err != nil {
		t.Fatalf("Run #1: %v", err)
	}
	if len(ss.receivedCursors) != 1 || !ss.receivedCursors[0].Equal(initialCursor) {
		t.Fatalf("expected snapshotter to receive %+v, got %+v", initialCursor, ss.receivedCursors)
	}
	if ic.sendCalls != 1 || len(ic.lastReports) != 1 || ic.lastCursor == nil || !ic.lastCursor.Equal(advancedCursor) {
		t.Fatalf("expected 1 SendDeadlocks call with advanced cursor %+v, got calls=%d cursor=%+v", advancedCursor, ic.sendCalls, ic.lastCursor)
	}

	// 2. Run with no new deadlocks and unchanged cursor: skips SendDeadlocks.
	ss.reportsToReturn = nil
	ss.nextCursor = advancedCursor
	if err := task.Run(context.Background()); err != nil {
		t.Fatalf("Run #2: %v", err)
	}
	if ic.sendCalls != 1 {
		t.Fatalf("expected no SendDeadlocks call when idle, got %d calls", ic.sendCalls)
	}

	// 3. Run with 0 deadlocks but rollover cursor reset: still persists reset cursor.
	resetCursor := common_domain.DeadlockCursor{
		FileName:       "",
		FileOffset:     0,
		LastOccurredAt: t2,
	}
	ss.nextCursor = resetCursor
	if err := task.Run(context.Background()); err != nil {
		t.Fatalf("Run #3: %v", err)
	}
	if ic.sendCalls != 2 || ic.lastCursor == nil || !ic.lastCursor.Equal(resetCursor) {
		t.Fatalf("expected SendDeadlocks to persist rollover cursor reset, got calls=%d cursor=%+v", ic.sendCalls, ic.lastCursor)
	}
}
