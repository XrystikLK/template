//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package interceptor

import "context"

type (
	logger interface {
		InfoContext(ctx context.Context, msg string, args ...any)
		ErrorContext(ctx context.Context, msg string, args ...any)
	}

	metrics interface {
		RecordRPCServerDuration(ctx context.Context, durationSec float64, method, statusCode string)
	}
)
