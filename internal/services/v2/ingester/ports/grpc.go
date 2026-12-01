package ports

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/common/util"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain/converters"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/ingester/app"
	"github.com/guilhermearpassos/database-monitoring/internal/services/v2/ingester/domain"
	ingestorv2 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/ingestor/v2"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// GrpcIngester is the gRPC port facade that depends on the application layer.
// Transport adapters should use this to invoke use-cases without touching
// command/query directly.
type GrpcIngester struct {
	app app.Application
	ingestorv2.UnimplementedIngestionServiceServer
}

type UpIter struct {
	in grpc.ClientStreamingServer[ingestorv2.SnapshotUploadRequest, ingestorv2.SnapshotUploadResult]
}

func (u UpIter) Next(ctx context.Context) (*domain.SnapUploadMessage, error) {
	msg, err := u.in.Recv()
	if err != nil {
		if err == io.EOF {
			return nil, nil
		}
		return nil, err
	}
	if msg == nil {
		return nil, nil
	}
	header := &domain.SnapshotHeader{
		SnapshotID:           msg.GetSnapshotId(),
		TimestampUnix:        msg.GetHeader().GetTimestamp().GetSeconds(),
		ServerHost:           msg.GetHeader().GetServer().GetHost(),
		ServerType:           msg.GetHeader().GetServer().GetType(),
		ExpectedChunks:       msg.GetHeader().GetExpectedChunks(),
		ExpectedTotalSamples: msg.GetHeader().GetExpectedTotalSamples(),
		AgentVersion:         msg.GetHeader().GetAgentVersion(),
		Tags:                 msg.GetHeader().GetTags(),
		MaxChunkBytes:        msg.GetHeader().GetMaxChunkBytes(),
	}
	chunk := &domain.SampleChunk{
		ChunkSeq: msg.GetChunk().GetChunkSeq(),
		Samples:  msg.GetChunk().GetSamples(),
	}
	finalize := &domain.Finalize{TotalSamples: msg.GetFinalize().GetTotalSamples()}
	if msg.GetHeader() == nil {
		header = nil
	}
	if msg.GetChunk() == nil {
		chunk = nil
	}
	if msg.GetFinalize() == nil {
		finalize = nil
	}

	return &domain.SnapUploadMessage{
		SnapshotID: msg.SnapshotId,
		Header:     header,
		Chunk:      chunk,
		Finalize:   finalize,
	}, nil
}

type PlanUpIter struct {
	in grpc.ClientStreamingServer[ingestorv2.ExecutionPlanUploadRequest, ingestorv2.ExecutionPlanUploadResult]
}

func (u PlanUpIter) Next(ctx context.Context) (*domain.PlanUploadMessage, error) {
	msg, err := u.in.Recv()
	if err != nil {
		if err == io.EOF {
			return nil, nil
		}
		return nil, err
	}
	if msg == nil {
		return nil, nil
	}
	header := &domain.PlanHeader{
		TimestampUnix:  msg.GetHeader().GetTimestamp().GetSeconds(),
		ServerHost:     msg.GetHeader().GetServer().GetHost(),
		ServerType:     msg.GetHeader().GetServer().GetType(),
		ExpectedChunks: msg.GetHeader().GetExpectedChunks(),
		AgentVersion:   msg.GetHeader().GetAgentVersion(),
		MaxChunkBytes:  msg.GetHeader().GetMaxChunkBytes(),
	}
	domainPlans := make([]*common_domain.ExecutionPlan, len(msg.GetChunk().GetPlans()))
	for i, chunk := range msg.GetChunk().GetPlans() {
		plan, err := converters.ExecutionPlanToDomain(chunk)
		if err != nil {
			return nil, fmt.Errorf("converting plan %d: %w", i, err)
		}
		domainPlans[i] = plan
	}
	chunk := &domain.PlanChunk{
		ChunkSeq:       msg.GetChunk().GetChunkSeq(),
		ExecutionPlans: domainPlans,
	}
	finalize := &domain.Finalize{TotalSamples: msg.GetFinalize().GetTotalSamples()}
	if msg.GetHeader() == nil {
		header = nil
	}
	if msg.GetChunk() == nil {
		chunk = nil
	}
	if msg.GetFinalize() == nil {
		finalize = nil
	}

	return &domain.PlanUploadMessage{
		Header:   header,
		Chunk:    chunk,
		Finalize: finalize,
	}, nil
}

