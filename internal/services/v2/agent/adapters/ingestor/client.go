package ingestor

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/common/util"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain"
	"github.com/guilhermearpassos/database-monitoring/internal/services/common_domain/converters"
	domainingestor "github.com/guilhermearpassos/database-monitoring/internal/services/v2/agent/domain/ingestor"
	ingestorv2 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/ingestor/v2"
	dbmv1 "github.com/guilhermearpassos/database-monitoring/proto/database_monitoring/v1"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Client is a thin wrapper around the v2 IngestionService that knows how to
// stream a DBSnapshot using the agreed header -> chunks -> finalize protocol.
// It works with the agent's internal domain models and converts them to protos.
//
// Typical usage:
//   c, _ := ingestor.New(ingestor.Options{Address: "127.0.0.1:50051"})
//   defer c.Close()
//   _ , err := c.SendSnapshot(ctx, snapshot, SendOptions{})
//   ...

type Client struct {
	client ingestorv2.IngestionServiceClient
	tracer trace.Tracer
}

// Ensure this adapter implements the domain interface.
var _ domainingestor.Client = (*Client)(nil)

// SendOptions is the domain contract; reuse it here via type alias.
type SendOptions = domainingestor.SendOptions

func New(client ingestorv2.IngestionServiceClient) (*Client, error) {
	return &Client{
		client: client,
		tracer: otel.Tracer("ingestorClient"),
	}, nil
}

// SendSnapshot streams the given snapshot to the ingester. It attempts a simple
// send; if the final RPC returns an error, it will query GetMissingChunks and
// try a best-effort resume once.
func (c *Client) SendSnapshot(ctx context.Context, snap *common_domain.DataBaseSnapshot, so SendOptions) (*ingestorv2.SnapshotUploadResult, error) {
	if snap == nil {
		return nil, fmt.Errorf("nil snapshot")
	}
	ctx, span := c.tracer.Start(ctx, "SendSnapshot", trace.WithAttributes(
		attribute.String("snapshot_id", snap.SnapInfo.ID),
		attribute.Int("samples_count", len(snap.Samples)),
	))
	defer span.End()
	// default to ~1 MiB if not provided, with a small safety margin
	if so.MaxUncompressedBytes <= 0 {
		so.MaxUncompressedBytes = 900 * 4096
	}

	// First attempt: plain streaming upload
	res, err := c.streamUploadSamples(ctx, snap, so, nil)
	if err == nil {
		return res, nil
	}

	// On error, try to resume once using GetMissingChunks if the server knows the snapshot
	status, missing, qErr := c.queryMissing(ctx, snap.SnapInfo.ID)
	if qErr != nil {
		return nil, fmt.Errorf("upload failed and resume query failed: %v (resume query err=%v)", err, qErr)
	}
	if status == ingestorv2.UploadStatus_COMPLETE {
		return &ingestorv2.SnapshotUploadResult{
			Status:  ingestorv2.SnapshotUploadResult_OK,
			Message: "already complete",
		}, nil
	}
	if status == ingestorv2.UploadStatus_UNKNOWN {
		// Server has no state — try once more from scratch
		res2, err2 := c.streamUploadSamples(ctx, snap, so, nil)
		if err2 != nil {
			return nil, err2
		}
		return res2, nil
	}
	// Server has partial data; resend only missing sequences (if none missing, only finalize).
	if missing == nil {
		missing = []uint32{}
	}
	res2, err2 := c.streamUploadSamples(ctx, snap, so, missing)
	if err2 != nil {
		return nil, err2
	}
	return res2, nil
}

