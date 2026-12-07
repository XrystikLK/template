package push

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelCodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pushv1 "github.com/XrystikLK/template/internal/generated/push/v1"
)

const sendPushMethod = "/tripgo.push.v1.PushService/SendPush"

var (
	ErrClient            = errors.New("push service client error")
	ErrUnavailable       = errors.New("push service unavailable")
	ErrDeadlineExceeded  = errors.New("push service deadline exceeded")
	ErrResourceExhausted = errors.New("push service resource exhausted")
	ErrUnexpected        = errors.New("push service unexpected error")
)

type logger interface {
	WarnContext(ctx context.Context, msg string, args ...any)
	ErrorContext(ctx context.Context, msg string, args ...any)
}

type metrics interface {
	RecordRPCClientDuration(ctx context.Context, durationSec float64, method, statusCode string)
}

type metadataCarrier metadata.MD

func (mc metadataCarrier) Get(key string) string {
	vals := metadata.MD(mc).Get(key)
	if len(vals) == 0 {
		return ""
	}
	return vals[0]
}

func (mc metadataCarrier) Set(key, val string) {
	metadata.MD(mc).Set(key, val)
}

func (mc metadataCarrier) Keys() []string {
	keys := make([]string, 0, len(mc))
	for k := range mc {
		keys = append(keys, k)
	}
	return keys
}

type Client struct {
	conn    *grpc.ClientConn
	client  pushv1.PushServiceClient
	timeout time.Duration
	tracer  trace.Tracer
	logger  logger
	metrics metrics
}

func New(target string, timeout time.Duration, tracer trace.Tracer, log logger, m metrics, opts ...grpc.DialOption) (*Client, error) {
	if strings.TrimSpace(target) == "" {
		return nil, errors.New("push service gRPC address cannot be empty")
	}
	if timeout <= 0 {
		timeout = time.Second
	}

	dialOpts := make([]grpc.DialOption, 0, 1+len(opts))
	dialOpts = append(dialOpts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	dialOpts = append(dialOpts, opts...)

	conn, err := grpc.NewClient(target, dialOpts...)
	if err != nil {
		return nil, fmt.Errorf("failed to create push gRPC client: %w", err)
	}

	return &Client{
		conn:    conn,
		client:  pushv1.NewPushServiceClient(conn),
		timeout: timeout,
		tracer:  tracer,
		logger:  log,
		metrics: m,
	}, nil
}

func (c *Client) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

func (c *Client) RequestPosition(ctx context.Context, driverID, tripID uuid.UUID) error {
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	var span trace.Span
	if c.tracer != nil {
		callCtx, span = c.tracer.Start(callCtx, sendPushMethod,
			trace.WithSpanKind(trace.SpanKindClient),
			trace.WithAttributes(
				attribute.String("rpc.system", "grpc"),
				attribute.String("rpc.method", sendPushMethod),
				attribute.String("driver_id", driverID.String()),
				attribute.String("trip_id", tripID.String()),
			),
		)
		defer span.End()
	}

	md := metadata.New(nil)
	otel.GetTextMapPropagator().Inject(callCtx, metadataCarrier(md))
	callCtx = metadata.NewOutgoingContext(callCtx, md)

	start := time.Now()
	_, err := c.client.SendPush(callCtx, &pushv1.SendPushRequest{
		RequestId:   uuid.NewString(),
		RecipientId: driverID.String(),
		Kind:        pushv1.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data: map[string]string{
			"trip_id": tripID.String(),
		},
	})
	duration := time.Since(start).Seconds()
	code := status.Code(err)

	if c.metrics != nil {
		c.metrics.RecordRPCClientDuration(callCtx, duration, sendPushMethod, code.String())
	}
	if span != nil {
		span.SetAttributes(attribute.String("rpc.grpc.status_code", code.String()))
	}

	if err == nil {
		return nil
	}

	mappedErr := mapGRPCError(code, err)
	if span != nil {
		span.RecordError(mappedErr)
		span.SetStatus(otelCodes.Error, mappedErr.Error())
	}
	if c.logger != nil {
		c.logger.WarnContext(callCtx, "push service gRPC request failed",
			"rpc.method", sendPushMethod,
			"rpc.grpc.status_code", code.String(),
			"trip_id", tripID.String(),
			"driver_id", driverID.String(),
			"error", err.Error(),
		)
	}
	return mappedErr
}

func mapGRPCError(code codes.Code, err error) error {
	switch code {
	case codes.Unavailable:
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	case codes.DeadlineExceeded:
		return fmt.Errorf("%w: %v", ErrDeadlineExceeded, err)
	case codes.ResourceExhausted:
		return fmt.Errorf("%w: %v", ErrResourceExhausted, err)
	case codes.InvalidArgument:
		return fmt.Errorf("%w: %v", ErrClient, err)
	default:
		return fmt.Errorf("%w: %v", ErrUnexpected, err)
	}
}
