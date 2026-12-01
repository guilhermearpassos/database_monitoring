package domain

import (
	"context"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	dbmv1 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/v1"
)

// SnapshotRepository persists decoded samples for a snapshot upload.
// Implementations should be idempotent at least per (snapshotID, seq) to avoid
// duplicates when chunks are retried.
type SnapshotRepository interface {
	// EnsureSnapshot guarantees a row exists for the given snapshot header in the v1 schema.
	// It should upsert target by (host,type) and insert snapshot by external id (f_id) if missing.
	EnsureSnapshot(ctx context.Context, header SnapshotHeader) error
	// SaveSamples stores a chunk worth of samples for the given snapshot id and sequence.
	SaveSamples(ctx context.Context, snapshotID string, seq uint32, samples []*dbmv1.QuerySample) error
	// FinalizeSnapshot performs any finalize bookkeeping. Can be a no-op under v1 schema.
	FinalizeSnapshot(ctx context.Context, snapshotID string) error

	SaveExecutionPlans(ctx context.Context, executionPlan []*common_domain.ExecutionPlan) error
	GetMissingPlans(ctx context.Context, server common_domain.ServerMeta, start time.Time, end time.Time) ([]string, error)
	PurgeSnapshots(ctx context.Context, start time.Time, end time.Time, size int) error
	PurgeAllSnapshots(ctx context.Context) error
	PurgeUnboundedPlans(ctx context.Context, batchSize int) error
	GetUnanalizedPlans(ctx context.Context, size int) ([]*common_domain.ExecutionPlan, error)
	SetPlanAnalisysBatch(ctx context.Context, results []PlanAnalisysBatchResult) error
}
type PlanAnalisysBatchResult struct {
	PlanHandle string
	ServerHost string
	Results    PlanAnalisysResults
}
type PlanAnalisysResults struct {
	MissingIndexes      int
	ImplicitConversions int
	LargeTableScans     int
}

func (r PlanAnalisysResults) HasProblems() bool {
	return r.ImplicitConversions > 0 || r.LargeTableScans > 0 || r.MissingIndexes > 0
}

type QueryMetricsRepository interface {
	StoreQueryMetrics(ctx context.Context, metrics []*common_domain.QueryMetric, serverMeta common_domain.ServerMeta, timestamp time.Time) error
	PurgeQueryMetrics(ctx context.Context, start time.Time, end time.Time, batchSize int) error
	PurgeAllQueryMetrics(ctx context.Context) error
}

type DeadlockRepository interface {
	SaveDeadlocks(ctx context.Context, serverMeta common_domain.ServerMeta, deadlocks []*common_domain.DeadlockReport, cursor *common_domain.DeadlockCursor) (int, error)
	GetDeadlockCursor(ctx context.Context, serverMeta common_domain.ServerMeta) (common_domain.DeadlockCursor, error)
	PurgeDeadlocks(ctx context.Context, start time.Time, end time.Time, batchSize int) error
}
