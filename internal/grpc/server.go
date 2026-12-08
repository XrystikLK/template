package grpcserver

import (
	"context"

	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	tripv1 "github.com/XrystikLK/template/internal/generated/trip/v1"
	"github.com/XrystikLK/template/internal/grpc/interceptor"
	createHandler "github.com/XrystikLK/template/internal/grpc/trip/create"
	finishHandler "github.com/XrystikLK/template/internal/grpc/trip/finish"
	getHandler "github.com/XrystikLK/template/internal/grpc/trip/get"
	addPosHandler "github.com/XrystikLK/template/internal/grpc/trip/position/create"
	listPosHandler "github.com/XrystikLK/template/internal/grpc/trip/position/list"
	watchPosHandler "github.com/XrystikLK/template/internal/grpc/trip/position/watch"
)

type logger interface {
	InfoContext(ctx context.Context, msg string, args ...any)
	ErrorContext(ctx context.Context, msg string, args ...any)
}

type metrics interface {
	RecordRPCServerDuration(ctx context.Context, durationSec float64, method, statusCode string)
}

type TripService struct {
	tripv1.UnimplementedTripServiceServer
	create   *createHandler.Handler
	get      *getHandler.Handler
	finish   *finishHandler.Handler
	addPos   *addPosHandler.Handler
	listPos  *listPosHandler.Handler
	watchPos *watchPosHandler.Handler
}

func NewTripService(
	create *createHandler.Handler,
	get *getHandler.Handler,
	finish *finishHandler.Handler,
	addPos *addPosHandler.Handler,
	listPos *listPosHandler.Handler,
	watchPos *watchPosHandler.Handler,
) *TripService {
	return &TripService{
		create:   create,
		get:      get,
		finish:   finish,
		addPos:   addPos,
		listPos:  listPos,
		watchPos: watchPos,
	}
}

func (s *TripService) CreateTrip(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	return s.create.Handle(ctx, req)
}

func (s *TripService) GetTrip(ctx context.Context, req *tripv1.GetTripRequest) (*tripv1.Trip, error) {
	return s.get.Handle(ctx, req)
}

func (s *TripService) FinishTrip(ctx context.Context, req *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	return s.finish.Handle(ctx, req)
}

func (s *TripService) AddPosition(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	return s.addPos.Handle(ctx, req)
}

func (s *TripService) ListPositions(ctx context.Context, req *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	return s.listPos.Handle(ctx, req)
}

func (s *TripService) WatchTripPositions(req *tripv1.WatchTripPositionsRequest, stream tripv1.TripService_WatchTripPositionsServer) error {
	return s.watchPos.Handle(req, stream)
}

func NewServer(svc tripv1.TripServiceServer, tracer trace.Tracer, log logger, m metrics) *grpc.Server {
	srv := grpc.NewServer(
		grpc.ChainUnaryInterceptor(
			interceptor.UnaryTracing(tracer),
			interceptor.UnaryLogging(log),
			interceptor.UnaryMetrics(m),
			interceptor.UnaryRecover(log),
		),
		grpc.ChainStreamInterceptor(
			interceptor.StreamTracing(tracer),
			interceptor.StreamLogging(log),
			interceptor.StreamMetrics(m),
			interceptor.StreamRecover(log),
		),
	)

	tripv1.RegisterTripServiceServer(srv, svc)

	healthSrv := health.NewServer()
	healthSrv.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthSrv.SetServingStatus(tripv1.TripService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(srv, healthSrv)

	reflection.Register(srv)

	return srv
}
