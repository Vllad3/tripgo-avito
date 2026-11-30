package config_test

import (
	"testing"
	"time"

	"github.com/Vllad3/tripgo-avito/internal/config"
)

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
		"PUSH_HTTP_URL":              "http://localhost:8090",
	} {
		t.Setenv(key, value)
	}
}

func TestLoad_Defaults(t *testing.T) {
	setRequiredEnv(t)
	for _, key := range []string{
		"POSITION_CHECK_INTERVAL", "POSITION_STALE_AFTER",
		"POSITION_WORKERS", "POSITION_QUEUE_SIZE", "PUSH_REQUEST_TIMEOUT",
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
}

func TestLoad_Overrides(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("POSITION_CHECK_INTERVAL", "2s")
	t.Setenv("POSITION_STALE_AFTER", "7s")
	t.Setenv("POSITION_WORKERS", "3")
	t.Setenv("POSITION_QUEUE_SIZE", "11")
	t.Setenv("PUSH_REQUEST_TIMEOUT", "250ms")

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
		{name: "push url", key: "PUSH_HTTP_URL", value: "not-a-url"},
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
