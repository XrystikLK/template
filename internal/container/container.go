package container

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/XrystikLK/template/internal/config"
	"github.com/XrystikLK/template/internal/consumer/tripcommands"
	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	"github.com/XrystikLK/template/internal/gateway/push"
	api "github.com/XrystikLK/template/internal/generated"
	grpcTransport "github.com/XrystikLK/template/internal/grpc"
	grpcCreateHandler "github.com/XrystikLK/template/internal/grpc/trip/create"
	grpcFinishHandler "github.com/XrystikLK/template/internal/grpc/trip/finish"
	grpcGetHandler "github.com/XrystikLK/template/internal/grpc/trip/get"
	grpcCreatePosHandler "github.com/XrystikLK/template/internal/grpc/trip/position/create"
	grpcListPosHandler "github.com/XrystikLK/template/internal/grpc/trip/position/list"
	grpcWatchPosHandler "github.com/XrystikLK/template/internal/grpc/trip/position/watch"
	httpTransport "github.com/XrystikLK/template/internal/http"
	"github.com/XrystikLK/template/internal/http/domainerror"
	"github.com/XrystikLK/template/internal/http/middleware"
	createHandler "github.com/XrystikLK/template/internal/http/trip/create"
	finishHandler "github.com/XrystikLK/template/internal/http/trip/finish"
	getHandler "github.com/XrystikLK/template/internal/http/trip/get"
	createPositionHandler "github.com/XrystikLK/template/internal/http/trip/position/create"
	listPositionsHandler "github.com/XrystikLK/template/internal/http/trip/position/list"
	"github.com/XrystikLK/template/internal/infra/kafka"
	"github.com/XrystikLK/template/internal/infra/postgres"
	"github.com/XrystikLK/template/internal/infra/postgres/transaction"
	"github.com/XrystikLK/template/internal/infra/telemetry"
	repoTrip "github.com/XrystikLK/template/internal/repository/trip"
	streamPositions "github.com/XrystikLK/template/internal/stream/positions"
	cmdCreateUC "github.com/XrystikLK/template/internal/usecase/trip/command/create"
	createUC "github.com/XrystikLK/template/internal/usecase/trip/create"
	finishUC "github.com/XrystikLK/template/internal/usecase/trip/finish"
	getUC "github.com/XrystikLK/template/internal/usecase/trip/get"
	createPositionUC "github.com/XrystikLK/template/internal/usecase/trip/position/create"
	listPositionsUC "github.com/XrystikLK/template/internal/usecase/trip/position/list"
	workerPositions "github.com/XrystikLK/template/internal/worker/positions"
)

type Container struct {
	server           *http.Server
	grpcServer       grpcServer
	grpcAddr         string
	pool             dbPool
	telemetry        telemetryShutdown
	logger           *slog.Logger
	positionsWorker  positionsService
	commandsConsumer commandsConsumer
	kafkaProducer    kafkaProducerCloser
	positionHub      positionHubCloser
	workerCtx        context.Context
	pushClient       pushCloser
}

