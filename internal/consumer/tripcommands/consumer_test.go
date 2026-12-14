package tripcommands_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"

	"github.com/XrystikLK/template/internal/consumer/tripcommands"
	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	"github.com/XrystikLK/template/internal/infra/kafka"
	"github.com/XrystikLK/template/internal/model"
	cmdCreate "github.com/XrystikLK/template/internal/usecase/trip/command/create"
)

const (
	testCommandsTopic = "trip.commands.v1"
	testLatField      = "latitude"
	testLonField      = "longitude"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func validCommandPayload(t *testing.T, commandID, driverID uuid.UUID) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"command_id":  commandID.String(),
		"user_id":     uuid.NewString(),
		"driver_id":   driverID.String(),
		"start_point": map[string]float64{testLatField: 59.9398, testLonField: 30.3146},
		"end_point":   map[string]float64{testLatField: 59.9290, testLonField: 30.3626},
		"price":       1450,
		"issued_at":   "2026-12-07T12:00:00Z",
		"extra_field": "ignored",
	})
	require.NoError(t, err)
	return b
}

func TestProcessor_ValidCommand(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	creator := NewMockcommandCreator(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	m := NewMockmetrics(ctrl)

	cmdID := uuid.New()
	driverID := uuid.New()
	creator.EXPECT().Execute(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, cmd cmdCreate.Command) (*model.Trip, error) {
		require.Equal(t, cmdID, cmd.CommandID)
		require.Equal(t, driverID, cmd.DriverID)
		require.Equal(t, int64(1450), cmd.Price)
		return &model.Trip{ID: uuid.New()}, nil
	})
	m.EXPECT().IncCommandsConsumed(gomock.Any(), "ok").Times(1)

	proc := tripcommands.NewProcessor(creator, dlq, nil, nil, m)
	err := proc.Process(context.Background(), &kgo.Record{
		Topic: testCommandsTopic,
		Value: validCommandPayload(t, cmdID, driverID),
	})
	require.NoError(t, err)
}

