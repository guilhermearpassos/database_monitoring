package collector

import (
	"context"

	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
)

type Snapshotter interface {
	TakeSnapshot(ctx context.Context, databases []string) (*common_domain.DataBaseSnapshot, error)
	FetchExecutionPlans(ctx context.Context, handles []string) (*ExecPlanChunk, error)
	CollectQueryMetrics(ctx context.Context, databases []string) ([]*common_domain.QueryMetric, error)
	CollectDeadlocks(ctx context.Context, databases []string, cursor common_domain.DeadlockCursor) ([]*common_domain.DeadlockReport, common_domain.DeadlockCursor, error)
}
type ExecPlanChunk struct {
	Plans  map[string]*common_domain.ExecutionPlan
	Server common_domain.ServerMeta
}
