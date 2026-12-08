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
	ch1, unsub1 := hub.Subscribe(tripID)
	defer unsub1()
	ch2, unsub2 := hub.Subscribe(tripID)
	defer unsub2()

	pos := model.Position{
		ID:          1,
		TripID:      tripID,
		Coordinates: model.Coordinates{Latitude: 59.93, Longitude: 30.33},
		RecordedAt:  time.Now().UTC(),
	}
	hub.Publish(pos)

	got1, ok1 := <-ch1
	require.True(t, ok1)
	require.Equal(t, pos.ID, got1.ID)

	got2, ok2 := <-ch2
	require.True(t, ok2)
	require.Equal(t, pos.ID, got2.ID)
}

func TestHub_CloseTripClosesSubscribers(t *testing.T) {
	hub := positions.NewHub(4)
	defer hub.Close()

	tripID := uuid.New()
	otherTripID := uuid.New()
	ch, unsub := hub.Subscribe(tripID)
	defer unsub()
	otherCh, unsubOther := hub.Subscribe(otherTripID)
	defer unsubOther()

	hub.CloseTrip(tripID)

	_, ok := <-ch
	require.False(t, ok)

	hub.Publish(model.Position{ID: 7, TripID: otherTripID})
	got, ok := <-otherCh
	require.True(t, ok)
	require.Equal(t, int64(7), got.ID)
}

func TestHub_SlowSubscriberDisconnectedWithoutBlockingFast(t *testing.T) {
	hub := positions.NewHub(1)
	defer hub.Close()

	tripID := uuid.New()
	slowCh, unsubSlow := hub.Subscribe(tripID)
	defer unsubSlow()
	fastCh, unsubFast := hub.Subscribe(tripID)
	defer unsubFast()

	hub.Publish(model.Position{ID: 1, TripID: tripID})
	gotFast1 := <-fastCh
	require.Equal(t, int64(1), gotFast1.ID)

	hub.Publish(model.Position{ID: 2, TripID: tripID})
	gotFast2 := <-fastCh
	require.Equal(t, int64(2), gotFast2.ID)

	gotSlow1, ok := <-slowCh
	require.True(t, ok)
	require.Equal(t, int64(1), gotSlow1.ID)
	_, ok = <-slowCh
	require.False(t, ok)
}

func TestHub_ClosePreventsNewSubscriptions(t *testing.T) {
	hub := positions.NewHub(2)
	tripID := uuid.New()
	ch, unsub := hub.Subscribe(tripID)
	defer unsub()

	hub.Close()
	_, ok := <-ch
	require.False(t, ok)

	chAfter, unsubAfter := hub.Subscribe(tripID)
	defer unsubAfter()
	_, ok = <-chAfter
	require.False(t, ok)
}
