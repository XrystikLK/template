package convert_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	tripv1 "github.com/XrystikLK/template/internal/generated/trip/v1"
	"github.com/XrystikLK/template/internal/grpc/convert"
	"github.com/XrystikLK/template/internal/model"
)

func TestTripConversionRoundTrip(t *testing.T) {
	startedAt := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	finishedAt := startedAt.Add(15 * time.Minute)
	lastPosAt := startedAt.Add(10 * time.Minute)

	orig := &model.Trip{
		ID:             uuid.New(),
		UserID:         uuid.New(),
		DriverID:       uuid.New(),
		StartPoint:     model.Coordinates{Latitude: 59.9398, Longitude: 30.3146},
		EndPoint:       model.Coordinates{Latitude: 59.9290, Longitude: 30.3626},
		Price:          1450,
		Status:         model.StatusCompleted,
		StartedAt:      startedAt,
		FinishedAt:     &finishedAt,
		LastPositionAt: &lastPosAt,
	}

	protoTrip := convert.TripToProto(orig)
	require.NotNil(t, protoTrip)
	require.Equal(t, tripv1.TripStatus_TRIP_STATUS_COMPLETED, protoTrip.GetStatus())

	restored, err := convert.ProtoToTrip(protoTrip)
	require.NoError(t, err)
	require.Equal(t, orig.ID, restored.ID)
	require.Equal(t, orig.UserID, restored.UserID)
	require.Equal(t, orig.DriverID, restored.DriverID)
	require.Equal(t, orig.StartPoint, restored.StartPoint)
	require.Equal(t, orig.EndPoint, restored.EndPoint)
	require.Equal(t, orig.Price, restored.Price)
	require.Equal(t, orig.Status, restored.Status)
	require.True(t, orig.StartedAt.Equal(restored.StartedAt))
	require.NotNil(t, restored.FinishedAt)
	require.True(t, orig.FinishedAt.Equal(*restored.FinishedAt))
	require.NotNil(t, restored.LastPositionAt)
	require.True(t, orig.LastPositionAt.Equal(*restored.LastPositionAt))
}

func TestTripConversionNilAndZeroTimes(t *testing.T) {
	require.Nil(t, convert.TripToProto(nil))
	gotNil, err := convert.ProtoToTrip(nil)
	require.NoError(t, err)
	require.Nil(t, gotNil)

	zeroTime := time.Time{}
	m := &model.Trip{
		ID:             uuid.New(),
		UserID:         uuid.New(),
		DriverID:       uuid.New(),
		StartPoint:     model.Coordinates{Latitude: 0, Longitude: 0},
		EndPoint:       model.Coordinates{Latitude: 0, Longitude: 0},
		Price:          0,
		Status:         model.StatusActive,
		StartedAt:      zeroTime,
		FinishedAt:     &zeroTime,
		LastPositionAt: nil,
	}

	p := convert.TripToProto(m)
	require.Nil(t, p.GetStartedAt())
	require.Nil(t, p.GetFinishedAt())
	require.Nil(t, p.GetLastPositionAt())
	require.Equal(t, tripv1.TripStatus_TRIP_STATUS_ACTIVE, p.GetStatus())

	restored, err := convert.ProtoToTrip(p)
	require.NoError(t, err)
	require.True(t, restored.StartedAt.IsZero())
	require.Nil(t, restored.FinishedAt)
	require.Nil(t, restored.LastPositionAt)
	require.Equal(t, model.StatusActive, restored.Status)
}

func TestStatusConversionUnspecified(t *testing.T) {
	require.Equal(t, tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED, convert.StatusToProto("unknown"))
	require.Equal(t, model.Status(""), convert.ProtoToStatus(tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED))
}

func TestPositionConversionRoundTripAndNil(t *testing.T) {
	require.Nil(t, convert.PositionToProto(nil))
	gotNil, err := convert.ProtoToPosition(nil)
	require.NoError(t, err)
	require.Nil(t, gotNil)

	recordedAt := time.Date(2026, 12, 7, 12, 0, 5, 0, time.UTC)
	orig := &model.Position{
		ID:          42,
		TripID:      uuid.New(),
		Coordinates: model.Coordinates{Latitude: 59.935, Longitude: 30.335},
		RecordedAt:  recordedAt,
	}

	p := convert.PositionToProto(orig)
	require.Equal(t, int64(42), p.GetId())

	restored, err := convert.ProtoToPosition(p)
	require.NoError(t, err)
	require.Equal(t, orig.ID, restored.ID)
	require.Equal(t, orig.TripID, restored.TripID)
	require.Equal(t, orig.Coordinates, restored.Coordinates)
	require.True(t, orig.RecordedAt.Equal(restored.RecordedAt))

	list := convert.PositionsToProto([]model.Position{*orig})
	require.Len(t, list, 1)
	require.Equal(t, int64(42), list[0].GetId())
}

func TestConversionValidationErrors(t *testing.T) {
	_, err := convert.ParseUUID("", "trip_id")
	require.Error(t, err)
	_, err = convert.ParseUUID("not-a-uuid", "trip_id")
	require.Error(t, err)
	_, err = convert.ProtoToCoordinates(nil, "start_point")
	require.Error(t, err)

	_, err = convert.ProtoToTrip(&tripv1.Trip{Id: "bad"})
	require.Error(t, err)
	_, err = convert.ProtoToPosition(&tripv1.Position{TripId: "bad"})
	require.Error(t, err)
}
