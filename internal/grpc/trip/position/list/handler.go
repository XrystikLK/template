package list

import (
	"context"

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	tripv1 "github.com/XrystikLK/template/internal/generated/trip/v1"
	"github.com/XrystikLK/template/internal/grpc/convert"
	"github.com/XrystikLK/template/internal/grpc/domainerror"
)

type Handler struct {
	uc useCase
}

func New(uc useCase) *Handler {
	return &Handler{uc: uc}
}

func (h *Handler) Handle(ctx context.Context, req *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	if req == nil {
		return nil, domainerror.FromError(ctx, &domainTrip.ValidationError{Field: "request", Message: "is required"})
	}

	tripID, err := convert.ParseUUID(req.GetTripId(), "trip_id")
	if err != nil {
		return nil, domainerror.FromError(ctx, err)
	}

	positions, err := h.uc.Execute(ctx, tripID)
	if err != nil {
		return nil, domainerror.FromError(ctx, err)
	}

	return &tripv1.ListPositionsResponse{
		Positions: convert.PositionsToProto(positions),
	}, nil
}
