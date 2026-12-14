package watch_test

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	tripv1 "github.com/XrystikLK/template/internal/generated/trip/v1"
	"github.com/XrystikLK/template/internal/grpc/trip/position/watch"
	"github.com/XrystikLK/template/internal/model"
	streamPositions "github.com/XrystikLK/template/internal/stream/positions"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

type watchOnlyServer struct {
	tripv1.UnimplementedTripServiceServer
	handler *watch.Handler
}

func (s *watchOnlyServer) WatchTripPositions(req *tripv1.WatchTripPositionsRequest, stream tripv1.TripService_WatchTripPositionsServer) error {
	return s.handler.Handle(req, stream)
}

func startWatchTestClient(t *testing.T, h *watch.Handler) tripv1.TripServiceClient {
	t.Helper()

	lis := bufconn.Listen(1024 * 1024)
	srv := grpc.NewServer()
	tripv1.RegisterTripServiceServer(srv, &watchOnlyServer{handler: h})
	go func() {
		_ = srv.Serve(lis)
	}()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})

	dialer := func(ctx context.Context, _ string) (net.Conn, error) {
		return lis.DialContext(ctx)
	}
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(dialer),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	return tripv1.NewTripServiceClient(conn)
}

func TestWatchTripPositions_MultipleSubscribersAndFinishClosesStream(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	tripID := uuid.New()
	getter := NewMocktripGetter(ctrl)
	getter.EXPECT().Execute(gomock.Any(), tripID).Return(&model.Trip{ID: tripID, Status: model.StatusActive}, nil).Times(2)

	hub := streamPositions.NewHub(4)
	defer hub.Close()

	client := startWatchTestClient(t, watch.New(getter, hub))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stream1, err := client.WatchTripPositions(ctx, &tripv1.WatchTripPositionsRequest{TripId: tripID.String()})
	require.NoError(t, err)
	_, err = stream1.Header()
	require.NoError(t, err)

	stream2, err := client.WatchTripPositions(ctx, &tripv1.WatchTripPositionsRequest{TripId: tripID.String()})
	require.NoError(t, err)
	_, err = stream2.Header()
	require.NoError(t, err)

	hub.Publish(model.Position{
		ID:          1,
		TripID:      tripID,
		Coordinates: model.Coordinates{Latitude: 59.93, Longitude: 30.33},
		RecordedAt:  time.Now().UTC(),
	})

	pos1, err := stream1.Recv()
	require.NoError(t, err)
	require.Equal(t, int64(1), pos1.GetId())

	pos2, err := stream2.Recv()
	require.NoError(t, err)
	require.Equal(t, int64(1), pos2.GetId())

	hub.CloseTrip(tripID)

	_, err = stream1.Recv()
	require.True(t, errors.Is(err, io.EOF))
	_, err = stream2.Recv()
	require.True(t, errors.Is(err, io.EOF))
}

