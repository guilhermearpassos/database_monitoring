package ports

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/common/custom_errors"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain/converters"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/ingester/ports/tasks/parsers"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/app"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/app/query"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/querier/domain"
	querierv2 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/querier/v2"
	dbmv1 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/v1"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type GRPCServer struct {
	querierv2.UnimplementedQuerierAPIServer
	app    *app.Application
	tracer trace.Tracer
}

func NewGRPCServer(app *app.Application) GRPCServer {
	return GRPCServer{app: app,
		tracer: otel.Tracer("grpc-server"),
	}
}

func (s GRPCServer) ListPlansWithIssues(ctx context.Context, in *querierv2.ListPlansWithIssuesRequest) (*querierv2.ListPlansWithIssuesResponse, error) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("request.start", in.GetStart().AsTime().Format(time.RFC3339)),
		attribute.String("request.end", in.GetEnd().AsTime().Format(time.RFC3339)),
		attribute.String("request.server", in.GetHost()),
		attribute.StringSlice("request.databases", in.GetDatabases()),
		attribute.Int("request.page_size", int(in.GetPageSize())),
		attribute.Int("request.page_number", int(in.GetPageNumber())),
	)
	ret, err := s.app.Queries.ListPlansWithIssues.Handle(ctx, query.ListPlansWithIssuesQuery{
		Start:      in.GetStart().AsTime(),
		End:        in.GetEnd().AsTime(),
		ServerID:   in.GetHost(),
		Databases:  in.GetDatabases(),
		PageNumber: int(in.GetPageNumber()),
		PageSize:   int(in.GetPageSize()),
	})
	if err != nil {
		return nil, fmt.Errorf("list plans with issues: %w", err)
	}
	span.SetAttributes(
		attribute.Int("response.count", len(ret)),
	)
	protoRet := make([]*querierv2.PlansWithIssues, len(ret))
	for i, r := range ret {
		planHandle := ""
		if r.Sample != nil {
			planHandle = r.Sample.PlanHandle
		}
		protoPlan, err := parsers.PlanToProto(planHandle, common_domain.ServerMeta{Host: in.GetHost()}, r.ParsedPlan)
		if err != nil {
			return nil, fmt.Errorf("parsed plan to proto: %w", err)
		}
		protoRet[i] = &querierv2.PlansWithIssues{
			ParsedPlan:       protoPlan,
			LatestSample:     converters.SampleToProto(r.Sample),
			IssueCount:       int32(r.IssueCount),
			RelatedLockCount: int32(r.LockCount),
			Occurrences:      int32(r.Occurrences),
			IssueTag:         r.IssueTags,
		}
	}
	return &querierv2.ListPlansWithIssuesResponse{Plans: protoRet}, nil
}

func (s GRPCServer) ListSnapshotSummaries(ctx context.Context, in *querierv2.ListSnapshotSummariesRequest) (*querierv2.ListSnapshotSummariesResponse, error) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("request.start", in.Start.AsTime().Format(time.RFC3339)),
		attribute.String("request.end", in.End.AsTime().Format(time.RFC3339)),
		attribute.String("request.server", in.Server),
	)

	resp, err := s.app.Queries.ListSnapshotSummaries.Handle(ctx, query.SnapshotSummariesQuery{
		Start:      in.Start.AsTime(),
		End:        in.End.AsTime(),
		DatabaseID: "",
		ServerID:   in.Server,
	})
	if err != nil {
		return nil, fmt.Errorf("listing snapshot summaries: %w", err)
	}
	protoSnaps := make([]*querierv2.SnapshotSummary, len(resp))
	for i, snap := range resp {
		protoSnaps[i] = SnapSummaryToProto(&snap)
	}

	span.SetAttributes(attribute.Int("response.summaries_count", len(protoSnaps)))
	return &querierv2.ListSnapshotSummariesResponse{SnapSummaries: protoSnaps}, nil
}