func New(ctx context.Context, cfg *config.Config) (*Container, error) {
	logger := telemetry.NewLogger(cfg.LogLevel, cfg.OtelServiceName)

	tel, err := telemetry.Setup(ctx, cfg)
	if err != nil {
		return nil, err
	}

	pool, err := postgres.NewPool(ctx, cfg)
	if err != nil {
		_ = tel.Shutdown(ctx)
		return nil, err
	}

	pushGateway, err := push.New(cfg.PushGRPCAddr, cfg.PushRequestTimeout, tel.Tracer, tel.Metrics)
	if err != nil {
		pool.Close()
		_ = tel.Shutdown(ctx)
		return nil, err
	}

	txManager := transaction.NewManager(pool)
	tripRepo := repoTrip.New(pool, cfg.DatabaseQueryTimeout)

	positionsWorker := workerPositions.NewService(
		tripRepo,
		pushGateway,
		nil,
		cfg.PositionQueueSize,
		cfg.PositionWorkers,
		cfg.PositionCheckInterval,
		cfg.PositionStaleAfter,
		cfg.PositionScanBatchSize,
		cfg.PushRequestTimeout,
		tel.Tracer,
		logger,
		tel.Metrics,
	)

	workerCtx := context.WithoutCancel(ctx)
	var (
		kafkaProd *kafka.Producer
		consumer  *tripcommands.Consumer
	)
	if len(cfg.BrokerBrokers) > 0 {
		kafkaProd, err = kafka.NewProducer(cfg.BrokerBrokers, cfg.TripEventsTopic, cfg.TripCommandsDLQTopic, cfg.BrokerPublishTimeout, tel.Tracer, tel.Metrics)
		if err != nil {
			_ = pushGateway.Close()
			pool.Close()
			_ = tel.Shutdown(ctx)
			return nil, err
		}

		cmdCreateUseCase := cmdCreateUC.New(tripRepo, txManager, logger, tel.Metrics)
		processor := tripcommands.NewProcessor(cmdCreateUseCase, kafkaProd, tel.Tracer, logger, tel.Metrics)
		consumer, err = tripcommands.NewConsumer(
			workerCtx,
			cfg.BrokerBrokers,
			cfg.ConsumerGroup,
			cfg.TripCommandsTopic,
			cfg.BrokerCommitTimeout,
			cfg.BrokerLagPollInterval,
			processor,
			logger,
			tel.Metrics,
		)
		if err != nil {
			kafkaProd.Close()
			_ = pushGateway.Close()
			pool.Close()
			_ = tel.Shutdown(ctx)
			return nil, err
		}
	}

	positionHub := streamPositions.NewHub(32)

	createUseCase := createUC.New(tripRepo, txManager, logger, tel.Metrics)
	getUseCase := getUC.New(tripRepo)
	var finishUseCase *finishUC.UseCase
	if kafkaProd != nil {
		finishUseCase = finishUC.New(tripRepo, txManager, logger, tel.Metrics, kafkaProd, positionHub)
	} else {
		finishUseCase = finishUC.New(tripRepo, txManager, logger, tel.Metrics, nil, positionHub)
	}
	createPositionUseCase := createPositionUC.New(tripRepo, txManager, tel.Metrics, positionsWorker, positionHub)
	listPositionsUseCase := listPositionsUC.New(tripRepo)

	createH := createHandler.New(createUseCase)
	getH := getHandler.New(getUseCase)
	finishH := finishHandler.New(finishUseCase)
	createPosH := createPositionHandler.New(createPositionUseCase)
	listPosH := listPositionsHandler.New(listPositionsUseCase)

	srv := httpTransport.NewServer(createH, getH, finishH, createPosH, listPosH, pool, cfg.DatabaseConnectTimeout)

	r := chi.NewRouter()
	r.Use(middleware.Recover(logger))
	r.Use(middleware.Tracing(tel.Tracer))
	r.Use(middleware.Logging(logger))
	r.Use(middleware.Metrics(tel.Metrics))

	api.HandlerWithOptions(srv, api.ChiServerOptions{
		BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			domainerror.Write(w, r, &domainTrip.ValidationError{
				Field:   "parameters",
				Message: err.Error(),
			})
		},
	})

	httpServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           r,
		ReadTimeout:       cfg.HTTPReadTimeout,
		ReadHeaderTimeout: cfg.HTTPReadHeaderTimeout,
		WriteTimeout:      cfg.HTTPWriteTimeout,
		IdleTimeout:       cfg.HTTPIdleTimeout,
	}

	grpcTripSvc := grpcTransport.NewTripService(
		grpcCreateHandler.New(createUseCase),
		grpcGetHandler.New(getUseCase),
		grpcFinishHandler.New(finishUseCase),
		grpcCreatePosHandler.New(createPositionUseCase),
		grpcListPosHandler.New(listPositionsUseCase),
		grpcWatchPosHandler.New(getUseCase, positionHub),
	)
	grpcSrv := grpcTransport.NewServer(grpcTripSvc, tel.Tracer, logger, tel.Metrics)

	var (
		consumerIface commandsConsumer
		producerIface kafkaProducerCloser
	)
	if consumer != nil {
		consumerIface = consumer
	}
	if kafkaProd != nil {
		producerIface = kafkaProd
	}

	return &Container{
		server:           httpServer,
		grpcServer:       grpcSrv,
		grpcAddr:         cfg.GRPCAddr,
		pool:             pool,
		telemetry:        tel,
		logger:           logger,
		positionsWorker:  positionsWorker,
		commandsConsumer: consumerIface,
		kafkaProducer:    producerIface,
		positionHub:      positionHub,
		workerCtx:        workerCtx,
		pushClient:       pushGateway,
	}, nil
}

func (c *Container) Start() error {
	if c.positionsWorker != nil {
		c.positionsWorker.Start(c.workerCtx)
	}
	if c.commandsConsumer != nil {
		c.commandsConsumer.Start(c.workerCtx)
	}

	if c.grpcServer == nil || c.grpcAddr == "" {
		return c.server.ListenAndServe()
	}

	lis, err := net.Listen("tcp", c.grpcAddr)
	if err != nil {
		return err
	}

	errCh := make(chan error, 2)
	go func() {
		errCh <- c.grpcServer.Serve(lis)
	}()
	go func() {
		errCh <- c.server.ListenAndServe()
	}()

	return <-errCh
}

func (c *Container) Shutdown(ctx context.Context) error {
	var shutdownErr error

	serverErr := c.server.Shutdown(ctx)
	if serverErr != nil {
		_ = c.server.Close()
		shutdownErr = errors.Join(shutdownErr, serverErr)
	}

	if c.positionHub != nil {
		c.positionHub.Close()
	}

	if c.grpcServer != nil {
		grpcDone := make(chan struct{})
		go func() {
			c.grpcServer.GracefulStop()
			close(grpcDone)
		}()

		select {
		case <-grpcDone:
		case <-ctx.Done():
			c.grpcServer.Stop()
			<-grpcDone
		}
	}

	if c.positionsWorker != nil {
		if workerErr := c.positionsWorker.Shutdown(ctx); workerErr != nil {
			shutdownErr = errors.Join(shutdownErr, workerErr)
		}
	}

	if c.commandsConsumer != nil {
		if consumerErr := c.commandsConsumer.Shutdown(ctx); consumerErr != nil {
			shutdownErr = errors.Join(shutdownErr, consumerErr)
		}
	}

	if c.pushClient != nil {
		if pushErr := c.pushClient.Close(); pushErr != nil {
			shutdownErr = errors.Join(shutdownErr, pushErr)
		}
	}

	if c.kafkaProducer != nil {
		c.kafkaProducer.Close()
	}

	if c.telemetry != nil {
		if telErr := c.telemetry.Shutdown(ctx); telErr != nil {
			shutdownErr = errors.Join(shutdownErr, telErr)
		}
	}

	if c.pool != nil {
		poolClosed := make(chan struct{})
		go func() {
			c.pool.Close()
			close(poolClosed)
		}()

		select {
		case <-poolClosed:
		case <-ctx.Done():
		}
	}

	if shutdownErr != nil {
		return shutdownErr
	}
	return ctx.Err()
}

func (c *Container) Addr() string {
	return c.server.Addr
}

func (c *Container) GRPCAddr() string {
	return c.grpcAddr
}

func (c *Container) Logger() *slog.Logger {
	return c.logger
}
