package create_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	"github.com/XrystikLK/template/internal/model"
	cmdCreate "github.com/XrystikLK/template/internal/usecase/trip/command/create"
)

func TestCreateCommandUseCase(t *testing.T) {
	validCmd := cmdCreate.Command{
		CommandID:  uuid.New(),
		UserID:     uuid.New(),
		DriverID:   uuid.New(),
		StartPoint: model.Coordinates{Latitude: 59.93, Longitude: 30.31},
		EndPoint:   model.Coordinates{Latitude: 59.92, Longitude: 30.36},
		Price:      1450,
	}

	t.Run("success", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		repo := NewMocktripRepository(ctrl)
		tx := NewMocktxManager(ctrl)
		log := NewMocklogger(ctrl)
		m := NewMockmetrics(ctrl)

		tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
		repo.EXPECT().HasProcessedCommand(gomock.Any(), validCmd.CommandID).Return(false, nil)
		repo.EXPECT().Save(gomock.Any(), gomock.AssignableToTypeOf(model.Trip{})).Return(nil)
		repo.EXPECT().AddStatusHistory(gomock.Any(), gomock.AssignableToTypeOf(model.StatusHistory{})).Return(nil)
		repo.EXPECT().InsertProcessedCommand(gomock.Any(), validCmd.CommandID, gomock.Any()).Return(true, nil)
		log.EXPECT().InfoContext(gomock.Any(), gomock.Any(), gomock.Any()).Times(1)
		m.EXPECT().IncTripsCreated(gomock.Any()).Times(1)

		uc := cmdCreate.New(repo, tx, log, m)
		trip, err := uc.Execute(context.Background(), validCmd)
		require.NoError(t, err)
		require.NotNil(t, trip)
		require.Equal(t, validCmd.DriverID, trip.DriverID)
	})

	t.Run("empty command_id", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := cmdCreate.New(NewMocktripRepository(ctrl), NewMocktxManager(ctrl), nil, nil)
		cmd := validCmd
		cmd.CommandID = uuid.Nil
		_, err := uc.Execute(context.Background(), cmd)
		var valErr *domainTrip.ValidationError
		require.ErrorAs(t, err, &valErr)
	})

	t.Run("domain validation error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := cmdCreate.New(NewMocktripRepository(ctrl), NewMocktxManager(ctrl), nil, nil)
		cmd := validCmd
		cmd.Price = -10
		_, err := uc.Execute(context.Background(), cmd)
		var valErr *domainTrip.ValidationError
		require.ErrorAs(t, err, &valErr)
	})

	t.Run("duplicate detected by HasProcessedCommand", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		repo := NewMocktripRepository(ctrl)
		tx := NewMocktxManager(ctrl)

		tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
		repo.EXPECT().HasProcessedCommand(gomock.Any(), validCmd.CommandID).Return(true, nil)

		uc := cmdCreate.New(repo, tx, nil, nil)
		_, err := uc.Execute(context.Background(), validCmd)
		require.ErrorIs(t, err, cmdCreate.ErrDuplicateCommand)
	})

	t.Run("HasProcessedCommand error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		repo := NewMocktripRepository(ctrl)
		tx := NewMocktxManager(ctrl)

		tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
		repo.EXPECT().HasProcessedCommand(gomock.Any(), validCmd.CommandID).Return(false, errors.New("db err"))

		uc := cmdCreate.New(repo, tx, nil, nil)
		_, err := uc.Execute(context.Background(), validCmd)
		require.Error(t, err)
	})

	t.Run("save error driver busy for new command", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		repo := NewMocktripRepository(ctrl)
		tx := NewMocktxManager(ctrl)

		tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
		gomock.InOrder(
			repo.EXPECT().HasProcessedCommand(gomock.Any(), validCmd.CommandID).Return(false, nil),
			repo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(domainTrip.ErrDriverBusy),
			repo.EXPECT().HasProcessedCommand(gomock.Any(), validCmd.CommandID).Return(false, nil),
		)

		uc := cmdCreate.New(repo, tx, nil, nil)
		_, err := uc.Execute(context.Background(), validCmd)
		require.ErrorIs(t, err, domainTrip.ErrDriverBusy)
	})

	t.Run("concurrent duplicate returning driver busy maps to ErrDuplicateCommand", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		repo := NewMocktripRepository(ctrl)
		tx := NewMocktxManager(ctrl)

		tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
		gomock.InOrder(
			repo.EXPECT().HasProcessedCommand(gomock.Any(), validCmd.CommandID).Return(false, nil),
			repo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(domainTrip.ErrDriverBusy),
			repo.EXPECT().HasProcessedCommand(gomock.Any(), validCmd.CommandID).Return(true, nil),
		)

		uc := cmdCreate.New(repo, tx, nil, nil)
		_, err := uc.Execute(context.Background(), validCmd)
		require.ErrorIs(t, err, cmdCreate.ErrDuplicateCommand)
	})

	t.Run("status history error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		repo := NewMocktripRepository(ctrl)
		tx := NewMocktxManager(ctrl)

		tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
		repo.EXPECT().HasProcessedCommand(gomock.Any(), validCmd.CommandID).Return(false, nil)
		repo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
		repo.EXPECT().AddStatusHistory(gomock.Any(), gomock.Any()).Return(errors.New("history err"))

		uc := cmdCreate.New(repo, tx, nil, nil)
		_, err := uc.Execute(context.Background(), validCmd)
		require.Error(t, err)
	})

	t.Run("insert processed command conflict", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		repo := NewMocktripRepository(ctrl)
		tx := NewMocktxManager(ctrl)

		tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
		repo.EXPECT().HasProcessedCommand(gomock.Any(), validCmd.CommandID).Return(false, nil)
		repo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
		repo.EXPECT().AddStatusHistory(gomock.Any(), gomock.Any()).Return(nil)
		repo.EXPECT().InsertProcessedCommand(gomock.Any(), validCmd.CommandID, gomock.Any()).Return(false, nil)

		uc := cmdCreate.New(repo, tx, nil, nil)
		_, err := uc.Execute(context.Background(), validCmd)
		require.ErrorIs(t, err, cmdCreate.ErrDuplicateCommand)
	})

	t.Run("insert processed command error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		repo := NewMocktripRepository(ctrl)
		tx := NewMocktxManager(ctrl)

		tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
		repo.EXPECT().HasProcessedCommand(gomock.Any(), validCmd.CommandID).Return(false, nil)
		repo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
		repo.EXPECT().AddStatusHistory(gomock.Any(), gomock.Any()).Return(nil)
		repo.EXPECT().InsertProcessedCommand(gomock.Any(), validCmd.CommandID, gomock.Any()).Return(false, errors.New("db err"))

		uc := cmdCreate.New(repo, tx, nil, nil)
		_, err := uc.Execute(context.Background(), validCmd)
		require.Error(t, err)
	})
}
