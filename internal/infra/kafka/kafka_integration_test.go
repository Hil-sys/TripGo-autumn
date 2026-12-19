//go:build integration

package kafka_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/segmentio/kafka-go"
	"github.com/stretchr/testify/require"

	"github.com/Hil-sys/TripGo-autumn/internal/config"
	"github.com/Hil-sys/TripGo-autumn/internal/consumer/tripcommands"
	kafkainfra "github.com/Hil-sys/TripGo-autumn/internal/infra/kafka"
	"github.com/Hil-sys/TripGo-autumn/internal/infra/postgres"
	"github.com/Hil-sys/TripGo-autumn/internal/infra/postgres/transaction"
	triprepo "github.com/Hil-sys/TripGo-autumn/internal/repository/trip"
	"github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/createbycommand"
)

func TestKafkaConsumer_Integration_CreatesTrip(t *testing.T) {
	brokersRaw := os.Getenv("BROKER_BROKERS")
	dbURL := os.Getenv("DATABASE_URL")
	if brokersRaw == "" || dbURL == "" {
		t.Skip("skipping kafka integration test: BROKER_BROKERS or DATABASE_URL is not set")
	}

	brokers := strings.Split(brokersRaw, ",")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := postgres.NewPool(ctx, config.DatabaseConfig{
		URL:             dbURL,
		MaxConns:        4,
		MinConns:        1,
		ConnectTimeout:  3 * time.Second,
		QueryTimeout:    3 * time.Second,
		MaxConnLifetime: time.Minute,
	})
	if err != nil {
		t.Skipf("skipping integration test: postgres unavailable: %v", err)
	}
	defer pool.Close()

	tm := transaction.NewTxManager(pool)
	repo := triprepo.NewRepository(tm, 3*time.Second)
	uc := createbycommand.New(repo, tm, nil)

	topic := os.Getenv("TRIP_COMMANDS_TOPIC")
	if topic == "" {
		topic = "trip.commands.v1"
	}
	dlqTopic := os.Getenv("TRIP_COMMANDS_DLQ_TOPIC")
	if dlqTopic == "" {
		dlqTopic = "trip.commands.v1.dlq"
	}

	cmdID := uuid.NewString()
	driverID := uuid.NewString()
	userID := uuid.NewString()

	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM trips WHERE driver_id = $1", driverID)
	})

	producer := kafkainfra.NewProducer(brokers, "trip.events.v1", dlqTopic, nil)
	defer func() { _ = producer.Close() }()

	handler := tripcommands.NewHandler(uc, producer, nil, nil)
	consumer := kafkainfra.NewConsumer(brokers, "trip-service-it-"+uuid.NewString(), topic, 1, handler, nil)
	consumer.Start()
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		_ = consumer.Stop(stopCtx)
	}()

	writer := &kafka.Writer{
		Addr:     kafka.TCP(brokers...),
		Topic:    topic,
		Balancer: &kafka.Hash{},
	}
	defer func() { _ = writer.Close() }()

	body := `{"command_id":"` + cmdID + `","user_id":"` + userID + `","driver_id":"` + driverID + `","start_point":{"latitude":59.93,"longitude":30.31},"end_point":{"latitude":59.94,"longitude":30.32},"price":900,"issued_at":"2026-08-24T12:00:00Z"}`
	require.NoError(t, writer.WriteMessages(ctx, kafka.Message{
		Key:   []byte(driverID),
		Value: []byte(body),
	}))

	require.Eventually(t, func() bool {
		processed, err := repo.IsCommandProcessed(ctx, cmdID)
		return err == nil && processed
	}, 15*time.Second, 200*time.Millisecond)
}