var _ domain.UploadIterator[domain.SnapUploadMessage] = (*UpIter)(nil)

func NewService(a app.Application) *GrpcIngester { return &GrpcIngester{app: a} }

func (s *GrpcIngester) IngestSnapshotStream(in grpc.ClientStreamingServer[ingestorv2.SnapshotUploadRequest, ingestorv2.SnapshotUploadResult]) error {
	_, err := s.app.Command.SaveSnapshot.Handle(in.Context(), &UpIter{in: in})
	var msg string
	status := ingestorv2.SnapshotUploadResult_OK
	if err != nil {
		if errors.Is(err, domain.ErrMissingChunks) {
			status = ingestorv2.SnapshotUploadResult_PARTIAL
			msg = err.Error()
		} else {
			return err
		}
	}
	return in.SendAndClose(&ingestorv2.SnapshotUploadResult{
		Status:  status,
		Message: msg,
	})
}

func (s *GrpcIngester) GetMissingChunks(ctx context.Context, in *ingestorv2.GetMissingChunksRequest) (*ingestorv2.GetMissingChunksResponse, error) {
	st, miss, err := s.app.Query.GetMissingChunks.Handle(ctx, in.GetSnapshotId())
	if err != nil {
		return nil, err
	}
	var protoStatus ingestorv2.UploadStatus
	switch st {
	case domain.UploadStatusUnknown:
		protoStatus = ingestorv2.UploadStatus_UNKNOWN
	case domain.UploadStatusReceiving:
		protoStatus = ingestorv2.UploadStatus_RECEIVING
	case domain.UploadStatusComplete:
		protoStatus = ingestorv2.UploadStatus_COMPLETE
	case domain.UploadStatusExpired:
		// proto lacks EXPIRED; map to UNKNOWN or COMPLETE as appropriate. We'll use UNKNOWN.
		protoStatus = ingestorv2.UploadStatus_UNKNOWN
	default:
		protoStatus = ingestorv2.UploadStatus_UNKNOWN
	}
	return &ingestorv2.GetMissingChunksResponse{Status: protoStatus, MissingChunks: miss}, nil
}

func (s *GrpcIngester) IngestExecutionPlanStream(in grpc.ClientStreamingServer[ingestorv2.ExecutionPlanUploadRequest, ingestorv2.ExecutionPlanUploadResult]) error {
	err := s.app.Command.SaveExecutionPlans.Handle(in.Context(), &PlanUpIter{in: in})
	if err != nil {
		return err
	}
	err = in.SendAndClose(&ingestorv2.ExecutionPlanUploadResult{})
	return err
}

func (s *GrpcIngester) GetMissingPlans(in *ingestorv2.GetMissingPlansRequest, stream grpc.ServerStreamingServer[ingestorv2.GetMissingPlansResponse]) error {
	if err := in.GetFrom().CheckValid(); err != nil {
		return fmt.Errorf("invalid from timestamp %v: %w", in.GetFrom(), err)
	}
	if err := in.GetTo().CheckValid(); err != nil {
		return fmt.Errorf("invalid to timestamp %v: %w", in.GetTo(), err)
	}
	handles, err := s.app.Query.GetMissingPlans.Handle(stream.Context(), common_domain.ServerMeta{
		Host: in.GetServer().GetHost(),
		Type: in.GetServer().GetType(),
	}, in.GetFrom().AsTime(), in.GetTo().AsTime())
	if err != nil {
		return fmt.Errorf("getting missing plans: %w", err)
	}

	chunks := util.PackByMaxBytes(handles, 100000, func(cur []string, next string) int {
		return proto.Size(&ingestorv2.PlanHandleChunk{PlanHandles: append(cur, next)})
	})
	for _, chunk := range chunks {
		if err := stream.Send(&ingestorv2.GetMissingPlansResponse{
			Payload: &ingestorv2.GetMissingPlansResponse_Chunk{
				Chunk: &ingestorv2.PlanHandleChunk{
					PlanHandles: chunk,
				},
			},
		}); err != nil {
			return fmt.Errorf("sending plan handles: %w", err)
		}
	}
	err = stream.Send(&ingestorv2.GetMissingPlansResponse{
		Payload: &ingestorv2.GetMissingPlansResponse_Finalize{Finalize: &ingestorv2.Finalize{TotalSamples: uint64(len(handles))}},
	})
	if err != nil {
		return fmt.Errorf("sending finalize: %w", err)
	}

	return nil
}

