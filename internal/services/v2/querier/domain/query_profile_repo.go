package domain

import (
	"context"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
)

type QueryPlanSummary struct {
	PlanHandle          string
	QueryPlanHash       string
	FirstSeen           time.Time
	LastSeen            time.Time
	SampleCount         int64
	HasXML              bool
	Analyzed            bool
	MissingIndexes      int32
	ImplicitConversions int32
	LargeTableScans     int32
	HasProblems         bool
	ExecutionCount      int64
	TotalWorkerTime     int64
	TotalElapsedTime    int64
	TotalLogicalReads   int64
	TotalSpills         int64
	TotalGrantKb        int64
	TotalUsedGrantKb    int64
	TotalDop            int64
}

type QueryWaitEventStat struct {
	WaitType    string
	SampleCount int64
	TotalWaitMs int64
}

type QueryCallerStat struct {
	ProgramName    string
	LoginName      string
	HostName       string
	DatabaseName   string
	PlanHandles    []string
	SampleCount    int64
	TotalElapsedMs int64
}

type QuerySamplesByHashResult struct {
	Samples      []*common_domain.QuerySample
	WaitEvents   []QueryWaitEventStat
	Callers      []QueryCallerStat
	TotalSamples int64
}

type QueryProfileRepository interface {
	ListQueryPlans(ctx context.Context, start, end time.Time, serverID, queryHash string) ([]QueryPlanSummary, error)
	ListQuerySamplesByHash(ctx context.Context, start, end time.Time, serverID, queryHash, planHandle string, limit int) (QuerySamplesByHashResult, error)
}