func TestWatchTripPositions_ErrorsAndCancel(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	getter := NewMocktripGetter(ctrl)
	hub := streamPositions.NewHub(2)
	defer hub.Close()

	client := startWatchTestClient(t, watch.New(getter, hub))

	t.Run("invalid uuid", func(t *testing.T) {
		stream, err := client.WatchTripPositions(context.Background(), &tripv1.WatchTripPositionsRequest{TripId: "bad"})
		require.NoError(t, err)
		_, err = stream.Recv()
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("trip not found", func(t *testing.T) {
		tripID := uuid.New()
		getter.EXPECT().Execute(gomock.Any(), tripID).Return(nil, domainTrip.ErrTripNotFound)
		stream, err := client.WatchTripPositions(context.Background(), &tripv1.WatchTripPositionsRequest{TripId: tripID.String()})
		require.NoError(t, err)
		_, err = stream.Recv()
		require.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("completed trip closes immediately", func(t *testing.T) {
		tripID := uuid.New()
		getter.EXPECT().Execute(gomock.Any(), tripID).Return(&model.Trip{ID: tripID, Status: model.StatusCompleted}, nil)
		stream, err := client.WatchTripPositions(context.Background(), &tripv1.WatchTripPositionsRequest{TripId: tripID.String()})
		require.NoError(t, err)
		_, err = stream.Recv()
		require.True(t, errors.Is(err, io.EOF))
	})

	t.Run("client disconnect cleans up goroutine", func(t *testing.T) {
		tripID := uuid.New()
		getter.EXPECT().Execute(gomock.Any(), tripID).Return(&model.Trip{ID: tripID, Status: model.StatusActive}, nil)
		ctx, cancel := context.WithCancel(context.Background())
		stream, err := client.WatchTripPositions(ctx, &tripv1.WatchTripPositionsRequest{TripId: tripID.String()})
		require.NoError(t, err)
		_, err = stream.Header()
		require.NoError(t, err)
		cancel()
		_, _ = stream.Recv()
	})

	t.Run("concurrent finish during trip lookup closes stream without hanging", func(t *testing.T) {
		tripID := uuid.New()
		getter.EXPECT().Execute(gomock.Any(), tripID).DoAndReturn(func(_ context.Context, id uuid.UUID) (*model.Trip, error) {
			hub.CloseTrip(id)
			return &model.Trip{ID: id, Status: model.StatusActive}, nil
		})
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		stream, err := client.WatchTripPositions(ctx, &tripv1.WatchTripPositionsRequest{TripId: tripID.String()})
		require.NoError(t, err)
		_, err = stream.Recv()
		require.True(t, errors.Is(err, io.EOF))
	})
}

func TestWatchTripPositions_SlowClientDisconnectedWithoutBlockingFast(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	tripID := uuid.New()
	getter := NewMocktripGetter(ctrl)
	getter.EXPECT().Execute(gomock.Any(), tripID).Return(&model.Trip{ID: tripID, Status: model.StatusActive}, nil).Times(2)

	hub := streamPositions.NewHub(1)
	defer hub.Close()

	h := watch.New(getter, hub)
	client := startWatchTestClient(t, h)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	fastStream, err := client.WatchTripPositions(ctx, &tripv1.WatchTripPositionsRequest{TripId: tripID.String()})
	require.NoError(t, err)
	_, err = fastStream.Header()
	require.NoError(t, err)

	slowStream := NewMockTripService_WatchTripPositionsServer[tripv1.Position](ctrl)
	slowStream.EXPECT().Context().Return(ctx).AnyTimes()
	slowHeaderSent := make(chan struct{})
	slowStream.EXPECT().SendHeader(metadata.MD{}).DoAndReturn(func(metadata.MD) error {
		close(slowHeaderSent)
		return nil
	})

	slowSendStarted := make(chan struct{})
	releaseSlowSend := make(chan struct{})
	gomock.InOrder(
		slowStream.EXPECT().Send(gomock.Any()).DoAndReturn(func(*tripv1.Position) error {
			close(slowSendStarted)
			<-releaseSlowSend
			return nil
		}),
		slowStream.EXPECT().Send(gomock.Any()).Return(nil).MaxTimes(1),
	)

	slowDone := make(chan error, 1)
	go func() {
		slowDone <- h.Handle(&tripv1.WatchTripPositionsRequest{TripId: tripID.String()}, slowStream)
	}()
	<-slowHeaderSent

	hub.Publish(model.Position{ID: 1, TripID: tripID, RecordedAt: time.Now().UTC()})
	<-slowSendStarted
	pos1, err := fastStream.Recv()
	require.NoError(t, err)
	require.Equal(t, int64(1), pos1.GetId())

	hub.Publish(model.Position{ID: 2, TripID: tripID, RecordedAt: time.Now().UTC()})
	pos2, err := fastStream.Recv()
	require.NoError(t, err)
	require.Equal(t, int64(2), pos2.GetId())

	hub.Publish(model.Position{ID: 3, TripID: tripID, RecordedAt: time.Now().UTC()})
	pos3, err := fastStream.Recv()
	require.NoError(t, err)
	require.Equal(t, int64(3), pos3.GetId())

	close(releaseSlowSend)
	require.Equal(t, codes.ResourceExhausted, status.Code(<-slowDone))

	hub.CloseTrip(tripID)
	_, err = fastStream.Recv()
	require.True(t, errors.Is(err, io.EOF))
}
