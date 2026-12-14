package push_test

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.uber.org/goleak"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/XrystikLK/template/internal/gateway/push"
	pushv1 "github.com/XrystikLK/template/internal/generated/push/v1"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

type fakePushServer struct {
	pushv1.UnimplementedPushServiceServer
	mu         sync.Mutex
	handler    func(ctx context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error)
	lastReq    *pushv1.SendPushRequest
	lastHeader metadata.MD
}

func (f *fakePushServer) SendPush(ctx context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
	f.mu.Lock()
	f.lastReq = req
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		f.lastHeader = md.Copy()
	}
	h := f.handler
	f.mu.Unlock()
	if h != nil {
		return h(ctx, req)
	}
	return &pushv1.SendPushResponse{MessageId: "msg-1"}, nil
}

func startBufconnServer(t *testing.T, srv *fakePushServer) *push.Client {
	t.Helper()

	lis := bufconn.Listen(1024 * 1024)
	grpcSrv := grpc.NewServer()
	pushv1.RegisterPushServiceServer(grpcSrv, srv)

	go func() {
		_ = grpcSrv.Serve(lis)
	}()
	t.Cleanup(func() {
		grpcSrv.Stop()
		_ = lis.Close()
	})

	dialer := func(ctx context.Context, _ string) (net.Conn, error) {
		return lis.DialContext(ctx)
	}

	tp := sdktrace.NewTracerProvider()
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	otel.SetTextMapPropagator(propagation.TraceContext{})

	client, err := push.New("passthrough:///bufnet", 500*time.Millisecond, tp.Tracer("test"), nil, grpc.WithContextDialer(dialer))
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestNewValidation(t *testing.T) {
	_, err := push.New("", time.Second, nil, nil)
	require.Error(t, err)

	_, err = push.New("localhost:9090", 0, nil, nil)
	require.Error(t, err)

	_, err = push.New("localhost:9090", -time.Second, nil, nil)
	require.Error(t, err)
}

func TestClient_RequestPosition_SuccessAndTracePropagation(t *testing.T) {
	srv := &fakePushServer{}
	client := startBufconnServer(t, srv)

	driverID := uuid.New()
	tripID := uuid.New()

	err := client.RequestPosition(context.Background(), driverID, tripID)
	require.NoError(t, err)

	srv.mu.Lock()
	defer srv.mu.Unlock()
	require.NotNil(t, srv.lastReq)
	require.Equal(t, driverID.String(), srv.lastReq.GetRecipientId())
	require.Equal(t, pushv1.PushKind_PUSH_KIND_REQUEST_POSITION, srv.lastReq.GetKind())
	require.Equal(t, tripID.String(), srv.lastReq.GetData()["trip_id"])
	require.NotEmpty(t, srv.lastHeader.Get("traceparent"))
}

func TestClient_RequestPosition_ErrorCodes(t *testing.T) {
	tests := []struct {
		name        string
		grpcCode    codes.Code
		expectedErr error
	}{
		{name: "unavailable", grpcCode: codes.Unavailable, expectedErr: push.ErrUnavailable},
		{name: "deadline exceeded", grpcCode: codes.DeadlineExceeded, expectedErr: push.ErrDeadlineExceeded},
		{name: "resource exhausted", grpcCode: codes.ResourceExhausted, expectedErr: push.ErrResourceExhausted},
		{name: "invalid argument", grpcCode: codes.InvalidArgument, expectedErr: push.ErrClient},
		{name: "internal", grpcCode: codes.Internal, expectedErr: push.ErrUnexpected},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := &fakePushServer{
				handler: func(context.Context, *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
					return nil, status.Error(tc.grpcCode, "simulated error")
				},
			}
			client := startBufconnServer(t, srv)

			err := client.RequestPosition(context.Background(), uuid.New(), uuid.New())
			require.ErrorIs(t, err, tc.expectedErr)
		})
	}
}