func (s GRPCServer) ListServerSummary(ctx context.Context, request *querierv2.ListServerSummaryRequest) (*querierv2.ListServerSummaryResponse, error) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("request.start", request.Start.AsTime().Format(time.RFC3339)),
		attribute.String("request.end", request.End.AsTime().Format(time.RFC3339)),
	)

	resp, err := s.app.Queries.ListServerSummary.Handle(ctx, request.Start.AsTime(), request.End.AsTime())
	if err != nil {
		return nil, err
	}
	protoServers := make([]*querierv2.ServerSummary, len(resp))
	for i, srv := range resp {
		protoServers[i] = &querierv2.ServerSummary{
			Name:                   srv.Name,
			Type:                   srv.Type,
			Connections:            int32(srv.Connections),
			RequestRate:            srv.RequestRate,
			ConnectionsByWaitGroup: srv.ConnsByWaitGroup,
		}
	}

	span.SetAttributes(attribute.Int("response.servers_count", len(protoServers)))
	return &querierv2.ListServerSummaryResponse{Servers: protoServers}, nil
}

func (s GRPCServer) GetSnapshot(ctx context.Context, request *querierv2.GetSnapshotRequest) (*querierv2.GetSnapshotResponse, error) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("request.id", request.Id),
	)

	snap, err := s.app.Queries.GetSnapshot.Handle(ctx, request.Id)
	if err != nil {
		return nil, err
	}
	return &querierv2.GetSnapshotResponse{Snapshot: converters.DatabaseSnapshotToProto(&snap)}, nil
}

func SnapSummaryToProto(summary *common_domain.SnapshotSummary) *querierv2.SnapshotSummary {
	return &querierv2.SnapshotSummary{
		Id:                     summary.ID,
		Timestamp:              timestamppb.New(summary.Timestamp),
		Server:                 &dbmv1.ServerMetadata{Host: summary.Server.Host, Type: summary.Server.Type},
		ConnectionsByWaitEvent: summary.ConnsByWaitType,
		TimeMsByWaitEvent:      summary.TimeMsByWaitType,
		Connections:            int32(summary.Connections),
		Waiters:                int32(summary.Waiters),
		Blockers:               int32(summary.Blockers),
		WaitDuration:           summary.WaitDuration,
		AvgDuration:            summary.AvgDuration,
		MaxDuration:            summary.MaxDuration,
	}
}

func (s GRPCServer) GetSampleDetails(ctx context.Context, in *querierv2.GetSampleDetailsRequest) (*querierv2.GetSampleDetailsResponse, error) {

	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("request.snap_id", in.GetSnapId()),
		attribute.String("request.sample_id", in.SampleId),
	)

	resp, err := s.app.Queries.GetQuerySampleDetails.Handle(ctx, in.GetSnapId(), in.SampleId)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func (s GRPCServer) ListQueryMetrics(ctx context.Context, in *querierv2.ListQueryMetricsRequest) (*querierv2.ListQueryMetricsResponse, error) {
	resp, err := s.app.Queries.ListQueryMetrics.Handle(ctx, in.Start.AsTime(), in.End.AsTime(), in.Host)
	if err != nil {
		return nil, err
	}
	dbFilter := strings.TrimSpace(in.GetDatabase())
	ret := make([]*dbmv1.QueryMetric, 0, len(resp))
	for _, metric := range resp {
		if dbFilter != "" && !strings.EqualFold(metric.Database.DatabaseName, dbFilter) {
			continue
		}
		protoMetric, err2 := converters.QueryMetricToProto(metric)
		if err2 != nil {
			return nil, err2
		}
		ret = append(ret, protoMetric)
	}

	return &querierv2.ListQueryMetricsResponse{Metrics: ret}, nil
}

