package config_test

import (
	"testing"
	"time"

	"github.com/Vllad3/tripgo-avito/internal/config"
)

const brokerBrokersEnv = "BROKER_BROKERS"

func setRequiredEnv(t *testing.T) {
	t.Helper()

	for key, value := range map[string]string{
		"HTTP_ADDR":                  ":8080",
		"HTTP_READ_HEADER_TIMEOUT":   "5s",
		"HTTP_READ_TIMEOUT":          "10s",
		"HTTP_WRITE_TIMEOUT":         "15s",
		"HTTP_IDLE_TIMEOUT":          "60s",
		"LOG_LEVEL":                  "info",
		"SHUTDOWN_TIMEOUT":           "10s",
		"DATABASE_URL":               "postgres://localhost:5432/tripgo",
		"DATABASE_MAX_CONNS":         "10",
		"DATABASE_MIN_CONNS":         "2",
		"DATABASE_MAX_CONN_LIFETIME": "30m",
		"DATABASE_CONNECT_TIMEOUT":   "5s",
		"DATABASE_QUERY_TIMEOUT":     "3s",
		"GRPC_ADDR":                  ":9091",
		"PUSH_GRPC_ADDR":             "localhost:9095",
		brokerBrokersEnv:             "localhost:19092",
		"TRIP_EVENTS_TOPIC":          "trip.events.v1",
		"TRIP_COMMANDS_TOPIC":        "trip.commands.v1",
		"TRIP_COMMANDS_DLQ_TOPIC":    "trip.commands.v1.dlq",
		"CONSUMER_GROUP":             "trip-service",
	} {
		t.Setenv(key, value)
	}
}

func TestLoad_Defaults(t *testing.T) {
	setRequiredEnv(t)
	for _, key := range []string{
		"POSITION_CHECK_INTERVAL", "POSITION_STALE_AFTER",
		"POSITION_WORKERS", "POSITION_QUEUE_SIZE", "PUSH_REQUEST_TIMEOUT",
		"CONSUMER_WORKERS", "CONSUMER_PROCESS_TIMEOUT", "KAFKA_REQUEST_TIMEOUT",
	} {
		t.Setenv(key, "")
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.PositionCheckInterval != 30*time.Second || cfg.PositionStaleAfter != time.Minute {
		t.Errorf("intervals = %v/%v", cfg.PositionCheckInterval, cfg.PositionStaleAfter)
	}
	if cfg.PositionWorkers != 4 || cfg.PositionQueueSize != 100 {
		t.Errorf("workers/queue = %d/%d", cfg.PositionWorkers, cfg.PositionQueueSize)
	}
	if cfg.PushRequestTimeout != time.Second {
		t.Errorf("push timeout = %v", cfg.PushRequestTimeout)
	}
	if cfg.ConsumerWorkers != 4 || cfg.ConsumerProcessTimeout != 10*time.Second || cfg.KafkaRequestTimeout != 10*time.Second {
		t.Errorf("consumer defaults = %d/%v/%v", cfg.ConsumerWorkers, cfg.ConsumerProcessTimeout, cfg.KafkaRequestTimeout)
	}
}

func TestLoad_Overrides(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("POSITION_CHECK_INTERVAL", "2s")
	t.Setenv("POSITION_STALE_AFTER", "7s")
	t.Setenv("POSITION_WORKERS", "3")
	t.Setenv("POSITION_QUEUE_SIZE", "11")
	t.Setenv("PUSH_REQUEST_TIMEOUT", "250ms")
	t.Setenv("CONSUMER_WORKERS", "2")
	t.Setenv("CONSUMER_PROCESS_TIMEOUT", "3s")
	t.Setenv("KAFKA_REQUEST_TIMEOUT", "4s")
	t.Setenv(brokerBrokersEnv, "127.0.0.1:19092, 127.0.0.1:19093")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.PositionCheckInterval != 2*time.Second || cfg.PositionStaleAfter != 7*time.Second {
		t.Errorf("intervals = %v/%v", cfg.PositionCheckInterval, cfg.PositionStaleAfter)
	}
	if cfg.PositionWorkers != 3 || cfg.PositionQueueSize != 11 {
		t.Errorf("workers/queue = %d/%d", cfg.PositionWorkers, cfg.PositionQueueSize)
	}
	if cfg.PushRequestTimeout != 250*time.Millisecond {
		t.Errorf("push timeout = %v", cfg.PushRequestTimeout)
	}
	if cfg.ConsumerWorkers != 2 || cfg.ConsumerProcessTimeout != 3*time.Second || cfg.KafkaRequestTimeout != 4*time.Second {
		t.Errorf("consumer overrides = %d/%v/%v", cfg.ConsumerWorkers, cfg.ConsumerProcessTimeout, cfg.KafkaRequestTimeout)
	}
	if len(cfg.BrokerBrokers) != 2 || cfg.BrokerBrokers[1] != "127.0.0.1:19093" {
		t.Errorf("brokers = %v", cfg.BrokerBrokers)
	}
}

func TestLoad_Invalid(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "workers", key: "POSITION_WORKERS", value: "0"},
		{name: "queue", key: "POSITION_QUEUE_SIZE", value: "-1"},
		{name: "check interval", key: "POSITION_CHECK_INTERVAL", value: "0s"},
		{name: "push timeout", key: "PUSH_REQUEST_TIMEOUT", value: "abc"},
		{name: "push address", key: "PUSH_GRPC_ADDR", value: "not-a-host-port"},
		{name: "grpc address", key: "GRPC_ADDR", value: ""},
		{name: "brokers", key: brokerBrokersEnv, value: "localhost:19092,"},
		{name: "broker address", key: brokerBrokersEnv, value: "localhost"},
		{name: "consumer workers", key: "CONSUMER_WORKERS", value: "0"},
		{name: "consumer timeout", key: "CONSUMER_PROCESS_TIMEOUT", value: "0s"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv(tt.key, tt.value)

			if _, err := config.Load(); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}
