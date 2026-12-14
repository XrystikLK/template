package kafka_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.uber.org/mock/gomock"

	"github.com/XrystikLK/template/internal/infra/kafka"
	"github.com/XrystikLK/template/internal/model"
)

func TestProducer_PublishTripCompleted(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	otel.SetTextMapPropagator(propagation.TraceContext{})
	tp := sdktrace.NewTracerProvider()
	defer func() { _ = tp.Shutdown(context.Background()) }()

	sender := NewMockRecordSender(ctrl)
	m := NewMockMetrics(ctrl)

	var sent *kgo.Record
	sender.EXPECT().ProduceSync(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, rs ...*kgo.Record) kgo.ProduceResults {
		sent = rs[0]
		return kgo.ProduceResults{{Record: rs[0]}}
	})
	m.EXPECT().RecordMessagingPublishDuration(gomock.Any(), gomock.Any(), "trip.events.v1").Times(1)
	m.EXPECT().IncEventsPublished(gomock.Any(), kafka.EventTypeTripCompleted, "ok").Times(1)

	p := kafka.NewProducerWithSender(sender, "trip.events.v1", "trip.commands.v1.dlq", time.Second, tp.Tracer("test"), m)

	now := time.Now().UTC()
	trip := &model.Trip{
		ID:         uuid.New(),
		UserID:     uuid.New(),
		DriverID:   uuid.New(),
		Price:      1450,
		Status:     model.StatusCompleted,
		StartedAt:  now.Add(-10 * time.Minute),
		FinishedAt: &now,
	}

	err := p.PublishTripCompleted(context.Background(), trip)
	require.NoError(t, err)
	require.NotNil(t, sent)
	require.Equal(t, "trip.events.v1", sent.Topic)
	require.Equal(t, trip.ID.String(), string(sent.Key))

	var body kafka.TripCompletedEvent
	require.NoError(t, json.Unmarshal(sent.Value, &body))
	require.Equal(t, trip.ID.String(), body.TripID)
	require.Equal(t, kafka.EventTypeTripCompleted, body.EventType)
	require.Equal(t, int64(1450), body.Price)

	carrier := &kafka.RecordHeaderCarrier{Headers: &sent.Headers}
	require.Equal(t, kafka.EventTypeTripCompleted, carrier.Get("event_type"))
	require.Equal(t, body.EventID, carrier.Get("event_id"))
	require.Equal(t, "application/json", carrier.Get("content-type"))
	require.NotEmpty(t, carrier.Get("traceparent"))
}

func TestProducer_PublishTripCompleted_Error(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	sender := NewMockRecordSender(ctrl)
	m := NewMockMetrics(ctrl)

	sender.EXPECT().ProduceSync(gomock.Any(), gomock.Any()).Return(kgo.ProduceResults{{Err: errors.New("broker down")}})
	m.EXPECT().RecordMessagingPublishDuration(gomock.Any(), gomock.Any(), "trip.events.v1").Times(1)
	m.EXPECT().IncEventsPublished(gomock.Any(), kafka.EventTypeTripCompleted, "error").Times(1)

	p := kafka.NewProducerWithSender(sender, "trip.events.v1", "trip.commands.v1.dlq", time.Second, nil, m)
	err := p.PublishTripCompleted(context.Background(), &model.Trip{ID: uuid.New()})
	require.Error(t, err)
}

func TestNewProducer_InvalidTimeout(t *testing.T) {
	_, err := kafka.NewProducer([]string{"localhost:9092"}, "trip.events.v1", "trip.commands.v1.dlq", 0, nil, nil)
	require.Error(t, err)
}

func TestProducer_PublishDLQ(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	sender := NewMockRecordSender(ctrl)
	m := NewMockMetrics(ctrl)

	var sent *kgo.Record
	sender.EXPECT().ProduceSync(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, rs ...*kgo.Record) kgo.ProduceResults {
		sent = rs[0]
		return kgo.ProduceResults{{Record: rs[0]}}
	})
	m.EXPECT().RecordMessagingPublishDuration(gomock.Any(), gomock.Any(), "trip.commands.v1.dlq").Times(1)

	p := kafka.NewProducerWithSender(sender, "trip.events.v1", "trip.commands.v1.dlq", time.Second, nil, m)
	orig := &kgo.Record{
		Topic:     "trip.commands.v1",
		Partition: 2,
		Offset:    15,
		Key:       []byte("driver-1"),
		Value:     []byte("{bad json"),
	}

	err := p.PublishDLQ(context.Background(), orig, "invalid_json", errors.New("unexpected EOF"))
	require.NoError(t, err)
	require.NotNil(t, sent)
	require.Equal(t, "trip.commands.v1.dlq", sent.Topic)
	require.Equal(t, orig.Value, sent.Value)

	carrier := &kafka.RecordHeaderCarrier{Headers: &sent.Headers}
	require.Equal(t, "invalid_json", carrier.Get("dlq.reason"))
	require.Equal(t, "unexpected EOF", carrier.Get("dlq.error"))
	require.Equal(t, "trip.commands.v1", carrier.Get("dlq.original_topic"))
	require.Equal(t, "2", carrier.Get("dlq.original_partition"))
	require.Equal(t, "15", carrier.Get("dlq.original_offset"))
	require.NotEmpty(t, carrier.Get("dlq.occurred_at"))
}
