package ports

import (
	"context"
	"testing"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/common/custom_errors"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/app"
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
	byID map[string]*common_domain.DeadlockReport
}

func (s stubDeadlockRepo) ListDeadlocks(context.Context, time.Time, time.Time, string, []string, string) ([]*common_domain.DeadlockReport, error) {
	return nil, nil
}

func (s stubDeadlockRepo) GetDeadlock(_ context.Context, id string) (*common_domain.DeadlockReport, error) {
	if r, ok := s.byID[id]; ok {
		return r, nil
	}
	return nil, custom_errors.NotFoundErr{Message: "deadlock not found"}
}

func TestGetDeadlock(t *testing.T) {
	now := time.Now().UTC()
	repo := stubDeadlockRepo{
		byID: map[string]*common_domain.DeadlockReport{
			"dl-1": {
				ID:         "dl-1",
				Server:     common_domain.ServerMeta{Host: "localhost", Type: "mssql"},
				OccurredAt: now,
				XMLReport:  "<deadlock/>",
				VictimSPID: "64",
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

	_, err = srv.GetDeadlock(context.Background(), &querierv2.GetDeadlockRequest{Id: "missing"})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}

	_, err = srv.GetDeadlock(context.Background(), &querierv2.GetDeadlockRequest{Id: "  "})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
}
