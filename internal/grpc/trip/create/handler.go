package create

import (
	"context"

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	tripv1 "github.com/XrystikLK/template/internal/generated/trip/v1"
	"github.com/XrystikLK/template/internal/grpc/convert"
	"github.com/XrystikLK/template/internal/grpc/domainerror"
	createUC "github.com/XrystikLK/template/internal/usecase/trip/create"
)

type Handler struct {
	uc useCase
}

func New(uc useCase) *Handler {
	return &Handler{uc: uc}
}

func (h *Handler) Handle(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	if req == nil {
		return nil, domainerror.FromError(ctx, &domainTrip.ValidationError{Field: "request", Message: "is required"})
	}

	userID, err := convert.ParseUUID(req.GetUserId(), "user_id")
	if err != nil {
		return nil, domainerror.FromError(ctx, err)
	}

	driverID, err := convert.ParseUUID(req.GetDriverId(), "driver_id")
	if err != nil {
		return nil, domainerror.FromError(ctx, err)
	}

	startPoint, err := convert.ProtoToCoordinates(req.GetStartPoint(), "start_point")
	if err != nil {
		return nil, domainerror.FromError(ctx, err)
	}

	endPoint, err := convert.ProtoToCoordinates(req.GetEndPoint(), "end_point")
	if err != nil {
		return nil, domainerror.FromError(ctx, err)
	}

	trip, err := h.uc.Execute(ctx, createUC.Request{
		UserID:     userID,
		DriverID:   driverID,
		StartPoint: startPoint,
		EndPoint:   endPoint,
		Price:      req.GetPrice(),
	})
	if err != nil {
		return nil, domainerror.FromError(ctx, err)
	}

	return convert.TripToProto(trip), nil
}
