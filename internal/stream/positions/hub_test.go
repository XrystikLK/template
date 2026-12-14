package positions_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/XrystikLK/template/internal/model"
	"github.com/XrystikLK/template/internal/stream/positions"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestHub_MultipleSubscribersReceiveAllPositions(t *testing.T) {
	hub := positions.NewHub(4)
	defer hub.Close()

	tripID := uuid.New()
	sub1, unsub1 := hub.Subscribe(tripID)
	defer unsub1()
	sub2, unsub2 := hub.Subscribe(tripID)
	defer unsub2()

	pos := model.Position{
		ID:          1,
		TripID:      tripID,
		Coordinates: model.Coordinates{Latitude: 59.93, Longitude: 30.33},
		RecordedAt:  time.Now().UTC(),
	}
	hub.Publish(pos)

	got1, ok1 := <-sub1.Positions()
	require.True(t, ok1)
	require.Equal(t, pos.ID, got1.ID)

	got2, ok2 := <-sub2.Positions()
	require.True(t, ok2)
	require.Equal(t, pos.ID, got2.ID)
}

func TestHub_CloseTripClosesSubscribers(t *testing.T) {
	hub := positions.NewHub(4)
	defer hub.Close()

	tripID := uuid.New()
	otherTripID := uuid.New()
	sub, unsub := hub.Subscribe(tripID)
	defer unsub()
	otherSub, unsubOther := hub.Subscribe(otherTripID)
	defer unsubOther()

	hub.CloseTrip(tripID)

	_, ok := <-sub.Positions()
	require.False(t, ok)
	require.Equal(t, positions.CloseReasonTripFinished, sub.CloseReason())

	hub.Publish(model.Position{ID: 7, TripID: otherTripID})
	got, ok := <-otherSub.Positions()
	require.True(t, ok)
	require.Equal(t, int64(7), got.ID)
}

func TestHub_SlowSubscriberDisconnectedWithoutBlockingFast(t *testing.T) {
	hub := positions.NewHub(1)
	defer hub.Close()

	tripID := uuid.New()
	slowSub, unsubSlow := hub.Subscribe(tripID)
	defer unsubSlow()
	fastSub, unsubFast := hub.Subscribe(tripID)
	defer unsubFast()

	hub.Publish(model.Position{ID: 1, TripID: tripID})
	gotFast1 := <-fastSub.Positions()
	require.Equal(t, int64(1), gotFast1.ID)

	hub.Publish(model.Position{ID: 2, TripID: tripID})
	gotFast2 := <-fastSub.Positions()
	require.Equal(t, int64(2), gotFast2.ID)

	gotSlow1, ok := <-slowSub.Positions()
	require.True(t, ok)
	require.Equal(t, int64(1), gotSlow1.ID)
	_, ok = <-slowSub.Positions()
	require.False(t, ok)
	require.Equal(t, positions.CloseReasonSlowClient, slowSub.CloseReason())
}

func TestHub_ClosePreventsNewSubscriptions(t *testing.T) {
	hub := positions.NewHub(2)
	tripID := uuid.New()
	sub, unsub := hub.Subscribe(tripID)
	defer unsub()

	hub.Close()
	_, ok := <-sub.Positions()
	require.False(t, ok)
	require.Equal(t, positions.CloseReasonHubClosed, sub.CloseReason())

	subAfter, unsubAfter := hub.Subscribe(tripID)
	defer unsubAfter()
	_, ok = <-subAfter.Positions()
	require.False(t, ok)
	require.Equal(t, positions.CloseReasonHubClosed, subAfter.CloseReason())
}
