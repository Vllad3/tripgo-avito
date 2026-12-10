package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr              string
	HTTPReadHeaderTimeout time.Duration
	HTTPReadTimeout       time.Duration
	HTTPWriteTimeout      time.Duration
	HTTPIdleTimeout       time.Duration

	LogLevel        string
	ShutdownTimeout time.Duration

	DatabaseURL             string
	DatabaseMaxConns        int32
	DatabaseMinConns        int32
	DatabaseMaxConnLifetime time.Duration
	DatabaseConnectTimeout  time.Duration
	DatabaseQueryTimeout    time.Duration

	PositionCheckInterval time.Duration
	PositionStaleAfter    time.Duration
	PositionWorkers       int
	PositionQueueSize     int

	GRPCAddr               string
	PushGRPCAddr           string
	PushRequestTimeout     time.Duration
	KafkaRequestTimeout    time.Duration
	BrokerBrokers          []string
	TripEventsTopic        string
	TripCommandsTopic      string
	TripCommandsDLQTopic   string
	ConsumerGroup          string
	ConsumerWorkers        int
	ConsumerProcessTimeout time.Duration
}

func getEnvOrError(key string) (string, error) {
	value := os.Getenv(key)
	if value == "" {
		return "", fmt.Errorf("%s is not set", key)
	}
	return value, nil
}

func parseDuration(key, value string) (time.Duration, error) {
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %v", key, err)
	}
	if duration <= 0 {
		return 0, fmt.Errorf("%s must be greater than 0", key)
	}
	return duration, nil
}

func getEnvDurationOrError(key string) (time.Duration, error) {
	value, err := getEnvOrError(key)
	if err != nil {
		return 0, err
	}
	return parseDuration(key, value)
}

func getEnvDurationOr(key string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	return parseDuration(key, value)
}

func parsePositiveInt(key, value string) (int, error) {
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	if n <= 0 {
		return 0, fmt.Errorf("%s must be greater than 0", key)
	}
	return n, nil
}

