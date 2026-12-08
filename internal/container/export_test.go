package container

import "net/http"

func NewForTest(
	server *http.Server,
	pool dbPool,
	tel telemetryShutdown,
	worker positionsService,
	push pushCloser,
) *Container {
	return &Container{
		server:          server,
		pool:            pool,
		telemetry:       tel,
		positionsWorker: worker,
		pushClient:      push,
	}
}
