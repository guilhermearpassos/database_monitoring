package tasks

import (
	"context"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/agent/domain/collector"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/agent/domain/ingestor"
	ingestorv2 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/ingestor/v2"
	"github.com/stretchr/testify/require"
)

type stubPlanSnapshotter struct {
	fetchedPages [][]string
}

func (s *stubPlanSnapshotter) TakeSnapshot(context.Context, []string) (*common_domain.DataBaseSnapshot, error) {
	return nil, nil
}
func (s *stubPlanSnapshotter) CollectQueryMetrics(context.Context, []string) ([]*common_domain.QueryMetric, error) {
	return nil, nil
}
func (s *stubPlanSnapshotter) CollectDeadlocks(_ context.Context, _ []string, cur common_domain.DeadlockCursor) ([]*common_domain.DeadlockReport, common_domain.DeadlockCursor, error) {
	return nil, cur, nil
}
func (s *stubPlanSnapshotter) FetchExecutionPlans(_ context.Context, handles []string) (*collector.ExecPlanChunk, error) {
	page := append([]string(nil), handles...)
	s.fetchedPages = append(s.fetchedPages, page)
	plans := make(map[string]*common_domain.ExecutionPlan, len(handles))
	for _, h := range handles {
		plans[h] = &common_domain.ExecutionPlan{
			PlanHandle: h,
			XmlData:    "<ShowPlanXML/>",
			Server:     common_domain.ServerMeta{Host: "localhost", Type: "mssql"},
		}
	}
	return &collector.ExecPlanChunk{
		Server: common_domain.ServerMeta{Host: "localhost", Type: "mssql"},
		Plans:  plans,
	}, nil
}

type stubPlanIngestorClient struct {
	missingHandles []string
	sentBatches    []int
}

func (c *stubPlanIngestorClient) SendSnapshot(context.Context, *common_domain.DataBaseSnapshot, ingestor.SendOptions) (*ingestorv2.SnapshotUploadResult, error) {
	return nil, nil
}
func (c *stubPlanIngestorClient) SendQueryMetrics(context.Context, []*common_domain.QueryMetric, common_domain.ServerMeta, time.Time) error {
	return nil
}
func (c *stubPlanIngestorClient) GetDeadlockCursor(context.Context, common_domain.ServerMeta) (common_domain.DeadlockCursor, error) {
	return common_domain.DeadlockCursor{}, nil
}
func (c *stubPlanIngestorClient) SendDeadlocks(context.Context, []*common_domain.DeadlockReport, common_domain.ServerMeta, *common_domain.DeadlockCursor) error {
	return nil
}
func (c *stubPlanIngestorClient) GetMissingPlansHandles(context.Context, common_domain.ServerMeta, time.Time, time.Time) ([]string, error) {
	return c.missingHandles, nil
}
func (c *stubPlanIngestorClient) SendExecutionPlans(_ context.Context, plans []*common_domain.ExecutionPlan, _ common_domain.ServerMeta, _ ingestor.SendOptions) (*ingestorv2.ExecutionPlanUploadResult, error) {
	c.sentBatches = append(c.sentBatches, len(plans))
	return &ingestorv2.ExecutionPlanUploadResult{}, nil
}

func TestCollectExecutionPlansTaskDelegatesChunkingToCollectorAndClient(t *testing.T) {
	handles := make([]string, 125)
	for i := range handles {
		handles[i] = fmt.Sprintf("handle-%03d", i)
	}
	ss := &stubPlanSnapshotter{}
	ic := &stubPlanIngestorClient{missingHandles: handles}
	task := NewCollectExecutionPlansTask(
		"localhost",
		common_domain.ServerMeta{Host: "localhost", Type: "mssql"},
		nil,
		10*time.Second,
		30*time.Second,
		ss,
		ic,
		slog.Default(),
	)

	err := task.Run(context.Background())
	require.NoError(t, err)

	// Task hands all 125 handles to FetchExecutionPlans (which chunks SQL retrieval)
	// and all fetched plans to SendExecutionPlans (which chunks gRPC streaming by byte size).
	require.Len(t, ss.fetchedPages, 1)
	require.Len(t, ss.fetchedPages[0], 125)
	require.Equal(t, []int{125}, ic.sentBatches)
}
