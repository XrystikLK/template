package tripcommands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelCodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	"github.com/XrystikLK/template/internal/infra/kafka"
	"github.com/XrystikLK/template/internal/model"
	cmdCreate "github.com/XrystikLK/template/internal/usecase/trip/command/create"
)

const (
	reasonValidationError = "validation_error"
	errMsgRequired        = "is required"
)

type rawCoordinates struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

type rawCreateTripCommand struct {
	CommandID  *string         `json:"command_id"`
	UserID     *string         `json:"user_id"`
	DriverID   *string         `json:"driver_id"`
	StartPoint *rawCoordinates `json:"start_point"`
	EndPoint   *rawCoordinates `json:"end_point"`
	Price      *int64          `json:"price"`
	IssuedAt   *string         `json:"issued_at"`
}

type Processor struct {
	creator commandCreator
	dlq     dlqPublisher
	tracer  trace.Tracer
	logger  logger
	metrics metrics
}

func NewProcessor(creator commandCreator, dlq dlqPublisher, tracer trace.Tracer, log logger, m metrics) *Processor {
	return &Processor{
		creator: creator,
		dlq:     dlq,
		tracer:  tracer,
		logger:  log,
		metrics: m,
	}
}

func (p *Processor) Process(ctx context.Context, rec *kgo.Record) error {
	headers := rec.Headers
	ctx = otel.GetTextMapPropagator().Extract(ctx, &kafka.RecordHeaderCarrier{Headers: &headers})

	var span trace.Span
	if p.tracer != nil {
		ctx, span = p.tracer.Start(ctx, "consume "+rec.Topic,
			trace.WithSpanKind(trace.SpanKindConsumer),
			trace.WithAttributes(
				attribute.String("messaging.system", "kafka"),
				attribute.String("messaging.destination.name", rec.Topic),
				attribute.Int64("messaging.kafka.partition", int64(rec.Partition)),
				attribute.Int64("messaging.kafka.offset", rec.Offset),
			),
		)
		defer span.End()
	}

	cmd, reason, err := parseCreateTripCommand(rec.Value)
	if err != nil {
		return p.sendToDLQ(ctx, span, rec, reason, err)
	}

	_, err = p.creator.Execute(ctx, cmd)
	if err == nil {
		if p.metrics != nil {
			p.metrics.IncCommandsConsumed(ctx, "ok")
		}
		return nil
	}

	if errors.Is(err, cmdCreate.ErrDuplicateCommand) {
		if p.metrics != nil {
			p.metrics.IncCommandsConsumed(ctx, "duplicate")
		}
		if p.logger != nil {
			p.logger.InfoContext(ctx, "duplicate create trip command skipped", "command_id", cmd.CommandID.String())
		}
		return nil
	}

	dlqReason := classifyErrorReason(err)
	return p.sendToDLQ(ctx, span, rec, dlqReason, err)
}

func (p *Processor) sendToDLQ(ctx context.Context, span trace.Span, rec *kgo.Record, reason string, procErr error) error {
	if span != nil {
		span.RecordError(procErr)
		span.SetStatus(otelCodes.Error, procErr.Error())
		span.SetAttributes(attribute.String("dlq.reason", reason))
	}
	if p.logger != nil {
		p.logger.ErrorContext(ctx, "command processing failed, sending to DLQ",
			"reason", reason,
			"topic", rec.Topic,
			"partition", rec.Partition,
			"offset", rec.Offset,
			"error", procErr.Error(),
		)
	}
	if p.dlq != nil {
		if dlqErr := p.dlq.PublishDLQ(ctx, rec, reason, procErr); dlqErr != nil {
			if p.logger != nil {
				p.logger.ErrorContext(ctx, "failed to publish message to DLQ", "error", dlqErr.Error())
			}
			return dlqErr
		}
	}
	if p.metrics != nil {
		p.metrics.IncCommandsConsumed(ctx, "dlq")
	}
	return nil
}

func classifyErrorReason(err error) string {
	var valErr *domainTrip.ValidationError
	switch {
	case errors.As(err, &valErr):
		return reasonValidationError
	case errors.Is(err, domainTrip.ErrDriverBusy):
		return "driver_busy"
	default:
		return "processing_error"
	}
}

func parseCreateTripCommand(data []byte) (cmdCreate.Command, string, error) {
	var raw rawCreateTripCommand
	if err := json.Unmarshal(data, &raw); err != nil {
		return cmdCreate.Command{}, "invalid_json", fmt.Errorf("invalid json payload: %w", err)
	}

	commandID, err := parseRequiredUUID(raw.CommandID, "command_id")
	if err != nil {
		return cmdCreate.Command{}, reasonValidationError, err
	}
	userID, err := parseRequiredUUID(raw.UserID, "user_id")
	if err != nil {
		return cmdCreate.Command{}, reasonValidationError, err
	}
	driverID, err := parseRequiredUUID(raw.DriverID, "driver_id")
	if err != nil {
		return cmdCreate.Command{}, reasonValidationError, err
	}
	startPoint, err := parseRequiredCoords(raw.StartPoint, "start_point")
	if err != nil {
		return cmdCreate.Command{}, reasonValidationError, err
	}
	endPoint, err := parseRequiredCoords(raw.EndPoint, "end_point")
	if err != nil {
		return cmdCreate.Command{}, reasonValidationError, err
	}
	if raw.Price == nil {
		return cmdCreate.Command{}, reasonValidationError, &domainTrip.ValidationError{Field: "price", Message: errMsgRequired}
	}
	if raw.IssuedAt == nil || *raw.IssuedAt == "" {
		return cmdCreate.Command{}, reasonValidationError, &domainTrip.ValidationError{Field: "issued_at", Message: errMsgRequired}
	}
	if _, err := time.Parse(time.RFC3339, *raw.IssuedAt); err != nil {
		return cmdCreate.Command{}, reasonValidationError, &domainTrip.ValidationError{Field: "issued_at", Message: "must be valid RFC3339"}
	}

	return cmdCreate.Command{
		CommandID:  commandID,
		UserID:     userID,
		DriverID:   driverID,
		StartPoint: startPoint,
		EndPoint:   endPoint,
		Price:      *raw.Price,
	}, "", nil
}

func parseRequiredUUID(raw *string, field string) (uuid.UUID, error) {
	if raw == nil || *raw == "" {
		return uuid.Nil, &domainTrip.ValidationError{Field: field, Message: errMsgRequired}
	}
	id, err := uuid.Parse(*raw)
	if err != nil {
		return uuid.Nil, &domainTrip.ValidationError{Field: field, Message: "must be a valid UUID"}
	}
	return id, nil
}

func parseRequiredCoords(raw *rawCoordinates, field string) (model.Coordinates, error) {
	if raw == nil {
		return model.Coordinates{}, &domainTrip.ValidationError{Field: field, Message: errMsgRequired}
	}
	if raw.Latitude == nil {
		return model.Coordinates{}, &domainTrip.ValidationError{Field: field + ".latitude", Message: errMsgRequired}
	}
	if raw.Longitude == nil {
		return model.Coordinates{}, &domainTrip.ValidationError{Field: field + ".longitude", Message: errMsgRequired}
	}
	return model.Coordinates{
		Latitude:  *raw.Latitude,
		Longitude: *raw.Longitude,
	}, nil
}
