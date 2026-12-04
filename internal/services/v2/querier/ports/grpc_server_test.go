package ports

import (
	"context"
	"testing"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/common/custom_errors"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/app"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/domain"
	querierv2 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/querier/v2"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type stubMetricsRepo struct {
	metrics []*common_domain.QueryMetric
}

func (s stubMetricsRepo) ListQueryMetrics(context.Context, time.Time, time.Time, string) ([]*common_domain.QueryMetric, error) {
	return s.metrics, nil
}

func (s stubMetricsRepo) GetQueryMetricsSlice(context.Context, time.Time, time.Time, string, string) ([]*common_domain.QueryMetric, error) {
	return nil, nil
}

func TestListQueryMetricsDatabaseFilter(t *testing.T) {
	now := time.Now().UTC()
	repo := stubMetricsRepo{
		metrics: []*common_domain.QueryMetric{
			{
				QueryHash:         "hash-master",
				Text:              "SELECT 1",
				Database:          common_domain.DataBaseMetadata{DatabaseID: "1", DatabaseName: "master"},
				LastExecutionTime: now,
				Counters:          map[string]int64{"executionCount": 5},
			},
			{
				QueryHash:         "hash-oms",
				Text:              "SELECT 2",
				Database:          common_domain.DataBaseMetadata{DatabaseID: "9", DatabaseName: "retail_oms"},
				LastExecutionTime: now,
				Counters:          map[string]int64{"executionCount": 10},
			},
		},
	}

	application := app.NewApplication(nil, repo, nil)
	srv := NewGRPCServer(application)

	allResp, err := srv.ListQueryMetrics(context.Background(), &querierv2.ListQueryMetricsRequest{
		Start: timestamppb.New(now.Add(-time.Hour)),
		End:   timestamppb.New(now),
		Host:  "localhost",
	})
	if err != nil {
		t.Fatalf("ListQueryMetrics unfiltered failed: %v", err)
	}
	if len(allResp.GetMetrics()) != 2 {
		t.Fatalf("expected 2 unfiltered metrics, got %d", len(allResp.GetMetrics()))
	}

	filteredResp, err := srv.ListQueryMetrics(context.Background(), &querierv2.ListQueryMetricsRequest{
		Start:    timestamppb.New(now.Add(-time.Hour)),
		End:      timestamppb.New(now),
		Host:     "localhost",
		Database: "MASTER",
	})
	if err != nil {
		t.Fatalf("ListQueryMetrics filtered failed: %v", err)
	}
	if len(filteredResp.GetMetrics()) != 1 || filteredResp.GetMetrics()[0].GetDb().GetDatabaseName() != "master" {
		t.Fatalf("expected only master metric, got %+v", filteredResp.GetMetrics())
	}
}

type stubDeadlockRepo struct {
	byID       map[string]*common_domain.DeadlockReport
	lastParams domain.DeadlockListParams
	summary    domain.DeadlocksSummary
}

func (s *stubDeadlockRepo) ListDeadlocks(_ context.Context, params domain.DeadlockListParams) (domain.DeadlockListResult, error) {
	s.lastParams = params
	items := make([]*common_domain.DeadlockReport, 0, len(s.byID))
	for _, r := range s.byID {
		items = append(items, r)
	}
	return domain.DeadlockListResult{
		Deadlocks:  items,
		TotalCount: 42,
		Page:       params.Page,
		PageSize:   params.PageSize,
	}, nil
}

func (s *stubDeadlockRepo) GetDeadlock(_ context.Context, id string) (*common_domain.DeadlockReport, error) {
	if r, ok := s.byID[id]; ok {
		return r, nil
	}
	return nil, custom_errors.NotFoundErr{Message: "deadlock not found"}
}

func (s *stubDeadlockRepo) GetDeadlocksSummary(_ context.Context, params domain.DeadlockListParams) (domain.DeadlocksSummary, error) {
	s.lastParams = params
	return s.summary, nil
}

func TestGetDeadlock(t *testing.T) {
	now := time.Now().UTC()
	repo := &stubDeadlockRepo{
		byID: map[string]*common_domain.DeadlockReport{
			"dl-1": {
				ID:                 "dl-1",
				Server:             common_domain.ServerMeta{Host: "localhost", Type: "mssql"},
				OccurredAt:         now,
				XMLReport:          "<deadlock/>",
				VictimSPID:         "64",
				PatternOccurrences: 7,
			},
		},
		summary: domain.DeadlocksSummary{
			TotalCount:         42,
			DistinctPatterns:   3,
			MaxWaitMs:          4500,
			AvailableDatabases: []string{"OrdersDB"},
			Timeline: []domain.DeadlockTimelineBucket{
				{Timestamp: now, Pattern: "reverse_order", Count: 12},
			},
			TopVictimQueries: []domain.DeadlockVictimQueryStat{
				{QueryHash: "hash-1", Database: "OrdersDB", VictimCount: 10, TotalCount: 14},
			},
		},
	}

	application := app.NewApplication(nil, nil, repo)
	srv := NewGRPCServer(application)

	resp, err := srv.GetDeadlock(context.Background(), &querierv2.GetDeadlockRequest{Id: "dl-1"})
	if err != nil {
		t.Fatalf("GetDeadlock failed: %v", err)
	}
	if resp.GetDeadlock().GetId() != "dl-1" || resp.GetDeadlock().GetVictimSpid() != "64" {
		t.Fatalf("unexpected deadlock response: %+v", resp.GetDeadlock())
	}

	listResp, err := srv.ListDeadlocks(context.Background(), &querierv2.ListDeadlocksRequest{
		Start:     timestamppb.New(now.Add(-time.Hour)),
		End:       timestamppb.New(now),
		Host:      "localhost",
		Page:      2,
		PageSize:  25,
		ViewMode:  "patterns",
		SortField: "occurrences",
		SortDir:   "desc",
	})
	if err != nil {
		t.Fatalf("ListDeadlocks failed: %v", err)
	}
	if listResp.GetTotalCount() != 42 || listResp.GetPage() != 2 || listResp.GetPageSize() != 25 {
		t.Fatalf("unexpected pagination metadata: %+v", listResp)
	}
	if repo.lastParams.ViewMode != "patterns" || repo.lastParams.Page != 2 || repo.lastParams.PageSize != 25 {
		t.Fatalf("unexpected params forwarded to repo: %+v", repo.lastParams)
	}

	sumResp, err := srv.GetDeadlocksSummary(context.Background(), &querierv2.GetDeadlocksSummaryRequest{
		Start: timestamppb.New(now.Add(-time.Hour)),
		End:   timestamppb.New(now),
		Host:  "localhost",
	})
	if err != nil {
		t.Fatalf("GetDeadlocksSummary failed: %v", err)
	}
	if sumResp.GetTotalCount() != 42 || sumResp.GetDistinctPatterns() != 3 || len(sumResp.GetTimeline()) != 1 || len(sumResp.GetTopVictimQueries()) != 1 {
		t.Fatalf("unexpected summary response: %+v", sumResp)
	}

	_, err = srv.GetDeadlock(context.Background(), &querierv2.GetDeadlockRequest{Id: "missing"})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}

	_, err = srv.GetDeadlock(context.Background(), &querierv2.GetDeadlockRequest{Id: "  "})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
}
