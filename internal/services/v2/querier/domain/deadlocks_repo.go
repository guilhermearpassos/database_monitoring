package domain

import (
	"context"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
)

type DeadlockListParams struct {
	Start     time.Time
	End       time.Time
	Host      string
	Databases []string
	Patterns  []string
	QueryHash string
	Search    string
	ViewMode  string // "events" | "patterns"
	SortField string // "timestamp" | "max_wait_ms" | "pattern" | "occurrences"
	SortDir   string // "asc" | "desc"
	Page      int
	PageSize  int
}

type DeadlockListResult struct {
	Deadlocks  []*common_domain.DeadlockReport
	TotalCount int64
	Page       int
	PageSize   int
}

type DeadlockTimelineBucket struct {
	Timestamp time.Time
	Pattern   string
	Count     int64
}

type DeadlockVictimQueryStat struct {
	QueryHash   string
	Database    string
	VictimCount int64
	TotalCount  int64
}

type DeadlocksSummary struct {
	TotalCount         int64
	DistinctPatterns   int64
	MaxWaitMs          int64
	AvailableDatabases []string
	Timeline           []DeadlockTimelineBucket
	TopVictimQueries   []DeadlockVictimQueryStat
}

type DeadlockRepository interface {
	ListDeadlocks(ctx context.Context, params DeadlockListParams) (DeadlockListResult, error)
	GetDeadlock(ctx context.Context, id string) (*common_domain.DeadlockReport, error)
	GetDeadlocksSummary(ctx context.Context, params DeadlockListParams) (DeadlocksSummary, error)
}
