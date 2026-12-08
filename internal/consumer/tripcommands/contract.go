//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package tripcommands

import (
	"context"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/XrystikLK/template/internal/model"
	cmdCreate "github.com/XrystikLK/template/internal/usecase/trip/command/create"
)

type (
	commandCreator interface {
		Execute(ctx context.Context, cmd cmdCreate.Command) (*model.Trip, error)
	}

	dlqPublisher interface {
		PublishDLQ(ctx context.Context, original *kgo.Record, reason string, procErr error) error
	}

	logger interface {
		InfoContext(ctx context.Context, msg string, args ...any)
		WarnContext(ctx context.Context, msg string, args ...any)
		ErrorContext(ctx context.Context, msg string, args ...any)
	}

	metrics interface {
		IncCommandsConsumed(ctx context.Context, result string)
		SetConsumerLag(lag int64)
	}
)
