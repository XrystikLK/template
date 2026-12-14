//go:build integration

package tripcommands_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/XrystikLK/template/internal/consumer/tripcommands"
	"github.com/XrystikLK/template/internal/infra/kafka"
	"github.com/XrystikLK/template/internal/infra/postgres/transaction"
	repoTrip "github.com/XrystikLK/template/internal/repository/trip"
	cmdCreate "github.com/XrystikLK/template/internal/usecase/trip/command/create"
)

func TestConsumer_Integration_CreatesTripFromKafkaTopic(t *testing.T) {
	brokersRaw := strings.TrimSpace(os.Getenv("BROKER_BROKERS"))
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if brokersRaw == "" || dbURL == "" {
		t.Skip("BROKER_BROKERS and DATABASE_URL are required for integration test")
	}
	brokers := strings.Split(brokersRaw, ",")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dbURL)
	require.NoError(t, err)
	defer pool.Close()

	repo := repoTrip.New(pool, 3*time.Second)
	txMgr := transaction.NewManager(pool)
	uc := cmdCreate.New(repo, txMgr, nil, nil)

	dlqProd, err := kafka.NewProducer(brokers, "trip.events.v1", "trip.commands.v1.dlq", time.Second, nil, nil)
	require.NoError(t, err)
	defer dlqProd.Close()

	proc := tripcommands.NewProcessor(uc, dlqProd, nil, nil, nil)
	group := "trip-service-it-" + uuid.NewString()[:8]
	consumer, err := tripcommands.NewConsumer(ctx, brokers, group, testCommandsTopic, 5*time.Second, 10*time.Second, proc, nil, nil)
	require.NoError(t, err)
	consumer.Start(ctx)
	defer func() {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = consumer.Shutdown(shutdownCtx)
	}()

	pubClient, err := kgo.NewClient(kgo.SeedBrokers(brokers...))
	require.NoError(t, err)
	defer pubClient.Close()

	commandID := uuid.New()
	driverID := uuid.New()
	payload, err := json.Marshal(map[string]any{
		"command_id":  commandID.String(),
		"user_id":     uuid.NewString(),
		"driver_id":   driverID.String(),
		"start_point": map[string]float64{testLatField: 59.9398, testLonField: 30.3146},
		"end_point":   map[string]float64{testLatField: 59.9290, testLonField: 30.3626},
		"price":       1450,
		"issued_at":   time.Now().UTC().Format(time.RFC3339),
	})
	require.NoError(t, err)

	err = pubClient.ProduceSync(ctx, &kgo.Record{
		Topic: testCommandsTopic,
		Key:   []byte(driverID.String()),
		Value: payload,
	}).FirstErr()
	require.NoError(t, err)

	var createdTripID uuid.UUID
	require.Eventually(t, func() bool {
		scanErr := pool.QueryRow(ctx, `SELECT trip_id FROM processed_commands WHERE command_id = $1`, commandID).Scan(&createdTripID)
		return scanErr == nil && createdTripID != uuid.Nil
	}, 15*time.Second, 200*time.Millisecond)

	createdTrip, err := repo.GetByID(ctx, createdTripID)
	require.NoError(t, err)
	require.Equal(t, driverID, createdTrip.DriverID)
	require.Equal(t, int64(1450), createdTrip.Price)
}