func (s GRPCServer) GetQueryMetricsTimeSeries(ctx context.Context, in *querierv2.GetQueryMetricsTimeSeriesRequest) (*querierv2.GetQueryMetricsTimeSeriesResponse, error) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("request.start", in.GetStart().AsTime().Format(time.RFC3339)),
		attribute.String("request.end", in.GetEnd().AsTime().Format(time.RFC3339)),
		attribute.String("request.host", in.GetHost()),
		attribute.String("request.sql_handle", in.GetSqlHandle()),
		attribute.String("request.interval", in.GetInterval()),
	)
	interval := time.Minute
	if in.GetInterval() != "" {
		var err error
		interval, err = time.ParseDuration(in.GetInterval())
		if err != nil {
			return nil, err
		}
	}
	ret, err := s.app.Queries.GetQueryMetricsSlice.HandleWithPlanSplit(ctx, in.GetStart().AsTime(), in.GetEnd().AsTime(), in.GetHost(), in.GetSqlHandle(), interval, in.GetSplitByPlan())
	if err != nil {
		return nil, err
	}

	protoM := make([]*dbmv1.QueryMetric, 0, len(ret))
	for _, metric := range ret {
		pm, err := converters.QueryMetricToProto(metric)
		if err != nil {
			return nil, err
		}
		if pm == nil {
			continue
		}
		protoM = append(protoM, pm)
	}
	return &querierv2.GetQueryMetricsTimeSeriesResponse{Metrics: protoM}, nil
}

func (s GRPCServer) ListDeadlocks(ctx context.Context, in *querierv2.ListDeadlocksRequest) (*querierv2.ListDeadlocksResponse, error) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("request.start", in.GetStart().AsTime().Format(time.RFC3339)),
		attribute.String("request.end", in.GetEnd().AsTime().Format(time.RFC3339)),
		attribute.String("request.host", in.GetHost()),
		attribute.StringSlice("request.databases", in.GetDatabases()),
		attribute.StringSlice("request.patterns", in.GetPatterns()),
		attribute.String("request.query_hash", in.GetQueryHash()),
		attribute.String("request.view_mode", in.GetViewMode()),
		attribute.String("request.sort_field", in.GetSortField()),
		attribute.String("request.sort_dir", in.GetSortDir()),
		attribute.Int("request.page", int(in.GetPage())),
		attribute.Int("request.page_size", int(in.GetPageSize())),
	)
	res, err := s.app.Queries.ListDeadlocks.Handle(ctx, domain.DeadlockListParams{
		Start:     in.GetStart().AsTime(),
		End:       in.GetEnd().AsTime(),
		Host:      in.GetHost(),
		Databases: in.GetDatabases(),
		Patterns:  in.GetPatterns(),
		QueryHash: in.GetQueryHash(),
		Search:    in.GetSearch(),
		ViewMode:  in.GetViewMode(),
		SortField: in.GetSortField(),
		SortDir:   in.GetSortDir(),
		Page:      int(in.GetPage()),
		PageSize:  int(in.GetPageSize()),
	})
	if err != nil {
		return nil, fmt.Errorf("list deadlocks: %w", err)
	}
	protoItems := make([]*dbmv1.DeadlockReport, 0, len(res.Deadlocks))
	for _, d := range res.Deadlocks {
		if pd := converters.DeadlockReportToProto(d); pd != nil {
			protoItems = append(protoItems, pd)
		}
	}
	span.SetAttributes(
		attribute.Int("response.count", len(protoItems)),
		attribute.Int64("response.total_count", res.TotalCount),
	)
	return &querierv2.ListDeadlocksResponse{
		Deadlocks:  protoItems,
		TotalCount: res.TotalCount,
		Page:       int32(res.Page),
		PageSize:   int32(res.PageSize),
	}, nil
}

