package interceptor

import (
	"context"
	"fmt"
	"runtime/debug"

	"go.opentelemetry.io/otel/attribute"
	otelCodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func UnaryRecover(log logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if r := recover(); r != nil {
				markPanicSpan(ctx, r)
				if log != nil {
					log.ErrorContext(ctx, "panic recovered in gRPC unary handler",
						"rpc.method", info.FullMethod,
						"panic", fmt.Sprint(r),
						"stack", string(debug.Stack()),
					)
				}
				err = status.Error(codes.Internal, "internal server error")
			}
		}()
		return handler(ctx, req)
	}
}

func StreamRecover(log logger) grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) (err error) {
		defer func() {
			if r := recover(); r != nil {
				ctx := ss.Context()
				markPanicSpan(ctx, r)
				if log != nil {
					log.ErrorContext(ctx, "panic recovered in gRPC stream handler",
						"rpc.method", info.FullMethod,
						"panic", fmt.Sprint(r),
						"stack", string(debug.Stack()),
					)
				}
				err = status.Error(codes.Internal, "internal server error")
			}
		}()
		return handler(srv, ss)
	}
}

func markPanicSpan(ctx context.Context, r any) {
	span := trace.SpanFromContext(ctx)
	if span != nil && span.IsRecording() {
		span.RecordError(fmt.Errorf("panic: %v", r))
		span.SetAttributes(attribute.String("error.type", "panic"))
		span.SetStatus(otelCodes.Error, "panic")
	}
}
