package query

import (
	"context"
	"fmt"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/ingester/ports/tasks/parsers"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/domain"
	dbmv1 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/v1"
	"go.opentelemetry.io/otel"
)

type ListQueryPlansHandler struct {
	repo domain.QueryProfileRepository
}

func NewListQueryPlansHandler(repo domain.QueryProfileRepository) ListQueryPlansHandler {
	return ListQueryPlansHandler{repo: repo}
}

func (h ListQueryPlansHandler) Handle(ctx context.Context, start, end time.Time, serverID, queryHash string) ([]domain.QueryPlanSummary, error) {
	if h.repo == nil {
		return []domain.QueryPlanSummary{}, nil
	}
	return h.repo.ListQueryPlans(ctx, start, end, serverID, queryHash)
}

type GetParsedExecutionPlanHandler struct {
	repo domain.SampleRepository
}

func NewGetParsedExecutionPlanHandler(repo domain.SampleRepository) GetParsedExecutionPlanHandler {
	return GetParsedExecutionPlanHandler{repo: repo}
}

func (h GetParsedExecutionPlanHandler) Handle(ctx context.Context, serverHost, planHandle string, includeRawXML bool) (*dbmv1.ParsedExecutionPlan, error) {
	tracer := otel.Tracer("GetParsedExecutionPlan")
	ctx, span := tracer.Start(ctx, "GetParsedExecutionPlan")
	defer span.End()

	plan, err := h.repo.GetExecutionPlan(ctx, planHandle, common_domain.ServerMeta{Host: serverHost, Type: "mssql"})
	if err != nil {
		return nil, err
	}

	_, parseSpan := tracer.Start(ctx, "ParseExecutionPlan")
	parsed, err := parsers.ParseExecutionPlan(plan.XmlData)
	if err != nil {
		parseSpan.RecordError(err)
		parseSpan.End()
		return nil, fmt.Errorf("parse execution plan: %w", err)
	}
	protoPlan, err := parsers.PlanToProto(plan.PlanHandle, plan.Server, parsed)
	parseSpan.End()
	if err != nil {
		return nil, fmt.Errorf("plan to proto: %w", err)
	}
	if !includeRawXML && protoPlan.GetPlan() != nil {
		protoPlan.Plan.XmlPlan = ""
	}
	return protoPlan, nil
}

type ListQuerySamplesByHashHandler struct {
	repo domain.QueryProfileRepository
}

func NewListQuerySamplesByHashHandler(repo domain.QueryProfileRepository) ListQuerySamplesByHashHandler {
	return ListQuerySamplesByHashHandler{repo: repo}
}

func (h ListQuerySamplesByHashHandler) Handle(ctx context.Context, start, end time.Time, serverID, queryHash, planHandle string, limit int) (domain.QuerySamplesByHashResult, error) {
	if h.repo == nil {
		return domain.QuerySamplesByHashResult{}, nil
	}
	return h.repo.ListQuerySamplesByHash(ctx, start, end, serverID, queryHash, planHandle, limit)
}