func (s GRPCServer) GetDeadlocksSummary(ctx context.Context, in *querierv2.GetDeadlocksSummaryRequest) (*querierv2.GetDeadlocksSummaryResponse, error) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("request.start", in.GetStart().AsTime().Format(time.RFC3339)),
		attribute.String("request.end", in.GetEnd().AsTime().Format(time.RFC3339)),
		attribute.String("request.host", in.GetHost()),
		attribute.StringSlice("request.databases", in.GetDatabases()),
		attribute.StringSlice("request.patterns", in.GetPatterns()),
		attribute.String("request.query_hash", in.GetQueryHash()),
	)
	summary, err := s.app.Queries.GetDeadlocksSummary.Handle(ctx, domain.DeadlockListParams{
		Start:     in.GetStart().AsTime(),
		End:       in.GetEnd().AsTime(),
		Host:      in.GetHost(),
		Databases: in.GetDatabases(),
		Patterns:  in.GetPatterns(),
		QueryHash: in.GetQueryHash(),
		Search:    in.GetSearch(),
	})
	if err != nil {
		return nil, fmt.Errorf("get deadlocks summary: %w", err)
	}
	timeline := make([]*querierv2.DeadlockTimelineBucket, 0, len(summary.Timeline))
	for _, b := range summary.Timeline {
		timeline = append(timeline, &querierv2.DeadlockTimelineBucket{
			Timestamp: timestamppb.New(b.Timestamp),
			Pattern:   b.Pattern,
			Count:     b.Count,
		})
	}
	topVictims := make([]*querierv2.DeadlockVictimQueryStat, 0, len(summary.TopVictimQueries))
	for _, v := range summary.TopVictimQueries {
		topVictims = append(topVictims, &querierv2.DeadlockVictimQueryStat{
			QueryHash:   v.QueryHash,
			Database:    v.Database,
			VictimCount: v.VictimCount,
			TotalCount:  v.TotalCount,
		})
	}
	span.SetAttributes(
		attribute.Int64("response.total_count", summary.TotalCount),
		attribute.Int64("response.distinct_patterns", summary.DistinctPatterns),
		attribute.Int("response.timeline_buckets", len(timeline)),
	)
	return &querierv2.GetDeadlocksSummaryResponse{
		TotalCount:         summary.TotalCount,
		DistinctPatterns:   summary.DistinctPatterns,
		MaxWaitMs:          summary.MaxWaitMs,
		AvailableDatabases: summary.AvailableDatabases,
		Timeline:           timeline,
		TopVictimQueries:   topVictims,
	}, nil
}

func (s GRPCServer) GetDeadlock(ctx context.Context, in *querierv2.GetDeadlockRequest) (*querierv2.GetDeadlockResponse, error) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(attribute.String("request.id", in.GetId()))
	if strings.TrimSpace(in.GetId()) == "" {
		return nil, status.Error(codes.InvalidArgument, "deadlock id is required")
	}
	report, err := s.app.Queries.GetDeadlock.Handle(ctx, in.GetId())
	if err != nil {
		var notFound custom_errors.NotFoundErr
		if errors.As(err, &notFound) {
			return nil, status.Error(codes.NotFound, notFound.Error())
		}
		return nil, fmt.Errorf("get deadlock: %w", err)
	}
	return &querierv2.GetDeadlockResponse{Deadlock: converters.DeadlockReportToProto(report)}, nil
}

func (s GRPCServer) ListQueryPlans(ctx context.Context, in *querierv2.ListQueryPlansRequest) (*querierv2.ListQueryPlansResponse, error) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("request.host", in.GetHost()),
		attribute.String("request.query_hash", in.GetQueryHash()),
	)
	plans, err := s.app.Queries.ListQueryPlans.Handle(ctx, in.GetStart().AsTime(), in.GetEnd().AsTime(), in.GetHost(), in.GetQueryHash())
	if err != nil {
		return nil, fmt.Errorf("list query plans: %w", err)
	}
	out := make([]*querierv2.QueryPlanSummary, 0, len(plans))
	for _, p := range plans {
		item := &querierv2.QueryPlanSummary{
			PlanHandle:          p.PlanHandle,
			QueryPlanHash:       p.QueryPlanHash,
			SampleCount:         p.SampleCount,
			HasXml:              p.HasXML,
			Analyzed:            p.Analyzed,
			MissingIndexes:      p.MissingIndexes,
			ImplicitConversions: p.ImplicitConversions,
			LargeTableScans:     p.LargeTableScans,
			HasProblems:         p.HasProblems,
			ExecutionCount:      p.ExecutionCount,
			TotalWorkerTime:     p.TotalWorkerTime,
			TotalElapsedTime:    p.TotalElapsedTime,
			TotalLogicalReads:   p.TotalLogicalReads,
			TotalSpills:         p.TotalSpills,
			TotalGrantKb:        p.TotalGrantKb,
			TotalUsedGrantKb:    p.TotalUsedGrantKb,
			TotalDop:            p.TotalDop,
		}
		if !p.FirstSeen.IsZero() {
			item.FirstSeen = timestamppb.New(p.FirstSeen)
		}
		if !p.LastSeen.IsZero() {
			item.LastSeen = timestamppb.New(p.LastSeen)
		}
		out = append(out, item)
	}
	span.SetAttributes(attribute.Int("response.plans_count", len(out)))
	return &querierv2.ListQueryPlansResponse{Plans: out}, nil
}