func (c *Client) streamUploadSamples(ctx context.Context, snap *common_domain.DataBaseSnapshot, so SendOptions, resendSeqs []uint32) (*ingestorv2.SnapshotUploadResult, error) {
	stream, err := c.client.IngestSnapshotStream(withAgentMeta(ctx, so.AgentVersion))
	if err != nil {
		return nil, err
	}

	// Pre-build proto samples and pack into chunks under MaxUncompressedBytes
	protoSamples := make([]*dbmv1.QuerySample, 0, len(snap.Samples))
	for _, s := range snap.Samples {
		protoSamples = append(protoSamples, converters.SampleToProto(s))
	}
	// Use a reusable probe to compute vtproto size when tentatively appending the next item
	probe := &ingestorv2.SampleChunk{ChunkSeq: 1}
	chunks := util.PackByMaxBytes(protoSamples, so.MaxUncompressedBytes, func(cur []*dbmv1.QuerySample, next *dbmv1.QuerySample) int {
		probe.Samples = append(cur, next)
		return probe.SizeVT()
	})

	// Header
	header := &ingestorv2.SnapshotHeader{
		Timestamp:            timestamppb.New(snap.SnapInfo.Timestamp),
		Server:               toProtoServer(snap.SnapInfo.Server),
		ExpectedChunks:       uint32(len(chunks)),
		ExpectedTotalSamples: uint64(len(snap.Samples)),
		AgentVersion:         so.AgentVersion,
		Tags:                 so.Tags,
		Compression:          so.Compression,
		MaxChunkBytes:        uint32(so.MaxUncompressedBytes),
	}
	if err := stream.Send(&ingestorv2.SnapshotUploadRequest{
		SnapshotId: snap.SnapInfo.ID,
		Payload:    &ingestorv2.SnapshotUploadRequest_Header{Header: header},
	}); err != nil {
		_ = stream.CloseSend()
		return nil, fmt.Errorf("send header: %w", err)
	}

	// Determine which chunks to send: nil resendSeqs means full upload; non-nil means send only listed seqs.
	var seqSet map[uint32]struct{}
	if resendSeqs != nil {
		seqSet = make(map[uint32]struct{}, len(resendSeqs))
		for _, s := range resendSeqs {
			seqSet[s] = struct{}{}
		}
	}

	// Stream chunks
	for i, chunkSamples := range chunks {
		seq := uint32(i + 1)
		if seqSet != nil {
			if _, ok := seqSet[seq]; !ok {
				continue
			}
		}
		msg := &ingestorv2.SnapshotUploadRequest{
			SnapshotId: snap.SnapInfo.ID,
			Payload: &ingestorv2.SnapshotUploadRequest_Chunk{
				Chunk: &ingestorv2.SampleChunk{
					ChunkSeq: seq, Samples: chunkSamples,
				},
			},
		}
		if err := stream.Send(msg); err != nil {
			_ = stream.CloseSend()
			return nil, fmt.Errorf("send chunk %d: %w", seq, err)
		}
	}

	// Finalize
	fin := &ingestorv2.SnapshotUploadRequest{
		SnapshotId: snap.SnapInfo.ID,
		Payload: &ingestorv2.SnapshotUploadRequest_Finalize{
			Finalize: &ingestorv2.Finalize{TotalSamples: uint64(len(snap.Samples))},
		},
	}
	if err := stream.Send(fin); err != nil {
		_ = stream.CloseSend()
		return nil, fmt.Errorf("send finalize: %w", err)
	}

	res, err := stream.CloseAndRecv()
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *Client) queryMissing(ctx context.Context, snapshotID string) (ingestorv2.UploadStatus, []uint32, error) {
	resp, err := c.client.GetMissingChunks(ctx, &ingestorv2.GetMissingChunksRequest{SnapshotId: snapshotID})
	if err != nil {
		return ingestorv2.UploadStatus_UNKNOWN, nil, err
	}
	return resp.Status, resp.MissingChunks, nil
}

func toProtoServer(s common_domain.ServerMeta) *dbmv1.ServerMetadata {
	return &dbmv1.ServerMetadata{Host: s.Host, Type: s.Type}
}

// withAgentMeta attaches simple agent-version metadata to the stream for logs/tracing
// without overwriting existing outgoing metadata (such as trace propagation headers).
func withAgentMeta(ctx context.Context, agentVersion string) context.Context {
	if agentVersion == "" {
		return ctx
	}
	return metadata.AppendToOutgoingContext(ctx, "x-agent-version", agentVersion)
}

