package config_test

import (
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/XrystikLK/template/internal/config"
)

func TestConfig_Load_MissingDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("BROKER_BROKERS", "localhost:9092")
	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DATABASE_URL")
}

func TestConfig_Load_MissingBrokerBrokers(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/db")
	t.Setenv("BROKER_BROKERS", "")
	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "BROKER_BROKERS")
}

func TestConfig_Load_Defaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/db")
	t.Setenv("BROKER_BROKERS", "localhost:9092")
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("DATABASE_MAX_CONNS", "")
	t.Setenv("DATABASE_MIN_CONNS", "")
	t.Setenv("DATABASE_CONNECT_TIMEOUT", "")
	t.Setenv("DATABASE_QUERY_TIMEOUT", "")
	t.Setenv("DATABASE_MAX_CONN_LIFETIME", "")
	t.Setenv("SHUTDOWN_TIMEOUT", "")
	t.Setenv("HTTP_READ_TIMEOUT", "")
	t.Setenv("GRPC_ADDR", "")
	t.Setenv("PUSH_GRPC_ADDR", "")
	t.Setenv("BROKER_PUBLISH_TIMEOUT", "")
	t.Setenv("BROKER_COMMIT_TIMEOUT", "")
	t.Setenv("BROKER_LAG_POLL_INTERVAL", "")
	t.Setenv("TRIP_EVENTS_TOPIC", "")
	t.Setenv("TRIP_COMMANDS_TOPIC", "")
	t.Setenv("TRIP_COMMANDS_DLQ_TOPIC", "")
	t.Setenv("CONSUMER_GROUP", "")

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, ":8080", cfg.HTTPAddr)
	assert.Equal(t, slog.LevelInfo, cfg.ParsedLogLevel)
	assert.Equal(t, int32(10), cfg.DatabaseMaxConns)
	assert.Equal(t, int32(2), cfg.DatabaseMinConns)
	assert.Equal(t, 5*time.Second, cfg.DatabaseConnectTimeout)
	assert.Equal(t, 3*time.Second, cfg.DatabaseQueryTimeout)
	assert.Equal(t, 30*time.Minute, cfg.DatabaseMaxConnLifetime)
	assert.Equal(t, 10*time.Second, cfg.ShutdownTimeout)
	assert.Equal(t, 5*time.Second, cfg.HTTPReadTimeout)
	assert.Equal(t, 2*time.Second, cfg.HTTPReadHeaderTimeout)
	assert.Equal(t, 5*time.Second, cfg.HTTPWriteTimeout)
	assert.Equal(t, 30*time.Second, cfg.HTTPIdleTimeout)
	assert.Equal(t, 30*time.Second, cfg.PositionCheckInterval)
	assert.Equal(t, 60*time.Second, cfg.PositionStaleAfter)
	assert.Equal(t, 4, cfg.PositionWorkers)
	assert.Equal(t, 100, cfg.PositionQueueSize)
	assert.Equal(t, "localhost:9090", cfg.PushGRPCAddr)
	assert.Equal(t, 1*time.Second, cfg.PushRequestTimeout)
	assert.Equal(t, ":9091", cfg.GRPCAddr)
	assert.Equal(t, []string{"localhost:9092"}, cfg.BrokerBrokers)
	assert.Equal(t, 1*time.Second, cfg.BrokerPublishTimeout)
	assert.Equal(t, 5*time.Second, cfg.BrokerCommitTimeout)
	assert.Equal(t, 10*time.Second, cfg.BrokerLagPollInterval)
	assert.Equal(t, "trip.events.v1", cfg.TripEventsTopic)
	assert.Equal(t, "trip.commands.v1", cfg.TripCommandsTopic)
	assert.Equal(t, "trip.commands.v1.dlq", cfg.TripCommandsDLQTopic)
	assert.Equal(t, "trip-service", cfg.ConsumerGroup)
}

