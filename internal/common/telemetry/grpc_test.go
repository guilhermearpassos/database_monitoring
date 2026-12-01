package telemetry

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/emptypb"
)

type pingServer interface {
	Ping(context.Context, *emptypb.Empty) (*emptypb.Empty, error)
}

type pingServerFunc func(context.Context, *emptypb.Empty) (*emptypb.Empty, error)

func (f pingServerFunc) Ping(ctx context.Context, req *emptypb.Empty) (*emptypb.Empty, error) {
	return f(ctx, req)
}

func TestNewInstrumentedInprocChannelPropagatesTraceContext(t *testing.T) {
	origTP := otel.GetTracerProvider()
	origProp := otel.GetTextMapPropagator()
	tp := sdktrace.NewTracerProvider()
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	t.Cleanup(func() {
		_ = tp.Shutdown(context.Background())
		otel.SetTracerProvider(origTP)
		otel.SetTextMapPropagator(origProp)
	})

	var serverSpanCtx trace.SpanContext
	var serverAgentIDs []string

	svcDesc := grpc.ServiceDesc{
		ServiceName: "telemetrytest.PingService",
		HandlerType: (*pingServer)(nil),
		Methods: []grpc.MethodDesc{
			{
				MethodName: "Ping",
				Handler: func(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
					in := new(emptypb.Empty)
					if err := dec(in); err != nil {
						return nil, err
					}
					return srv.(pingServer).Ping(ctx, in)
				},
			},
		},
	}

	ch := NewInstrumentedInprocChannel()
	ch.RegisterService(&svcDesc, pingServerFunc(func(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
		serverSpanCtx = trace.SpanFromContext(ctx).SpanContext()
		if md, ok := metadata.FromIncomingContext(ctx); ok {
			serverAgentIDs = md.Get("x-agent-id")
		}
		return &emptypb.Empty{}, nil
	}))

	clientCtx, clientSpan := otel.Tracer("test-client").Start(context.Background(), "client-rpc")
	defer clientSpan.End()
	clientCtx = metadata.AppendToOutgoingContext(clientCtx, "x-agent-id", "agent-1")

	var resp emptypb.Empty
	err := ch.Invoke(clientCtx, "/telemetrytest.PingService/Ping", &emptypb.Empty{}, &resp)
	require.NoError(t, err)

	require.True(t, serverSpanCtx.IsValid(), "server handler should receive a valid trace span context")
	require.Equal(t, clientSpan.SpanContext().TraceID(), serverSpanCtx.TraceID(), "inproc gRPC should propagate TraceID")
	require.NotEqual(t, clientSpan.SpanContext().SpanID(), serverSpanCtx.SpanID(), "server handler should create a distinct child span")
	require.Equal(t, []string{"agent-1"}, serverAgentIDs, "custom outgoing metadata should be preserved alongside trace headers")
}