func (s GRPCServer) GetParsedExecutionPlan(ctx context.Context, in *querierv2.GetParsedExecutionPlanRequest) (*querierv2.GetParsedExecutionPlanResponse, error) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("request.host", in.GetHost()),
		attribute.String("request.plan_handle", in.GetPlanHandle()),
		attribute.Bool("request.include_raw_xml", in.GetIncludeRawXml()),
	)
	if strings.TrimSpace(in.GetHost()) == "" || strings.TrimSpace(in.GetPlanHandle()) == "" {
		return nil, status.Error(codes.InvalidArgument, "host and plan_handle are required")
	}
	parsed, err := s.app.Queries.GetParsedExecutionPlan.Handle(ctx, in.GetHost(), in.GetPlanHandle(), in.GetIncludeRawXml())
	if err != nil {
		var notFound custom_errors.NotFoundErr
		if errors.As(err, &notFound) {
			return nil, status.Error(codes.NotFound, notFound.Error())
		}
		return nil, fmt.Errorf("get parsed execution plan: %w", err)
	}
	return &querierv2.GetParsedExecutionPlanResponse{ParsedPlan: parsed}, nil
}

func (s GRPCServer) ListQuerySamplesByHash(ctx context.Context, in *querierv2.ListQuerySamplesByHashRequest) (*querierv2.ListQuerySamplesByHashResponse, error) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("request.host", in.GetHost()),
		attribute.String("request.query_hash", in.GetQueryHash()),
		attribute.String("request.plan_handle", in.GetPlanHandle()),
		attribute.Int("request.limit", int(in.GetLimit())),
	)
	res, err := s.app.Queries.ListQuerySamplesByHash.Handle(
		ctx,
		in.GetStart().AsTime(),
		in.GetEnd().AsTime(),
		in.GetHost(),
		in.GetQueryHash(),
		in.GetPlanHandle(),
		int(in.GetLimit()),
	)
	if err != nil {
		return nil, fmt.Errorf("list query samples by hash: %w", err)
	}
	protoSamples := make([]*dbmv1.QuerySample, 0, len(res.Samples))
	for _, sample := range res.Samples {
		if ps := converters.SampleToProto(sample); ps != nil {
			protoSamples = append(protoSamples, ps)
		}
	}
	protoWaits := make([]*querierv2.QueryWaitEventStat, 0, len(res.WaitEvents))
	for _, w := range res.WaitEvents {
		protoWaits = append(protoWaits, &querierv2.QueryWaitEventStat{
			WaitType:    w.WaitType,
			SampleCount: w.SampleCount,
			TotalWaitMs: w.TotalWaitMs,
		})
	}
	protoCallers := make([]*querierv2.QueryCallerStat, 0, len(res.Callers))
	for _, c := range res.Callers {
		protoCallers = append(protoCallers, &querierv2.QueryCallerStat{
			ProgramName:    c.ProgramName,
			LoginName:      c.LoginName,
			HostName:       c.HostName,
			DatabaseName:   c.DatabaseName,
			PlanHandles:    c.PlanHandles,
			SampleCount:    c.SampleCount,
			TotalElapsedMs: c.TotalElapsedMs,
		})
	}
	span.SetAttributes(
		attribute.Int64("response.total_samples", res.TotalSamples),
		attribute.Int("response.samples_count", len(protoSamples)),
	)
	return &querierv2.ListQuerySamplesByHashResponse{
		Samples:      protoSamples,
		WaitEvents:   protoWaits,
		Callers:      protoCallers,
		TotalSamples: res.TotalSamples,
	}, nil
}
