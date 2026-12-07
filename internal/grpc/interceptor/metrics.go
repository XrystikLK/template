package interceptor

import (
	"context"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
)

func UnaryMetrics(m metrics) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		if m != nil {
			m.RecordRPCServerDuration(ctx, time.Since(start).Seconds(), info.FullMethod, status.Code(err).String())
		}
		return resp, err
	}
}

func StreamMetrics(m metrics) grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		start := time.Now()
		err := handler(srv, ss)
		if m != nil {
			m.RecordRPCServerDuration(ss.Context(), time.Since(start).Seconds(), info.FullMethod, status.Code(err).String())
		}
		return err
	}
}