func getEnvPositiveInt32OrError(key string) (int32, error) {
	value, err := getEnvOrError(key)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseInt(value, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	if n <= 0 {
		return 0, fmt.Errorf("%s must be greater than 0", key)
	}
	return int32(n), nil
}

func getEnvPositiveIntOr(key string, fallback int) (int, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	return parsePositiveInt(key, value)
}

func validateHostPort(key, value string) error {
	host, port, err := net.SplitHostPort(value)
	if err != nil || port == "" {
		return fmt.Errorf("%s must be in host:port format", key)
	}
	if host != "" && strings.ContainsAny(host, " /") {
		return fmt.Errorf("%s contains an invalid host", key)
	}
	return nil
}

func parseBrokers(key, value string) ([]string, error) {
	parts := strings.Split(value, ",")
	brokers := make([]string, 0, len(parts))
	for _, part := range parts {
		broker := strings.TrimSpace(part)
		if broker == "" {
			return nil, fmt.Errorf("%s contains an empty broker address", key)
		}
		if err := validateHostPort(key, broker); err != nil {
			return nil, err
		}
		brokers = append(brokers, broker)
	}
	return brokers, nil
}

func Load() (*Config, error) {
	cfg := &Config{}

	if err := loadHTTP(cfg); err != nil {
		return nil, err
	}
	if err := loadDatabase(cfg); err != nil {
		return nil, err
	}
	if err := loadPositions(cfg); err != nil {
		return nil, err
	}
	if err := loadMessaging(cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}

func loadHTTP(cfg *Config) error {
	httpAddr, err := getEnvOrError("HTTP_ADDR")
	if err != nil {
		return err
	}
	cfg.HTTPAddr = httpAddr

	if cfg.HTTPReadHeaderTimeout, err = getEnvDurationOrError("HTTP_READ_HEADER_TIMEOUT"); err != nil {
		return err
	}

	if cfg.HTTPReadTimeout, err = getEnvDurationOrError("HTTP_READ_TIMEOUT"); err != nil {
		return err
	}

	if cfg.HTTPWriteTimeout, err = getEnvDurationOrError("HTTP_WRITE_TIMEOUT"); err != nil {
		return err
	}

	if cfg.HTTPIdleTimeout, err = getEnvDurationOrError("HTTP_IDLE_TIMEOUT"); err != nil {
		return err
	}

	if cfg.LogLevel, err = getEnvOrError("LOG_LEVEL"); err != nil {
		return err
	}

	if cfg.ShutdownTimeout, err = getEnvDurationOrError("SHUTDOWN_TIMEOUT"); err != nil {
		return err
	}

	return nil
}

func loadDatabase(cfg *Config) error {
	databaseURL, err := getEnvOrError("DATABASE_URL")
	if err != nil {
		return err
	}
	cfg.DatabaseURL = databaseURL

	if cfg.DatabaseMaxConns, err = getEnvPositiveInt32OrError("DATABASE_MAX_CONNS"); err != nil {
		return err
	}

	if cfg.DatabaseMinConns, err = getEnvPositiveInt32OrError("DATABASE_MIN_CONNS"); err != nil {
		return err
	}
	if cfg.DatabaseMinConns > cfg.DatabaseMaxConns {
		return fmt.Errorf(
			"DATABASE_MIN_CONNS (%d) must not exceed DATABASE_MAX_CONNS (%d)",
			cfg.DatabaseMinConns, cfg.DatabaseMaxConns,
		)
	}

	if cfg.DatabaseMaxConnLifetime, err = getEnvDurationOrError("DATABASE_MAX_CONN_LIFETIME"); err != nil {
		return err
	}

	if cfg.DatabaseConnectTimeout, err = getEnvDurationOrError("DATABASE_CONNECT_TIMEOUT"); err != nil {
		return err
	}

	if cfg.DatabaseQueryTimeout, err = getEnvDurationOrError("DATABASE_QUERY_TIMEOUT"); err != nil {
		return err
	}

	return nil
}

func loadPositions(cfg *Config) error {
	var err error

	if cfg.PositionCheckInterval, err = getEnvDurationOr("POSITION_CHECK_INTERVAL", 30*time.Second); err != nil {
		return err
	}

	if cfg.PositionStaleAfter, err = getEnvDurationOr("POSITION_STALE_AFTER", time.Minute); err != nil {
		return err
	}

	if cfg.PositionWorkers, err = getEnvPositiveIntOr("POSITION_WORKERS", 4); err != nil {
		return err
	}

	if cfg.PositionQueueSize, err = getEnvPositiveIntOr("POSITION_QUEUE_SIZE", 100); err != nil {
		return err
	}

	return nil
}

func loadMessaging(cfg *Config) error {
	grpcAddr, err := getEnvOrError("GRPC_ADDR")
	if err != nil {
		return err
	}
	if err := validateHostPort("GRPC_ADDR", grpcAddr); err != nil {
		return err
	}
	cfg.GRPCAddr = grpcAddr

	pushGRPCAddr, err := getEnvOrError("PUSH_GRPC_ADDR")
	if err != nil {
		return err
	}
	if err := validateHostPort("PUSH_GRPC_ADDR", pushGRPCAddr); err != nil {
		return err
	}
	cfg.PushGRPCAddr = pushGRPCAddr

	if cfg.PushRequestTimeout, err = getEnvDurationOr("PUSH_REQUEST_TIMEOUT", time.Second); err != nil {
		return err
	}

	if cfg.KafkaRequestTimeout, err = getEnvDurationOr("KAFKA_REQUEST_TIMEOUT", 10*time.Second); err != nil {
		return err
	}

	brokerBrokers, err := getEnvOrError("BROKER_BROKERS")
	if err != nil {
		return err
	}
	if cfg.BrokerBrokers, err = parseBrokers("BROKER_BROKERS", brokerBrokers); err != nil {
		return err
	}

	if cfg.TripEventsTopic, err = getEnvOrError("TRIP_EVENTS_TOPIC"); err != nil {
		return err
	}

	if cfg.TripCommandsTopic, err = getEnvOrError("TRIP_COMMANDS_TOPIC"); err != nil {
		return err
	}

	if cfg.TripCommandsDLQTopic, err = getEnvOrError("TRIP_COMMANDS_DLQ_TOPIC"); err != nil {
		return err
	}

	if cfg.ConsumerGroup, err = getEnvOrError("CONSUMER_GROUP"); err != nil {
		return err
	}

	if cfg.ConsumerWorkers, err = getEnvPositiveIntOr("CONSUMER_WORKERS", 4); err != nil {
		return err
	}

	if cfg.ConsumerProcessTimeout, err = getEnvDurationOr("CONSUMER_PROCESS_TIMEOUT", 10*time.Second); err != nil {
		return err
	}

	return nil
}
