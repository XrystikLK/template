package container_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/XrystikLK/template/internal/config"
	"github.com/XrystikLK/template/internal/container"
)

func TestContainer_Shutdown_RespectsContextDeadline(t *testing.T) {
	cfg := &config.Config{
		HTTPAddr:        ":0",
		HTTPReadTimeout: time.Second,
		ShutdownTimeout: 50 * time.Millisecond,
		LogLevel:        "info",
		PushGRPCAddr:    "localhost:9090",
	}

	app, err := container.New(context.Background(), cfg)
	if err != nil {
		t.Skip("skipping integration container test without real database")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	start := time.Now()
	_ = app.Shutdown(ctx)
	duration := time.Since(start)

	assert.Less(t, duration, 200*time.Millisecond)
}

func TestContainer_Shutdown_ClosesDependenciesAfterWorkersExit(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pool := NewMockdbPool(ctrl)
	tel := NewMocktelemetryShutdown(ctrl)
	worker := NewMockpositionsService(ctrl)
	push := NewMockpushCloser(ctrl)
	grpcSrv := NewMockgrpcServer(ctrl)

	gomock.InOrder(
		grpcSrv.EXPECT().GracefulStop(),
		worker.EXPECT().Shutdown(gomock.Any()).Return(nil),
		push.EXPECT().Close().Return(nil),
		tel.EXPECT().Shutdown(gomock.Any()).Return(nil),
		pool.EXPECT().Close(),
	)

	app := container.NewForTest(&http.Server{ReadHeaderTimeout: time.Second}, grpcSrv, pool, tel, worker, push)

	err := app.Shutdown(context.Background())
	require.NoError(t, err)
}

func TestContainer_Shutdown_ClosesDependenciesEvenWhenWorkersTimeOut(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pool := NewMockdbPool(ctrl)
	tel := NewMocktelemetryShutdown(ctrl)
	worker := NewMockpositionsService(ctrl)
	push := NewMockpushCloser(ctrl)
	grpcSrv := NewMockgrpcServer(ctrl)

	gomock.InOrder(
		grpcSrv.EXPECT().GracefulStop(),
		worker.EXPECT().Shutdown(gomock.Any()).Return(context.DeadlineExceeded),
		push.EXPECT().Close().Return(nil),
		tel.EXPECT().Shutdown(gomock.Any()).Return(nil),
		pool.EXPECT().Close(),
	)

	app := container.NewForTest(&http.Server{ReadHeaderTimeout: time.Second}, grpcSrv, pool, tel, worker, push)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	err := app.Shutdown(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestContainer_Shutdown_StopsConsumerAndClosesDepsWhenPositionsWorkerFails(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pool := NewMockdbPool(ctrl)
	tel := NewMocktelemetryShutdown(ctrl)
	worker := NewMockpositionsService(ctrl)
	consumer := NewMockcommandsConsumer(ctrl)
	push := NewMockpushCloser(ctrl)
	grpcSrv := NewMockgrpcServer(ctrl)

	gomock.InOrder(
		grpcSrv.EXPECT().GracefulStop(),
		worker.EXPECT().Shutdown(gomock.Any()).Return(context.DeadlineExceeded),
		consumer.EXPECT().Shutdown(gomock.Any()).Return(nil),
		push.EXPECT().Close().Return(nil),
		tel.EXPECT().Shutdown(gomock.Any()).Return(nil),
		pool.EXPECT().Close(),
	)

	app := container.NewForTestWithConsumer(&http.Server{ReadHeaderTimeout: time.Second}, grpcSrv, pool, tel, worker, consumer, push)

	err := app.Shutdown(context.Background())
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
