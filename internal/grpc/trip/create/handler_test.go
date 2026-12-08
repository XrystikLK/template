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

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	tripv1 "github.com/XrystikLK/template/internal/generated/trip/v1"
	"github.com/XrystikLK/template/internal/grpc/trip/create"
	"github.com/XrystikLK/template/internal/model"
)

func TestHandler_CreateTrip(t *testing.T) {
	userID := uuid.New()
	driverID := uuid.New()
	tripID := uuid.New()
	now := time.Now().UTC()

	validReq := &tripv1.CreateTripRequest{
		UserId:     userID.String(),
		DriverId:   driverID.String(),
		StartPoint: &tripv1.Coordinates{Latitude: 59.93, Longitude: 30.31},
		EndPoint:   &tripv1.Coordinates{Latitude: 59.92, Longitude: 30.36},
		Price:      1450,
	}

	t.Run("success", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := NewMockuseCase(ctrl)
		uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(&model.Trip{
			ID:         tripID,
			UserID:     userID,
			DriverID:   driverID,
			StartPoint: model.Coordinates{Latitude: 59.93, Longitude: 30.31},
			EndPoint:   model.Coordinates{Latitude: 59.92, Longitude: 30.36},
			Price:      1450,
			Status:     model.StatusActive,
			StartedAt:  now,
		}, nil)

		h := create.New(uc)
		resp, err := h.Handle(context.Background(), validReq)
		require.NoError(t, err)
		require.Equal(t, tripID.String(), resp.GetId())
		require.Equal(t, tripv1.TripStatus_TRIP_STATUS_ACTIVE, resp.GetStatus())
	})

	t.Run("invalid request", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		h := create.New(NewMockuseCase(ctrl))
		_, err := h.Handle(context.Background(), &tripv1.CreateTripRequest{UserId: "bad"})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("driver busy", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := NewMockuseCase(ctrl)
		uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(nil, domainTrip.ErrDriverBusy)

		h := create.New(uc)
		_, err := h.Handle(context.Background(), validReq)
		require.Equal(t, codes.AlreadyExists, status.Code(err))
	})

	t.Run("validation error from usecase", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := NewMockuseCase(ctrl)
		uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(nil, &domainTrip.ValidationError{Field: "price", Message: "negative"})

		h := create.New(uc)
		_, err := h.Handle(context.Background(), validReq)
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("internal error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := NewMockuseCase(ctrl)
		uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(nil, errors.New("db down"))

		h := create.New(uc)
		_, err := h.Handle(context.Background(), validReq)
		require.Equal(t, codes.Internal, status.Code(err))
	})
}
