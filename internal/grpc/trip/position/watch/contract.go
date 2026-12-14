//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
//go:generate go tool mockgen -destination mocks_stream_test.go -package ${GOPACKAGE}_test github.com/XrystikLK/template/internal/generated/trip/v1 TripService_WatchTripPositionsServer
package watch

import (
	"context"

	"github.com/google/uuid"

	"github.com/XrystikLK/template/internal/model"
	streamPositions "github.com/XrystikLK/template/internal/stream/positions"
)

type (
	tripGetter interface {
		Execute(ctx context.Context, id uuid.UUID) (*model.Trip, error)
	}

	positionSubscriber interface {
		Subscribe(tripID uuid.UUID) (*streamPositions.Subscription, func())
	}
)