func (c *Client) SendExecutionPlans(ctx context.Context, plans []*common_domain.ExecutionPlan, server common_domain.ServerMeta, so SendOptions) (*ingestorv2.ExecutionPlanUploadResult, error) {
	if plans == nil {
		return &ingestorv2.ExecutionPlanUploadResult{}, nil
	}
	ctx, span := c.tracer.Start(ctx, "SendExecutionPlans", trace.WithAttributes(
		attribute.String("server", server.Host),
		attribute.Int("plans_count", len(plans)),
	))
	defer span.End()
	// default to ~4 MiB if not provided, with a small safety margin
	if so.MaxUncompressedBytes <= 0 {
		so.MaxUncompressedBytes = 900 * 4096
	}

	// First attempt: plain streaming upload
	res, err := c.streamUploadPlans(ctx, plans, server, so)
	if err != nil {
		return nil, fmt.Errorf("send execution plans: %w", err)
	}

	return res, nil
}

func (c *Client) streamUploadPlans(ctx context.Context, plans []*common_domain.ExecutionPlan,
	server common_domain.ServerMeta, so SendOptions) (*ingestorv2.ExecutionPlanUploadResult, error) {
	// Pre-build proto samples and pack into chunks under MaxUncompressedBytes before opening stream
	protoSamples := make([]*dbmv1.ExecutionPlan, 0, len(plans))
	for _, s := range plans {
		proto, err := converters.ExecutionPlanToProto(s)
		if err != nil {
			return nil, fmt.Errorf("convert execution plan to proto: %w", err)
		}
		protoSamples = append(protoSamples, proto)
	}

	stream, err := c.client.IngestExecutionPlanStream(withAgentMeta(ctx, so.AgentVersion))
	if err != nil {
		return nil, err
	}
	// Use a reusable probe to compute vtproto size when tentatively appending the next item
	probe := &ingestorv2.ExecPlanChunk{ChunkSeq: 1}
	chunks := util.PackByMaxBytes(protoSamples, so.MaxUncompressedBytes, func(cur []*dbmv1.ExecutionPlan, next *dbmv1.ExecutionPlan) int {
		probe.Plans = append(cur, next)
		return probe.SizeVT()
	})

	// Header
	header := &ingestorv2.PlanHeader{
		Timestamp:      timestamppb.New(time.Now()),
		Server:         toProtoServer(server),
		ExpectedChunks: uint32(len(chunks)),
		AgentVersion:   so.AgentVersion,
		Compression:    so.Compression,
		MaxChunkBytes:  uint32(so.MaxUncompressedBytes),
	}
	if err := stream.Send(&ingestorv2.ExecutionPlanUploadRequest{
		Payload: &ingestorv2.ExecutionPlanUploadRequest_Header{Header: header},
	}); err != nil {
		_ = stream.CloseSend()
		return nil, fmt.Errorf("send header: %w", err)
	}

	// Stream chunks
	for i, chunkSamples := range chunks {
		seq := uint32(i + 1)
		msg := &ingestorv2.ExecutionPlanUploadRequest{
			Payload: &ingestorv2.ExecutionPlanUploadRequest_Chunk{
				Chunk: &ingestorv2.ExecPlanChunk{
					ChunkSeq: seq, Plans: chunkSamples,
				},
			},
		}
		if err := stream.Send(msg); err != nil {
			_ = stream.CloseSend()
			return nil, fmt.Errorf("send chunk %d: %w", seq, err)
		}
	}

	// Finalize
	fin := &ingestorv2.ExecutionPlanUploadRequest{
		Payload: &ingestorv2.ExecutionPlanUploadRequest_Finalize{
			Finalize: &ingestorv2.Finalize{TotalSamples: uint64(len(plans))},
		},
	}
	if err := stream.Send(fin); err != nil {
		_ = stream.CloseSend()
		return nil, fmt.Errorf("send finalize: %w", err)
	}

	res, err := stream.CloseAndRecv()
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *Client) GetMissingPlansHandles(ctx context.Context, server common_domain.ServerMeta, start time.Time, end time.Time) ([]string, error) {
	ctx, span := c.tracer.Start(ctx, "GetMissingPlansHandles", trace.WithAttributes(
		attribute.String("server", server.Host),
	))
	defer span.End()
	stream, err := c.client.GetMissingPlans(ctx, &ingestorv2.GetMissingPlansRequest{
		Server: &dbmv1.ServerMetadata{
			Host: server.Host,
			Type: server.Type,
		},
		From: timestamppb.New(start),
		To:   timestamppb.New(end),
	})
	if err != nil {
		return nil, fmt.Errorf("get missing plan handles: %w", err)
	}
	resp := make([]string, 0)
	for {
		r, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("receive missing plan handles: %w", err)
		}
		if r.GetFinalize() != nil {
			break
		}
		if r.GetChunk() != nil {
			resp = append(resp, r.GetChunk().GetPlanHandles()...)
		}
	}
	return resp, nil
}

