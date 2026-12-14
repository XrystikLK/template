package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelCodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/XrystikLK/template/internal/model"
)

const EventTypeTripCompleted = "trip.completed"

type TripCompletedEvent struct {
	EventID    string    `json:"event_id"`
	EventType  string    `json:"event_type"`
	TripID     string    `json:"trip_id"`
	UserID     string    `json:"user_id"`
	DriverID   string    `json:"driver_id"`
	Price      int64     `json:"price"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	OccurredAt time.Time `json:"occurred_at"`
}

type Producer struct {
	sender         RecordSender
	eventsTopic    string
	dlqTopic       string
	publishTimeout time.Duration
	tracer         trace.Tracer
	metrics        Metrics
}

func NewProducer(brokers []string, eventsTopic, dlqTopic string, publishTimeout time.Duration, tracer trace.Tracer, m Metrics) (*Producer, error) {
	if len(brokers) == 0 {
		return nil, errors.New("kafka brokers list cannot be empty")
	}
	if publishTimeout <= 0 {
		return nil, errors.New("kafka publish timeout must be positive")
	}
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.RecordDeliveryTimeout(publishTimeout),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create kafka producer client: %w", err)
	}
	return &Producer{
		sender:         client,
		eventsTopic:    eventsTopic,
		dlqTopic:       dlqTopic,
		publishTimeout: publishTimeout,
		tracer:         tracer,
		metrics:        m,
	}, nil
}

func NewProducerWithSender(sender RecordSender, eventsTopic, dlqTopic string, publishTimeout time.Duration, tracer trace.Tracer, m Metrics) *Producer {
	return &Producer{
		sender:         sender,
		eventsTopic:    eventsTopic,
		dlqTopic:       dlqTopic,
		publishTimeout: publishTimeout,
		tracer:         tracer,
		metrics:        m,
	}
}

func (p *Producer) Close() {
	if p.sender != nil {
		p.sender.Close()
	}
}

func (p *Producer) PublishTripCompleted(ctx context.Context, trip *model.Trip) error {
	if trip == nil {
		return errors.New("trip cannot be nil")
	}

	pubCtx, cancel := context.WithTimeout(ctx, p.publishTimeout)
	defer cancel()

	var span trace.Span
	if p.tracer != nil {
		pubCtx, span = p.tracer.Start(pubCtx, "publish",
			trace.WithSpanKind(trace.SpanKindProducer),
			trace.WithAttributes(
				attribute.String("messaging.system", "kafka"),
				attribute.String("messaging.destination.name", p.eventsTopic),
				attribute.String("trip_id", trip.ID.String()),
			),
		)
		defer span.End()
	}

	now := time.Now().UTC()
	finishedAt := now
	if trip.FinishedAt != nil && !trip.FinishedAt.IsZero() {
		finishedAt = trip.FinishedAt.UTC()
	}

	eventID := uuid.NewString()
	evt := TripCompletedEvent{
		EventID:    eventID,
		EventType:  EventTypeTripCompleted,
		TripID:     trip.ID.String(),
		UserID:     trip.UserID.String(),
		DriverID:   trip.DriverID.String(),
		Price:      trip.Price,
		StartedAt:  trip.StartedAt.UTC(),
		FinishedAt: finishedAt,
		OccurredAt: now,
	}

	payload, err := json.Marshal(evt)
	if err != nil {
		p.recordPublishError(pubCtx, span, err)
		return fmt.Errorf("failed to marshal trip completed event: %w", err)
	}

	rec := &kgo.Record{
		Topic: p.eventsTopic,
		Key:   []byte(trip.ID.String()),
		Value: payload,
		Headers: []kgo.RecordHeader{
			{Key: "event_type", Value: []byte(EventTypeTripCompleted)},
			{Key: "event_id", Value: []byte(eventID)},
			{Key: "content-type", Value: []byte("application/json")},
		},
	}

	otel.GetTextMapPropagator().Inject(pubCtx, &RecordHeaderCarrier{Headers: &rec.Headers})

	start := time.Now()
	err = p.sender.ProduceSync(pubCtx, rec).FirstErr()
	duration := time.Since(start).Seconds()

	if p.metrics != nil {
		p.metrics.RecordMessagingPublishDuration(pubCtx, duration, p.eventsTopic)
	}

	if err != nil {
		p.recordPublishError(pubCtx, span, err)
		return fmt.Errorf("failed to publish trip completed event: %w", err)
	}

	if p.metrics != nil {
		p.metrics.IncEventsPublished(pubCtx, EventTypeTripCompleted, "ok")
	}
	return nil
}

func (p *Producer) recordPublishError(ctx context.Context, span trace.Span, err error) {
	if span != nil {
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, err.Error())
	}
	if p.metrics != nil {
		p.metrics.IncEventsPublished(ctx, EventTypeTripCompleted, "error")
	}
}

func (p *Producer) PublishDLQ(ctx context.Context, original *kgo.Record, reason string, procErr error) error {
	pubCtx, cancel := context.WithTimeout(ctx, p.publishTimeout)
	defer cancel()

	var span trace.Span
	if p.tracer != nil {
		pubCtx, span = p.tracer.Start(pubCtx, "publish",
			trace.WithSpanKind(trace.SpanKindProducer),
			trace.WithAttributes(
				attribute.String("messaging.system", "kafka"),
				attribute.String("messaging.destination.name", p.dlqTopic),
				attribute.String("dlq.reason", reason),
			),
		)
		defer span.End()
	}

	headers := make([]kgo.RecordHeader, 0, len(original.Headers)+6)
	headers = append(headers, original.Headers...)
	errMsg := ""
	if procErr != nil {
		errMsg = procErr.Error()
	}
	headers = append(headers,
		kgo.RecordHeader{Key: "dlq.reason", Value: []byte(reason)},
		kgo.RecordHeader{Key: "dlq.error", Value: []byte(errMsg)},
		kgo.RecordHeader{Key: "dlq.original_topic", Value: []byte(original.Topic)},
		kgo.RecordHeader{Key: "dlq.original_partition", Value: []byte(strconv.FormatInt(int64(original.Partition), 10))},
		kgo.RecordHeader{Key: "dlq.original_offset", Value: []byte(strconv.FormatInt(original.Offset, 10))},
		kgo.RecordHeader{Key: "dlq.occurred_at", Value: []byte(time.Now().UTC().Format(time.RFC3339))},
	)

	dlqRec := &kgo.Record{
		Topic:   p.dlqTopic,
		Key:     original.Key,
		Value:   original.Value,
		Headers: headers,
	}

	otel.GetTextMapPropagator().Inject(pubCtx, &RecordHeaderCarrier{Headers: &dlqRec.Headers})

	start := time.Now()
	err := p.sender.ProduceSync(pubCtx, dlqRec).FirstErr()
	duration := time.Since(start).Seconds()

	if p.metrics != nil {
		p.metrics.RecordMessagingPublishDuration(pubCtx, duration, p.dlqTopic)
	}
	if err != nil {
		if span != nil {
			span.RecordError(err)
			span.SetStatus(otelCodes.Error, err.Error())
		}
		return fmt.Errorf("failed to publish message to dlq: %w", err)
	}
	return nil
}
