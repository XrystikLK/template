package watch

import (
	"google.golang.org/grpc/metadata"

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	tripv1 "github.com/XrystikLK/template/internal/generated/trip/v1"
	"github.com/XrystikLK/template/internal/grpc/convert"
	"github.com/XrystikLK/template/internal/grpc/domainerror"
	"github.com/XrystikLK/template/internal/model"
)

type Handler struct {
	tripGetter tripGetter
	subscriber positionSubscriber
}

func New(tripGetter tripGetter, subscriber positionSubscriber) *Handler {
	return &Handler{
		tripGetter: tripGetter,
		subscriber: subscriber,
	}
}

func (h *Handler) Handle(req *tripv1.WatchTripPositionsRequest, stream tripv1.TripService_WatchTripPositionsServer) error {
	ctx := stream.Context()
	if req == nil {
		return domainerror.FromError(ctx, &domainTrip.ValidationError{Field: "request", Message: "is required"})
	}

	tripID, err := convert.ParseUUID(req.GetTripId(), "trip_id")
	if err != nil {
		return domainerror.FromError(ctx, err)
	}

	ch, unsubscribe := h.subscriber.Subscribe(tripID)
	defer unsubscribe()

	trip, err := h.tripGetter.Execute(ctx, tripID)
	if err != nil {
		return domainerror.FromError(ctx, err)
	}

	if trip.Status == model.StatusCompleted {
		return nil
	}

	if err := stream.SendHeader(metadata.MD{}); err != nil {
		return err
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case pos, ok := <-ch:
			if !ok {
				return nil
			}
			if err := stream.Send(convert.PositionToProto(&pos)); err != nil {
				return err
			}
		}
	}
}
