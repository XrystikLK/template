package create

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	"github.com/XrystikLK/template/internal/model"
	createUC "github.com/XrystikLK/template/internal/usecase/trip/create"
)

var ErrDuplicateCommand = errors.New("command already processed")

type Command struct {
	CommandID  uuid.UUID
	UserID     uuid.UUID
	DriverID   uuid.UUID
	StartPoint model.Coordinates
	EndPoint   model.Coordinates
	Price      int64
}

type UseCase struct {
	repo      tripRepository
	txManager txManager
	logger    logger
	metrics   metrics
}

func New(repo tripRepository, txManager txManager, logger logger, metrics metrics) *UseCase {
	return &UseCase{
		repo:      repo,
		txManager: txManager,
		logger:    logger,
		metrics:   metrics,
	}
}

func (uc *UseCase) Execute(ctx context.Context, cmd Command) (*model.Trip, error) {
	if cmd.CommandID == uuid.Nil {
		return nil, &domainTrip.ValidationError{Field: "command_id", Message: "cannot be empty"}
	}

	now := time.Now().UTC()
	tripModel, err := createUC.BuildTrip(createUC.Request{
		UserID:     cmd.UserID,
		DriverID:   cmd.DriverID,
		StartPoint: cmd.StartPoint,
		EndPoint:   cmd.EndPoint,
		Price:      cmd.Price,
	}, now)
	if err != nil {
		return nil, err
	}

	err = uc.txManager.Do(ctx, func(txCtx context.Context) error {
		exists, checkErr := uc.repo.HasProcessedCommand(txCtx, cmd.CommandID)
		if checkErr != nil {
			return checkErr
		}
		if exists {
			return ErrDuplicateCommand
		}

		if saveErr := uc.repo.Save(txCtx, tripModel); saveErr != nil {
			return saveErr
		}

		history := model.StatusHistory{
			TripID:     tripModel.ID,
			FromStatus: nil,
			ToStatus:   model.StatusActive,
			ChangedAt:  now,
		}
		if histErr := uc.repo.AddStatusHistory(txCtx, history); histErr != nil {
			return histErr
		}

		inserted, insErr := uc.repo.InsertProcessedCommand(txCtx, cmd.CommandID, tripModel.ID)
		if insErr != nil {
			return insErr
		}
		if !inserted {
			return ErrDuplicateCommand
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, domainTrip.ErrDriverBusy) {
			if exists, checkErr := uc.repo.HasProcessedCommand(ctx, cmd.CommandID); checkErr == nil && exists {
				return nil, ErrDuplicateCommand
			}
		}
		return nil, err
	}

	if uc.logger != nil {
		uc.logger.InfoContext(ctx, "trip created from command", "trip_id", tripModel.ID.String(), "command_id", cmd.CommandID.String())
	}
	if uc.metrics != nil {
		uc.metrics.IncTripsCreated(ctx)
	}

	return &tripModel, nil
}
