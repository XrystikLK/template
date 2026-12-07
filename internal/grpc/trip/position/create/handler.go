package create

import (
	"context"

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	tripv1 "github.com/XrystikLK/template/internal/generated/trip/v1"
	"github.com/XrystikLK/template/internal/grpc/convert"
	"github.com/XrystikLK/template/internal/grpc/domainerror"
	createPosUC "github.com/XrystikLK/template/internal/usecase/trip/position/create"
)

type Handler struct {
	uc useCase
}

func New(uc useCase) *Handler {
	return &Handler{uc: uc}
}

func (h *Handler) Handle(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	if req == nil {
		return nil, domainerror.FromError(ctx, &domainTrip.ValidationError{Field: "request", Message: "is required"})
	}

	tripID, err := convert.ParseUUID(req.GetTripId(), "trip_id")
	if err != nil {
		return nil, domainerror.FromError(ctx, err)
	}

	coords, err := convert.ProtoToCoordinates(req.GetCoordinates(), "coordinates")
	if err != nil {
		return nil, domainerror.FromError(ctx, err)
	}

	recordedAt := convert.ProtoToTime(req.GetRecordedAt())
	if recordedAt.IsZero() {
		return nil, domainerror.FromError(ctx, &domainTrip.ValidationError{Field: "recorded_at", Message: "is required"})
	}

	pos, err := h.uc.Execute(ctx, createPosUC.Command{
		TripID:      tripID,
		Coordinates: coords,
		RecordedAt:  recordedAt,
	})
	if err != nil {
		return nil, domainerror.FromError(ctx, err)
	}

	return convert.PositionToProto(pos), nil
}
