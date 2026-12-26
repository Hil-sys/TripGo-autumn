package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	LogLevel              string
	OtelEndpoint          string
	DeploymentEnvironment string
	HTTP                  HTTPConfig
	GRPC                  GRPCConfig
	Database              DatabaseConfig
	Positions             PositionsConfig
	Push                  PushConfig
	Kafka                 KafkaConfig
}

type HTTPConfig struct {
	Addr              string
	ShutdownTimeout   time.Duration
	ReadTimeout       time.Duration
	ReadHeaderTimeout time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
}

type GRPCConfig struct {
	Addr string
}

type DatabaseConfig struct {
	URL             string
	MaxConns        int32
	MinConns        int32
	ConnectTimeout  time.Duration
	QueryTimeout    time.Duration
	MaxConnLifetime time.Duration
}

type PositionsConfig struct {
	CheckInterval time.Duration
	StaleAfter    time.Duration
	Workers       int
	QueueSize     int
}

type PushConfig struct {
	HTTPURL        string
	GRPCAddr       string
	RequestTimeout time.Duration
}

type KafkaConfig struct {
	Brokers       []string
	EventsTopic   string
	CommandsTopic string
	DLQTopic      string
	ConsumerGroup string
}

func Load() (*Config, error) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return nil, fmt.Errorf("required environment variable DATABASE_URL is missing")
	}

	maxConns, err := getEnvInt32("DATABASE_MAX_CONNS", 10)
	if err != nil {
		return nil, err
	}
	minConns, err := getEnvInt32("DATABASE_MIN_CONNS", 2)
	if err != nil {
		return nil, err
	}

	connectTimeout, err := getEnvDuration("DATABASE_CONNECT_TIMEOUT", 5*time.Second)
	if err != nil {
		return nil, err
	}
	queryTimeout, err := getEnvDuration("DATABASE_QUERY_TIMEOUT", 3*time.Second)
	if err != nil {
		return nil, err
	}
	maxConnLifetime, err := getEnvDuration("DATABASE_MAX_CONN_LIFETIME", 30*time.Minute)
	if err != nil {
		return nil, err
	}

	shutdownTimeout, err := getEnvDuration("SHUTDOWN_TIMEOUT", 10*time.Second)
	if err != nil {
		return nil, err
	}
	httpReadTimeout, err := getEnvDuration("HTTP_READ_TIMEOUT", 5*time.Second)
	if err != nil {
		return nil, err
	}
	httpReadHeaderTimeout, err := getEnvDuration("HTTP_READ_HEADER_TIMEOUT", 2*time.Second)
	if err != nil {
		return nil, err
	}
	httpWriteTimeout, err := getEnvDuration("HTTP_WRITE_TIMEOUT", 10*time.Second)
	if err != nil {
		return nil, err
	}
	httpIdleTimeout, err := getEnvDuration("HTTP_IDLE_TIMEOUT", 15*time.Second)
	if err != nil {
		return nil, err
	}

	checkInterval, err := getEnvDuration("POSITION_CHECK_INTERVAL", 30*time.Second)
	if err != nil {
		return nil, err
	}
	if checkInterval <= 0 {
		return nil, fmt.Errorf("POSITION_CHECK_INTERVAL must be positive")
	}

	staleAfter, err := getEnvDuration("POSITION_STALE_AFTER", 60*time.Second)
	if err != nil {
		return nil, err
	}
	if staleAfter <= 0 {
		return nil, fmt.Errorf("POSITION_STALE_AFTER must be positive")
	}

	workers, err := getEnvPositiveInt("POSITION_WORKERS", 4)
	if err != nil {
		return nil, err
	}

	queueSize, err := getEnvPositiveInt("POSITION_QUEUE_SIZE", 100)
	if err != nil {
		return nil, err
	}

	pushTimeout, err := getEnvDuration("PUSH_REQUEST_TIMEOUT", time.Second)
	if err != nil {
		return nil, err
	}
	if pushTimeout <= 0 {
		return nil, fmt.Errorf("PUSH_REQUEST_TIMEOUT must be positive")
	}

	otelEndpoint := getEnvWithDefault("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	if otelEndpoint == "" {
		otelEndpoint = os.Getenv("OTEL_ENDPOINT")
	}

	brokersRaw := getEnvWithDefault("BROKER_BROKERS", "localhost:19092")
	var brokers []string
	for _, b := range strings.Split(brokersRaw, ",") {
		if trimmed := strings.TrimSpace(b); trimmed != "" {
			brokers = append(brokers, trimmed)
		}
	}

	return &Config{
		LogLevel:              getEnvWithDefault("LOG_LEVEL", "info"),
		OtelEndpoint:          otelEndpoint,
		DeploymentEnvironment: getEnvWithDefault("DEPLOYMENT_ENVIRONMENT", "local"),
		HTTP: HTTPConfig{
			Addr:              getEnvWithDefault("HTTP_ADDR", ":8080"),
			ShutdownTimeout:   shutdownTimeout,
			ReadTimeout:       httpReadTimeout,
			ReadHeaderTimeout: httpReadHeaderTimeout,
			WriteTimeout:      httpWriteTimeout,
			IdleTimeout:       httpIdleTimeout,
		},
		GRPC: GRPCConfig{
			Addr: getEnvWithDefault("GRPC_ADDR", ":9091"),
		},
		Database: DatabaseConfig{
			URL:             dbURL,
			MaxConns:        maxConns,
			MinConns:        minConns,
			ConnectTimeout:  connectTimeout,
			QueryTimeout:    queryTimeout,
			MaxConnLifetime: maxConnLifetime,
		},
		Positions: PositionsConfig{
			CheckInterval: checkInterval,
			StaleAfter:    staleAfter,
			Workers:       workers,
			QueueSize:     queueSize,
		},
		Push: PushConfig{
			HTTPURL:        getEnvWithDefault("PUSH_HTTP_URL", "http://localhost:8090"),
			GRPCAddr:       getEnvWithDefault("PUSH_GRPC_ADDR", "localhost:9090"),
			RequestTimeout: pushTimeout,
		},
		Kafka: KafkaConfig{
			Brokers:       brokers,
			EventsTopic:   getEnvWithDefault("TRIP_EVENTS_TOPIC", "trip.events.v1"),
			CommandsTopic: getEnvWithDefault("TRIP_COMMANDS_TOPIC", "trip.commands.v1"),
			DLQTopic:      getEnvWithDefault("TRIP_COMMANDS_DLQ_TOPIC", "trip.commands.v1.dlq"),
			ConsumerGroup: getEnvWithDefault("CONSUMER_GROUP", "trip-service"),
		},
	}, nil
}

func getEnvWithDefault(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getEnvDuration(key string, defaultVal time.Duration) (time.Duration, error) {
	val := os.Getenv(key)
	if val == "" {
		return defaultVal, nil
	}
	d, err := time.ParseDuration(val)
	if err != nil {
		return 0, fmt.Errorf("invalid duration for environment variable %s: %w", key, err)
	}
	return d, nil
}

func getEnvInt32(key string, defaultVal int32) (int32, error) {
	val := os.Getenv(key)
	if val == "" {
		return defaultVal, nil
	}
	intVal, err := strconv.ParseInt(val, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid integer for environment variable %s: %w", key, err)
	}
	return int32(intVal), nil
}

func getEnvPositiveInt(key string, defaultVal int) (int, error) {
	val := os.Getenv(key)
	if val == "" {
		return defaultVal, nil
	}
	intVal, err := strconv.Atoi(val)
	if err != nil {
		return 0, fmt.Errorf("invalid integer for environment variable %s: %w", key, err)
	}
	if intVal <= 0 {
		return 0, fmt.Errorf("%s must be positive", key)
	}
	return intVal, nil
}
