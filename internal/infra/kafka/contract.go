//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package kafka

import (
	"context"

	"github.com/twmb/franz-go/pkg/kgo"
)

type (
	RecordSender interface {
		ProduceSync(ctx context.Context, rs ...*kgo.Record) kgo.ProduceResults
		Close()
	}

	Metrics interface {
		RecordMessagingPublishDuration(ctx context.Context, durationSec float64, destination string)
		IncEventsPublished(ctx context.Context, eventType, result string)
	}
)
