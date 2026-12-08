package container

import "net/http"

func NewForTest(
	server *http.Server,
	grpcSrv grpcServer,
	pool dbPool,
	tel telemetryShutdown,
	worker positionsService,
	push pushCloser,
) *Container {
	return &Container{
		server:          server,
		grpcServer:      grpcSrv,
		pool:            pool,
		telemetry:       tel,
		positionsWorker: worker,
		pushClient:      push,
	}
}

func NewForTestWithConsumer(
	server *http.Server,
	grpcSrv grpcServer,
	pool dbPool,
	tel telemetryShutdown,
	worker positionsService,
	consumer commandsConsumer,
	push pushCloser,
) *Container {
	return &Container{
		server:           server,
		grpcServer:       grpcSrv,
		pool:             pool,
		telemetry:        tel,
		positionsWorker:  worker,
		commandsConsumer: consumer,
		pushClient:       push,
	}
}
