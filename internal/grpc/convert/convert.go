package convert

import (
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	tripv1 "github.com/XrystikLK/template/internal/generated/trip/v1"
	"github.com/XrystikLK/template/internal/model"
)

func CoordinatesToProto(c model.Coordinates) *tripv1.Coordinates {
	return &tripv1.Coordinates{
		Latitude:  c.Latitude,
		Longitude: c.Longitude,
	}
}

func ProtoToCoordinates(c *tripv1.Coordinates, field string) (model.Coordinates, error) {
	if c == nil {
		return model.Coordinates{}, &domainTrip.ValidationError{Field: field, Message: "is required"}
	}
	return model.Coordinates{
		Latitude:  c.GetLatitude(),
		Longitude: c.GetLongitude(),
	}, nil
}

func StatusToProto(s model.Status) tripv1.TripStatus {
	switch s {
	case model.StatusActive:
		return tripv1.TripStatus_TRIP_STATUS_ACTIVE
	case model.StatusCompleted:
		return tripv1.TripStatus_TRIP_STATUS_COMPLETED
	default:
		return tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED
	}
}

func ProtoToStatus(s tripv1.TripStatus) model.Status {
	switch s {
	case tripv1.TripStatus_TRIP_STATUS_ACTIVE:
		return model.StatusActive
	case tripv1.TripStatus_TRIP_STATUS_COMPLETED:
		return model.StatusCompleted
	default:
		return ""
	}
}

func TimeToProto(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t.UTC())
}

func TimePtrToProto(t *time.Time) *timestamppb.Timestamp {
	if t == nil || t.IsZero() {
		return nil
	}
	return timestamppb.New(t.UTC())
}

func ProtoToTime(ts *timestamppb.Timestamp) time.Time {
	if ts == nil || !ts.IsValid() {
		return time.Time{}
	}
	t := ts.AsTime().UTC()
	if t.IsZero() {
		return time.Time{}
	}
	return t
}

func ProtoToTimePtr(ts *timestamppb.Timestamp) *time.Time {
	t := ProtoToTime(ts)
	if t.IsZero() {
		return nil
	}
	return &t
}

func ParseUUID(raw, field string) (uuid.UUID, error) {
	if raw == "" {
		return uuid.Nil, &domainTrip.ValidationError{Field: field, Message: "is required"}
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, &domainTrip.ValidationError{Field: field, Message: "must be a valid UUID"}
	}
	return id, nil
}

func TripToProto(t *model.Trip) *tripv1.Trip {
	if t == nil {
		return nil
	}
	return &tripv1.Trip{
		Id:             t.ID.String(),
		UserId:         t.UserID.String(),
		DriverId:       t.DriverID.String(),
		StartPoint:     CoordinatesToProto(t.StartPoint),
		EndPoint:       CoordinatesToProto(t.EndPoint),
		Price:          t.Price,
		Status:         StatusToProto(t.Status),
		StartedAt:      TimeToProto(t.StartedAt),
		FinishedAt:     TimePtrToProto(t.FinishedAt),
		LastPositionAt: TimePtrToProto(t.LastPositionAt),
	}
}

func ProtoToTrip(p *tripv1.Trip) (*model.Trip, error) {
	if p == nil {
		return nil, nil
	}
	id, err := ParseUUID(p.GetId(), "id")
	if err != nil {
		return nil, err
	}
	userID, err := ParseUUID(p.GetUserId(), "user_id")
	if err != nil {
		return nil, err
	}
	driverID, err := ParseUUID(p.GetDriverId(), "driver_id")
	if err != nil {
		return nil, err
	}
	startPoint, err := ProtoToCoordinates(p.GetStartPoint(), "start_point")
	if err != nil {
		return nil, err
	}
	endPoint, err := ProtoToCoordinates(p.GetEndPoint(), "end_point")
	if err != nil {
		return nil, err
	}
	return &model.Trip{
		ID:             id,
		UserID:         userID,
		DriverID:       driverID,
		StartPoint:     startPoint,
		EndPoint:       endPoint,
		Price:          p.GetPrice(),
		Status:         ProtoToStatus(p.GetStatus()),
		StartedAt:      ProtoToTime(p.GetStartedAt()),
		FinishedAt:     ProtoToTimePtr(p.GetFinishedAt()),
		LastPositionAt: ProtoToTimePtr(p.GetLastPositionAt()),
	}, nil
}

func PositionToProto(p *model.Position) *tripv1.Position {
	if p == nil {
		return nil
	}
	return &tripv1.Position{
		Id:          p.ID,
		TripId:      p.TripID.String(),
		Coordinates: CoordinatesToProto(p.Coordinates),
		RecordedAt:  TimeToProto(p.RecordedAt),
	}
}

func ProtoToPosition(p *tripv1.Position) (*model.Position, error) {
	if p == nil {
		return nil, nil
	}
	tripID, err := ParseUUID(p.GetTripId(), "trip_id")
	if err != nil {
		return nil, err
	}
	coords, err := ProtoToCoordinates(p.GetCoordinates(), "coordinates")
	if err != nil {
		return nil, err
	}
	return &model.Position{
		ID:          p.GetId(),
		TripID:      tripID,
		Coordinates: coords,
		RecordedAt:  ProtoToTime(p.GetRecordedAt()),
	}, nil
}

func PositionsToProto(list []model.Position) []*tripv1.Position {
	res := make([]*tripv1.Position, 0, len(list))
	for i := range list {
		res = append(res, PositionToProto(&list[i]))
	}
	return res
}
