package create_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	tripv1 "github.com/XrystikLK/template/internal/generated/trip/v1"
	"github.com/XrystikLK/template/internal/grpc/trip/position/create"
	"github.com/XrystikLK/template/internal/model"
)

func TestHandler_AddPosition(t *testing.T) {
	tripID := uuid.New()
	now := time.Now().UTC()

	validReq := &tripv1.AddPositionRequest{
		TripId:      tripID.String(),
		Coordinates: &tripv1.Coordinates{Latitude: 59.935, Longitude: 30.335},
		RecordedAt:  timestamppb.New(now),
	}

	t.Run("success", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := NewMockuseCase(ctrl)
		uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(&model.Position{
			ID:          42,
			TripID:      tripID,
			Coordinates: model.Coordinates{Latitude: 59.935, Longitude: 30.335},
			RecordedAt:  now,
		}, nil)

		resp, err := create.New(uc).Handle(context.Background(), validReq)
		require.NoError(t, err)
		require.Equal(t, int64(42), resp.GetId())
	})

	t.Run("missing recorded_at", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		_, err := create.New(NewMockuseCase(ctrl)).Handle(context.Background(), &tripv1.AddPositionRequest{
			TripId:      tripID.String(),
			Coordinates: &tripv1.Coordinates{Latitude: 59.935, Longitude: 30.335},
		})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("not found", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := NewMockuseCase(ctrl)
		uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(nil, domainTrip.ErrTripNotFound)

		_, err := create.New(uc).Handle(context.Background(), validReq)
		require.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("trip completed", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := NewMockuseCase(ctrl)
		uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(nil, domainTrip.ErrTripCompleted)

		_, err := create.New(uc).Handle(context.Background(), validReq)
		require.Equal(t, codes.FailedPrecondition, status.Code(err))
	})

	t.Run("internal error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := NewMockuseCase(ctrl)
		uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(nil, errors.New("db error"))

		_, err := create.New(uc).Handle(context.Background(), validReq)
		require.Equal(t, codes.Internal, status.Code(err))
	})
}