func (s *GrpcIngester) IngestMetrics(ctx context.Context, metrics *ingestorv2.DatabaseMetrics) (*ingestorv2.IngestMetricsResponse, error) {
	span := trace.SpanFromContext(ctx)
	timestamp := metrics.GetTimestamp().AsTime()
	span.SetAttributes(
		attribute.String("request.timestamp", timestamp.Format(time.RFC3339)),
		attribute.String("request.server.host", metrics.GetServer().GetHost()),
		attribute.String("request.server.type", metrics.GetServer().GetType()),
		attribute.Int("request.metrics_count", len(metrics.GetQueryMetrics().GetQueryMetrics())),
	)

	rawMetrics := metrics.GetQueryMetrics().GetQueryMetrics()
	domainMetrics := make([]*common_domain.QueryMetric, 0, len(rawMetrics))
	for _, m := range rawMetrics {
		domainMetric, err := converters.QueryMetricToDomain(m)
		if err != nil {
			return nil, err
		}
		if domainMetric == nil {
			continue
		}
		domainMetric.CollectionTime = timestamp
		domainMetrics = append(domainMetrics, domainMetric)
	}
	err := s.app.Command.StoreQueryMetrics.Handle(ctx, domainMetrics, common_domain.ServerMeta{
		Host: metrics.GetServer().GetHost(),
		Type: metrics.GetServer().GetType(),
	}, timestamp)
	if err != nil {
		return nil, err
	}
	return &ingestorv2.IngestMetricsResponse{}, nil
}

func (s *GrpcIngester) IngestDeadlocks(ctx context.Context, req *ingestorv2.IngestDeadlocksRequest) (*ingestorv2.IngestDeadlocksResponse, error) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("request.server.host", req.GetServer().GetHost()),
		attribute.String("request.server.type", req.GetServer().GetType()),
		attribute.Int("request.deadlocks_count", len(req.GetDeadlocks())),
	)

	domainDeadlocks := make([]*common_domain.DeadlockReport, 0, len(req.GetDeadlocks()))
	for _, d := range req.GetDeadlocks() {
		if dd := converters.DeadlockReportToDomain(d); dd != nil {
			domainDeadlocks = append(domainDeadlocks, dd)
		}
	}

	var cursor *common_domain.DeadlockCursor
	if pc := req.GetCursor(); pc != nil {
		c := common_domain.DeadlockCursor{
			FileName:   pc.GetFileName(),
			FileOffset: pc.GetFileOffset(),
		}
		if ts := pc.GetLastOccurredAt(); ts != nil && ts.IsValid() {
			c.LastOccurredAt = ts.AsTime().UTC()
		}
		cursor = &c
	}

	stored, err := s.app.Command.SaveDeadlocks.Handle(ctx, common_domain.ServerMeta{
		Host: req.GetServer().GetHost(),
		Type: req.GetServer().GetType(),
	}, domainDeadlocks, cursor)
	if err != nil {
		return nil, err
	}
	return &ingestorv2.IngestDeadlocksResponse{StoredCount: int32(stored)}, nil
}

func (s *GrpcIngester) GetDeadlockCursor(ctx context.Context, req *ingestorv2.GetDeadlockCursorRequest) (*ingestorv2.GetDeadlockCursorResponse, error) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("request.server.host", req.GetServer().GetHost()),
		attribute.String("request.server.type", req.GetServer().GetType()),
	)

	cursor, err := s.app.Query.GetDeadlockCursor.Handle(ctx, common_domain.ServerMeta{
		Host: req.GetServer().GetHost(),
		Type: req.GetServer().GetType(),
	})
	if err != nil {
		return nil, err
	}

	protoCursor := &ingestorv2.DeadlockCursor{
		FileName:   cursor.FileName,
		FileOffset: cursor.FileOffset,
	}
	if !cursor.LastOccurredAt.IsZero() {
		protoCursor.LastOccurredAt = timestamppb.New(cursor.LastOccurredAt.UTC())
	}
	return &ingestorv2.GetDeadlockCursorResponse{Cursor: protoCursor}, nil
}