func TestConfig_Load_CustomValid(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/db")
	t.Setenv("HTTP_ADDR", ":9090")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("DATABASE_MAX_CONNS", "25")
	t.Setenv("DATABASE_MIN_CONNS", "5")
	t.Setenv("DATABASE_CONNECT_TIMEOUT", "10s")
	t.Setenv("DATABASE_QUERY_TIMEOUT", "4s")
	t.Setenv("DATABASE_MAX_CONN_LIFETIME", "1h")
	t.Setenv("SHUTDOWN_TIMEOUT", "15s")
	t.Setenv("HTTP_READ_TIMEOUT", "8s")
	t.Setenv("GRPC_ADDR", ":9191")
	t.Setenv("PUSH_GRPC_ADDR", "push:9090")
	t.Setenv("BROKER_BROKERS", "broker1:9092, broker2:9092")
	t.Setenv("BROKER_PUBLISH_TIMEOUT", "2s")
	t.Setenv("BROKER_COMMIT_TIMEOUT", "4s")
	t.Setenv("BROKER_LAG_POLL_INTERVAL", "15s")
	t.Setenv("TRIP_EVENTS_TOPIC", "custom.events")
	t.Setenv("TRIP_COMMANDS_TOPIC", "custom.commands")
	t.Setenv("TRIP_COMMANDS_DLQ_TOPIC", "custom.dlq")
	t.Setenv("CONSUMER_GROUP", "custom-group")

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, ":9090", cfg.HTTPAddr)
	assert.Equal(t, slog.LevelDebug, cfg.ParsedLogLevel)
	assert.Equal(t, int32(25), cfg.DatabaseMaxConns)
	assert.Equal(t, int32(5), cfg.DatabaseMinConns)
	assert.Equal(t, 10*time.Second, cfg.DatabaseConnectTimeout)
	assert.Equal(t, 4*time.Second, cfg.DatabaseQueryTimeout)
	assert.Equal(t, time.Hour, cfg.DatabaseMaxConnLifetime)
	assert.Equal(t, 15*time.Second, cfg.ShutdownTimeout)
	assert.Equal(t, 8*time.Second, cfg.HTTPReadTimeout)
	assert.Equal(t, ":9191", cfg.GRPCAddr)
	assert.Equal(t, "push:9090", cfg.PushGRPCAddr)
	assert.Equal(t, []string{"broker1:9092", "broker2:9092"}, cfg.BrokerBrokers)
	assert.Equal(t, 2*time.Second, cfg.BrokerPublishTimeout)
	assert.Equal(t, 4*time.Second, cfg.BrokerCommitTimeout)
	assert.Equal(t, 15*time.Second, cfg.BrokerLagPollInterval)
	assert.Equal(t, "custom.events", cfg.TripEventsTopic)
	assert.Equal(t, "custom.commands", cfg.TripCommandsTopic)
	assert.Equal(t, "custom.dlq", cfg.TripCommandsDLQTopic)
	assert.Equal(t, "custom-group", cfg.ConsumerGroup)
}

func TestConfig_Load_InvalidMaxConns(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/db")
	t.Setenv("BROKER_BROKERS", "localhost:9092")
	t.Setenv("DATABASE_MAX_CONNS", "zero")
	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DATABASE_MAX_CONNS")

	t.Setenv("DATABASE_MAX_CONNS", "-5")
	_, err = config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DATABASE_MAX_CONNS")
}

func TestConfig_Load_MinExceedsMaxConns(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/db")
	t.Setenv("BROKER_BROKERS", "localhost:9092")
	t.Setenv("DATABASE_MAX_CONNS", "5")
	t.Setenv("DATABASE_MIN_CONNS", "10")
	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DATABASE_MIN_CONNS")
}

func TestConfig_Load_InvalidDuration(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/db")
	t.Setenv("BROKER_BROKERS", "localhost:9092")
	t.Setenv("DATABASE_CONNECT_TIMEOUT", "not-a-duration")
	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DATABASE_CONNECT_TIMEOUT")

	t.Setenv("DATABASE_CONNECT_TIMEOUT", "-1s")
	_, err = config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DATABASE_CONNECT_TIMEOUT")
}

func TestConfig_Load_InvalidLogLevel(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/db")
	t.Setenv("BROKER_BROKERS", "localhost:9092")
	t.Setenv("LOG_LEVEL", "superverbose")
	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "LOG_LEVEL")
}

func TestConfig_Load_OtelOptions(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/db")
	t.Setenv("BROKER_BROKERS", "localhost:9092")
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "grpc-unsupported")
	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "OTEL_EXPORTER_OTLP_PROTOCOL")

	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	t.Setenv("OTEL_TRACES_SAMPLER", "unsupported_sampler")
	_, err = config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "OTEL_TRACES_SAMPLER")
}