func TestProcessor_DuplicateCommand(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	creator := NewMockcommandCreator(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	m := NewMockmetrics(ctrl)
	log := NewMocklogger(ctrl)

	cmdID := uuid.New()
	creator.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(nil, cmdCreate.ErrDuplicateCommand)
	m.EXPECT().IncCommandsConsumed(gomock.Any(), "duplicate").Times(1)
	log.EXPECT().InfoContext(gomock.Any(), gomock.Any(), gomock.Any()).Times(1)

	proc := tripcommands.NewProcessor(creator, dlq, nil, log, m)
	err := proc.Process(context.Background(), &kgo.Record{
		Topic: testCommandsTopic,
		Value: validCommandPayload(t, cmdID, uuid.New()),
	})
	require.NoError(t, err)
}

func TestProcessor_InvalidJSONSentToDLQAndDoesNotBlockNext(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	creator := NewMockcommandCreator(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	m := NewMockmetrics(ctrl)
	log := NewMocklogger(ctrl)

	badRec := &kgo.Record{Topic: testCommandsTopic, Partition: 0, Offset: 1, Value: []byte("{invalid")}
	goodRec := &kgo.Record{Topic: testCommandsTopic, Partition: 0, Offset: 2, Value: validCommandPayload(t, uuid.New(), uuid.New())}

	gomock.InOrder(
		log.EXPECT().ErrorContext(gomock.Any(), gomock.Any(), gomock.Any()).Times(1),
		dlq.EXPECT().PublishDLQ(gomock.Any(), badRec, "invalid_json", gomock.Any()).Return(nil),
		m.EXPECT().IncCommandsConsumed(gomock.Any(), "dlq").Times(1),
		creator.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(&model.Trip{ID: uuid.New()}, nil),
		m.EXPECT().IncCommandsConsumed(gomock.Any(), "ok").Times(1),
	)

	proc := tripcommands.NewProcessor(creator, dlq, nil, log, m)
	require.NoError(t, proc.Process(context.Background(), badRec))
	require.NoError(t, proc.Process(context.Background(), goodRec))
}

func TestProcessor_DriverBusySentToDLQ(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	creator := NewMockcommandCreator(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	m := NewMockmetrics(ctrl)

	rec := &kgo.Record{Topic: testCommandsTopic, Value: validCommandPayload(t, uuid.New(), uuid.New())}
	creator.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(nil, domainTrip.ErrDriverBusy)
	dlq.EXPECT().PublishDLQ(gomock.Any(), rec, "driver_busy", domainTrip.ErrDriverBusy).Return(nil)
	m.EXPECT().IncCommandsConsumed(gomock.Any(), "dlq").Times(1)

	proc := tripcommands.NewProcessor(creator, dlq, nil, nil, m)
	require.NoError(t, proc.Process(context.Background(), rec))
}

func TestProcessor_DLQFailureReturnsError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	creator := NewMockcommandCreator(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	rec := &kgo.Record{Topic: testCommandsTopic, Value: []byte("not json")}
	dlq.EXPECT().PublishDLQ(gomock.Any(), rec, "invalid_json", gomock.Any()).Return(errors.New("dlq unavailable"))

	proc := tripcommands.NewProcessor(creator, dlq, nil, nil, nil)
	require.Error(t, proc.Process(context.Background(), rec))
}

func TestProcessor_ContinuesW3CTraceFromHeaders(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	otel.SetTextMapPropagator(propagation.TraceContext{})
	tp := sdktrace.NewTracerProvider()
	defer func() { _ = tp.Shutdown(context.Background()) }()
	tracer := tp.Tracer("test")

	parentCtx, parentSpan := tracer.Start(context.Background(), "publish")
	expectedTraceID := parentSpan.SpanContext().TraceID()
	parentSpan.End()

	rec := &kgo.Record{
		Topic: testCommandsTopic,
		Value: validCommandPayload(t, uuid.New(), uuid.New()),
	}
	otel.GetTextMapPropagator().Inject(parentCtx, &kafka.RecordHeaderCarrier{Headers: &rec.Headers})

	creator := NewMockcommandCreator(ctrl)
	var gotTraceID trace.TraceID
	creator.EXPECT().Execute(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, _ cmdCreate.Command) (*model.Trip, error) {
		gotTraceID = trace.SpanFromContext(ctx).SpanContext().TraceID()
		return &model.Trip{ID: uuid.New()}, nil
	})

	proc := tripcommands.NewProcessor(creator, nil, tracer, nil, nil)
	require.NoError(t, proc.Process(context.Background(), rec))
	require.Equal(t, expectedTraceID, gotTraceID)
}

func TestProcessor_MissingIssuedAtSentToDLQ(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	creator := NewMockcommandCreator(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	m := NewMockmetrics(ctrl)

	var rawMap map[string]any
	require.NoError(t, json.Unmarshal(validCommandPayload(t, uuid.New(), uuid.New()), &rawMap))
	delete(rawMap, "issued_at")
	payload, err := json.Marshal(rawMap)
	require.NoError(t, err)

	rec := &kgo.Record{Topic: testCommandsTopic, Value: payload}
	dlq.EXPECT().PublishDLQ(gomock.Any(), rec, "validation_error", gomock.Any()).Return(nil)
	m.EXPECT().IncCommandsConsumed(gomock.Any(), "dlq").Times(1)

	proc := tripcommands.NewProcessor(creator, dlq, nil, nil, m)
	require.NoError(t, proc.Process(context.Background(), rec))
}

func TestNewConsumer_Validation(t *testing.T) {
	_, err := tripcommands.NewConsumer(context.Background(), nil, "g", "t", 5, 10, nil, nil, nil)
	require.Error(t, err)

	_, err = tripcommands.NewConsumer(context.Background(), []string{"localhost:9092"}, "g", "t", 0, 10, nil, nil, nil)
	require.Error(t, err)

	_, err = tripcommands.NewConsumer(context.Background(), []string{"localhost:9092"}, "g", "t", 5, 0, nil, nil, nil)
	require.Error(t, err)
}
