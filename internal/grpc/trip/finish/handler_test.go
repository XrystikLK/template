package finish_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	tripv1 "github.com/XrystikLK/template/internal/generated/trip/v1"
	"github.com/XrystikLK/template/internal/grpc/trip/finish"
	"github.com/XrystikLK/template/internal/model"
)

func TestHandler_FinishTrip(t *testing.T) {
	tripID := uuid.New()

	t.Run("success", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := NewMockuseCase(ctrl)
		uc.EXPECT().Execute(gomock.Any(), tripID).Return(&model.Trip{ID: tripID, Status: model.StatusCompleted}, nil)

		resp, err := finish.New(uc).Handle(context.Background(), &tripv1.FinishTripRequest{TripId: tripID.String()})
		require.NoError(t, err)
		require.Equal(t, tripv1.TripStatus_TRIP_STATUS_COMPLETED, resp.GetStatus())
	})

	t.Run("invalid uuid", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		_, err := finish.New(NewMockuseCase(ctrl)).Handle(context.Background(), &tripv1.FinishTripRequest{TripId: "invalid"})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("not found", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := NewMockuseCase(ctrl)
		uc.EXPECT().Execute(gomock.Any(), tripID).Return(nil, domainTrip.ErrTripNotFound)

		_, err := finish.New(uc).Handle(context.Background(), &tripv1.FinishTripRequest{TripId: tripID.String()})
		require.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("already completed", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := NewMockuseCase(ctrl)
		uc.EXPECT().Execute(gomock.Any(), tripID).Return(nil, domainTrip.ErrTripCompleted)

		_, err := finish.New(uc).Handle(context.Background(), &tripv1.FinishTripRequest{TripId: tripID.String()})
		require.Equal(t, codes.FailedPrecondition, status.Code(err))
	})

	t.Run("internal error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := NewMockuseCase(ctrl)
		uc.EXPECT().Execute(gomock.Any(), tripID).Return(nil, errors.New("db error"))

		_, err := finish.New(uc).Handle(context.Background(), &tripv1.FinishTripRequest{TripId: tripID.String()})
		require.Equal(t, codes.Internal, status.Code(err))
	})
}
