package query

import (
	"context"
	"errors"
	"fmt"

	"github.com/guilhermearpassos/database-monitoring/internal/common/custom_errors"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain/converters"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/ingester/ports/tasks/parsers"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/domain"
	querierv2 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/querier/v2"
	dbmv1 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/v1"
	"go.opentelemetry.io/otel"
)

type GetQuerySampleDetailsHandler struct {
	repo domain.SampleRepository
}

func NewGetQuerySampleDetailsHandler(repo domain.SampleRepository) GetQuerySampleDetailsHandler {
	return GetQuerySampleDetailsHandler{repo: repo}
}
func (h *GetQuerySampleDetailsHandler) Handle(ctx context.Context, snapID string, sampleID string) (*querierv2.GetSampleDetailsResponse, error) {
	tracer := otel.Tracer("GetQuerySampleDetails")
	ctx, span := tracer.Start(ctx, "GetQuerySampleDetails")
	defer span.End()

	snap, err := h.repo.GetSnapshot(ctx, snapID)
	if err != nil {
		return nil, fmt.Errorf("get snapshot %s error: %w", snapID, err)
	}
	_, bcSpan := tracer.Start(ctx, "BuildBlockingChain")
	sampleMap := make(map[string][]*common_domain.QuerySample, len(snap.Samples))
	var baseQuery *common_domain.QuerySample
	found := false
	for _, sample := range snap.Samples {
		if sample.Id == sampleID {
			found = true
			baseQuery = sample
		}
		if _, ok := sampleMap[sample.Session.SessionID]; ok {
			sampleMap[sample.Session.SessionID] = append(sampleMap[sample.Session.SessionID], sample)
		} else {
			sampleMap[sample.Session.SessionID] = []*common_domain.QuerySample{sample}
		}
	}
	if !found || baseQuery == nil {
		bcSpan.End()
		return nil, custom_errors.NotFoundErr{Message: fmt.Sprintf("sample %s not found on %s", sampleID, snapID)}
	}
	roots := make([]string, 0)
	if baseQuery.IsBlocked {
		traveled := make(map[string]struct{}, 0)
		roots2 := h.searchForRoot(sampleMap, baseQuery, traveled)
		roots = append(roots, roots2...)
	}
	if baseQuery.IsBlocker && !baseQuery.IsBlocked {
		roots = append(roots, baseQuery.Session.SessionID)
	}
	participants := make([]*querierv2.BlockChain_BlockingNode, 0, len(roots))
	traveled := make(map[string]struct{}, 0)
	for _, root := range roots {
		if node := h.buildblockNode(sampleMap, root, traveled); node != nil {
			participants = append(participants, node)
		}
	}
	bcSpan.End()
	planFound := false
	var plan *common_domain.ExecutionPlan
	if baseQuery.PlanHandle != "" {
		plan, err = h.repo.GetExecutionPlan(ctx, baseQuery.PlanHandle, snap.SnapInfo.Server)
		if err != nil {
			if !errors.As(err, &custom_errors.NotFoundErr{}) {
				return nil, fmt.Errorf("get snapshot %s error: %w", snapID, err)
			}
		} else {
			planFound = true
		}
	}
	var protoParsedPlan *dbmv1.ParsedExecutionPlan
	if planFound {
		_, parseSpan := tracer.Start(ctx, "ParseExecutionPlan")
		parsedPlan, err2 := parsers.ParseExecutionPlan(plan.XmlData)
		if err2 != nil {
			parseSpan.RecordError(err2)
			parseSpan.End()
			return nil, fmt.Errorf("parse execution plan error: %w", err2)
		}
		protoParsedPlan, err = parsers.PlanToProto(plan.PlanHandle, common_domain.ServerMeta{
			Host: snap.SnapInfo.Server.Host,
			Type: snap.SnapInfo.Server.Type,
		}, parsedPlan)
		if err != nil {
			parseSpan.RecordError(err)
			parseSpan.End()
			return nil, fmt.Errorf("parsed execution to proto: %w", err)
		}
		parseSpan.End()
	}

	return &querierv2.GetSampleDetailsResponse{
		QuerySample: converters.SampleToProto(baseQuery),
		ParsedPlan:  protoParsedPlan,
		BlockChain:  &querierv2.BlockChain{Roots: participants},
	}, nil

}

func (h *GetQuerySampleDetailsHandler) searchForRoot(sampleMap map[string][]*common_domain.QuerySample, currentQuery *common_domain.QuerySample, traveled map[string]struct{}) []string {

	traveled[currentQuery.Session.SessionID] = struct{}{}
	roots2 := make([]string, 0)
	if !currentQuery.IsBlocked {

		roots2 = append(roots2, currentQuery.Session.SessionID)

		return roots2
	}
	blockingSessionSamples, ok := sampleMap[currentQuery.Block.BlockedBy]
	if !ok {
		roots2 = append(roots2, currentQuery.Session.SessionID)
	}
	for _, blockingSessionSample := range blockingSessionSamples {
		if _, tok := traveled[blockingSessionSample.Session.SessionID]; tok {
			roots2 = append(roots2, blockingSessionSample.Session.SessionID)
			continue
		}
		root := h.searchForRoot(sampleMap, blockingSessionSample, traveled)
		roots2 = append(roots2, root...)
	}
	return roots2
}

func (h *GetQuerySampleDetailsHandler) buildblockNode(sampleMap map[string][]*common_domain.QuerySample, sessionID string, traveled map[string]struct{}) *querierv2.BlockChain_BlockingNode {
	if _, ok := traveled[sessionID]; ok {
		return nil
	}
	traveled[sessionID] = struct{}{}
	samplesForSession, ok := sampleMap[sessionID]
	if !ok {
		return nil
	}
	sample := samplesForSession[0]
	childNodes := make([]*querierv2.BlockChain_BlockingNode, 0, len(sample.Block.BlockedSessions))
	for _, s := range sample.Block.BlockedSessions {
		node := h.buildblockNode(sampleMap, s, traveled)
		if node == nil {
			continue
		}
		childNodes = append(childNodes, node)
	}
	return &querierv2.BlockChain_BlockingNode{
		QuerySample: converters.SampleToProto(sample),
		ChildNodes:  childNodes,
	}
}
