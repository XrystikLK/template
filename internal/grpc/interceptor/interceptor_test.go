package interceptor_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/XrystikLK/template/internal/grpc/interceptor"
)

const testGetTripMethod = "/tripgo.trip.v1.TripService/GetTrip"

func TestUnaryRecover(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	log := NewMocklogger(ctrl)
	log.EXPECT().ErrorContext(gomock.Any(), "panic recovered in gRPC unary handler", gomock.Any()).Times(1)

	ic := interceptor.UnaryRecover(log)
	_, err := ic(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: testGetTripMethod}, func(context.Context, any) (any, error) {
		panic("boom")
	})

	require.Equal(t, codes.Internal, status.Code(err))
}

func TestUnaryTracingExtractsW3CTraceContext(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	tp := sdktrace.NewTracerProvider()
	defer func() { _ = tp.Shutdown(context.Background()) }()
	tracer := tp.Tracer("test")

	parentCtx, parentSpan := tracer.Start(context.Background(), "parent")
	parentTraceID := parentSpan.SpanContext().TraceID()
	parentSpan.End()

	md := metadata.New(nil)
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(parentCtx, carrier)
	for k, v := range carrier {
		md.Set(k, v)
	}
	inCtx := metadata.NewIncomingContext(context.Background(), md)

	var gotTraceID trace.TraceID
	ic := interceptor.UnaryTracing(tracer)
	_, err := ic(inCtx, nil, &grpc.UnaryServerInfo{FullMethod: testGetTripMethod}, func(ctx context.Context, _ any) (any, error) {
		gotTraceID = trace.SpanFromContext(ctx).SpanContext().TraceID()
		return "ok", nil
	})

	require.NoError(t, err)
	require.Equal(t, parentTraceID, gotTraceID)
}

func TestUnaryLoggingAndMetrics(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	log := NewMocklogger(ctrl)
	m := NewMockmetrics(ctrl)

	log.EXPECT().InfoContext(gomock.Any(), "gRPC request completed", gomock.Any()).Times(1)
	m.EXPECT().RecordRPCServerDuration(gomock.Any(), gomock.Any(), testGetTripMethod, codes.NotFound.String()).Times(1)

	info := &grpc.UnaryServerInfo{FullMethod: testGetTripMethod}
	expectedErr := status.Error(codes.NotFound, "not found")

	_, err := interceptor.UnaryLogging(log)(context.Background(), nil, info, func(context.Context, any) (any, error) {
		return nil, expectedErr
	})
	require.True(t, errors.Is(err, expectedErr))

	_, err = interceptor.UnaryMetrics(m)(context.Background(), nil, info, func(context.Context, any) (any, error) {
		return nil, expectedErr
	})
	require.True(t, errors.Is(err, expectedErr))
}

func TestUnaryInterceptorChainRecordsTelemetryOnPanic(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	tp := sdktrace.NewTracerProvider()
	defer func() { _ = tp.Shutdown(context.Background()) }()
	tracer := tp.Tracer("test")

	log := NewMocklogger(ctrl)
	m := NewMockmetrics(ctrl)

	log.EXPECT().ErrorContext(gomock.Any(), "panic recovered in gRPC unary handler", gomock.Any()).Do(func(ctx context.Context, _ string, _ ...any) {
		require.True(t, trace.SpanFromContext(ctx).SpanContext().IsValid())
	})
	m.EXPECT().RecordRPCServerDuration(gomock.Any(), gomock.Any(), testGetTripMethod, codes.Internal.String()).Times(1)
	log.EXPECT().InfoContext(gomock.Any(), "gRPC request completed", gomock.Any()).Times(1)

	info := &grpc.UnaryServerInfo{FullMethod: testGetTripMethod}
	recIC := interceptor.UnaryRecover(log)
	metIC := interceptor.UnaryMetrics(m)
	logIC := interceptor.UnaryLogging(log)
	trcIC := interceptor.UnaryTracing(tracer)

	_, err := trcIC(context.Background(), nil, info, func(ctx context.Context, req any) (any, error) {
		return logIC(ctx, req, info, func(ctx context.Context, req any) (any, error) {
			return metIC(ctx, req, info, func(ctx context.Context, req any) (any, error) {
				return recIC(ctx, req, info, func(context.Context, any) (any, error) {
					panic("handler boom")
				})
			})
		})
	})

	require.Equal(t, codes.Internal, status.Code(err))
}