func (c *Client) SendQueryMetrics(ctx context.Context, metrics []*common_domain.QueryMetric, server common_domain.ServerMeta, timestamp time.Time) error {
	if len(metrics) == 0 {
		return nil
	}
	ctx, span := c.tracer.Start(ctx, "SendQueryMetrics", trace.WithAttributes(
		attribute.String("server", server.Host),
		attribute.Int("metrics_count", len(metrics)),
	))
	defer span.End()
	protoMetrics := make([]*dbmv1.QueryMetric, 0, len(metrics))
	for _, m := range metrics {
		pm, err := converters.QueryMetricToProto(m)
		if err != nil {
			return fmt.Errorf("convert query metric to proto: %w", err)
		}
		if pm != nil {
			protoMetrics = append(protoMetrics, pm)
		}
	}
	_, err := c.client.IngestMetrics(ctx, &ingestorv2.DatabaseMetrics{
		Server:    toProtoServer(server),
		Timestamp: timestamppb.New(timestamp),
		Metrics: &ingestorv2.DatabaseMetrics_QueryMetrics{
			QueryMetrics: &ingestorv2.DatabaseMetrics_QueryMetricSample{
				QueryMetrics: protoMetrics,
			},
		},
	})
	if err != nil {
		return fmt.Errorf("ingest query metrics: %w", err)
	}
	return nil
}

func (c *Client) GetDeadlockCursor(ctx context.Context, server common_domain.ServerMeta) (common_domain.DeadlockCursor, error) {
	ctx, span := c.tracer.Start(ctx, "GetDeadlockCursor", trace.WithAttributes(
		attribute.String("server", server.Host),
	))
	defer span.End()

	resp, err := c.client.GetDeadlockCursor(ctx, &ingestorv2.GetDeadlockCursorRequest{
		Server: toProtoServer(server),
	})
	if err != nil {
		return common_domain.DeadlockCursor{}, fmt.Errorf("get deadlock cursor: %w", err)
	}
	pc := resp.GetCursor()
	if pc == nil {
		return common_domain.DeadlockCursor{}, nil
	}
	out := common_domain.DeadlockCursor{
		FileName:   pc.GetFileName(),
		FileOffset: pc.GetFileOffset(),
	}
	if ts := pc.GetLastOccurredAt(); ts != nil && ts.IsValid() {
		out.LastOccurredAt = ts.AsTime().UTC()
	}
	return out, nil
}

func (c *Client) SendDeadlocks(ctx context.Context, deadlocks []*common_domain.DeadlockReport, server common_domain.ServerMeta, cursor *common_domain.DeadlockCursor) error {
	if len(deadlocks) == 0 && cursor == nil {
		return nil
	}
	ctx, span := c.tracer.Start(ctx, "SendDeadlocks", trace.WithAttributes(
		attribute.String("server", server.Host),
		attribute.Int("deadlocks_count", len(deadlocks)),
	))
	defer span.End()
	protoDeadlocks := make([]*dbmv1.DeadlockReport, 0, len(deadlocks))
	for _, d := range deadlocks {
		if pd := converters.DeadlockReportToProto(d); pd != nil {
			protoDeadlocks = append(protoDeadlocks, pd)
		}
	}
	var protoCursor *ingestorv2.DeadlockCursor
	if cursor != nil {
		protoCursor = &ingestorv2.DeadlockCursor{
			FileName:   cursor.FileName,
			FileOffset: cursor.FileOffset,
		}
		if !cursor.LastOccurredAt.IsZero() {
			protoCursor.LastOccurredAt = timestamppb.New(cursor.LastOccurredAt.UTC())
		}
	}
	if len(protoDeadlocks) == 0 && protoCursor == nil {
		return nil
	}
	_, err := c.client.IngestDeadlocks(ctx, &ingestorv2.IngestDeadlocksRequest{
		Server:    toProtoServer(server),
		Deadlocks: protoDeadlocks,
		Cursor:    protoCursor,
	})
	if err != nil {
		return fmt.Errorf("ingest deadlocks: %w", err)
	}
	return nil
}
