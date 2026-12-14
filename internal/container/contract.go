//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package container

import (
	"context"
	"net"
)

type (
	grpcServer interface {
		Serve(lis net.Listener) error
		GracefulStop()
		Stop()
	}

	dbPool interface {
		Close()
	}

	telemetryShutdown interface {
		Shutdown(ctx context.Context) error
	}

	positionsService interface {
		Start(ctx context.Context)
		Shutdown(ctx context.Context) error
	}

	pushCloser interface {
		Close() error
	}

	kafkaProducerCloser interface {
		Close()
	}

	commandsConsumer interface {
		Start(ctx context.Context)
		Shutdown(ctx context.Context) error
	}

	positionHubCloser interface {
		Close()
	}
)
