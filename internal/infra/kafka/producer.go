package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/segmentio/kafka-go"

	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

const eventTypeTripCompleted = "trip.completed"

type ProducerMetrics interface {
	RecordMessagingPublish(ctx context.Context, destination string, durationSeconds float64)
	EventPublished(ctx context.Context, eventType, result string)
}

type tripCompletedPayload struct {
	EventID    string `json:"event_id"`
	EventType  string `json:"event_type"`
	TripID     string `json:"trip_id"`
	UserID     string `json:"user_id"`
	DriverID   string `json:"driver_id"`
	Price      int64  `json:"price"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
	OccurredAt string `json:"occurred_at"`
}

type Producer struct {
	eventsWriter *kafka.Writer
	dlqWriter    *kafka.Writer
	eventsTopic  string
	dlqTopic     string
	metrics      ProducerMetrics
}

func NewProducer(brokers []string, eventsTopic, dlqTopic string, metrics ProducerMetrics) *Producer {
	return &Producer{
		eventsWriter: &kafka.Writer{
			Addr:         kafka.TCP(brokers...),
			Topic:        eventsTopic,
			Balancer:     &kafka.Hash{},
			RequiredAcks: kafka.RequireAll,
			Async:        false,
			WriteTimeout: 5 * time.Second,
		},
		dlqWriter: &kafka.Writer{
			Addr:         kafka.TCP(brokers...),
			Topic:        dlqTopic,
			Balancer:     &kafka.Hash{},
			RequiredAcks: kafka.RequireAll,
			Async:        false,
			WriteTimeout: 5 * time.Second,
		},
		eventsTopic: eventsTopic,
		dlqTopic:    dlqTopic,
		metrics:     metrics,
	}
}

func (p *Producer) PublishTripCompleted(ctx context.Context, trip model.Trip) error {
	msg, err := buildTripCompletedMessage(trip, time.Now().UTC())
	if err != nil {
		p.recordEvent(ctx, "error")
		return err
	}

	start := time.Now()
	err = p.eventsWriter.WriteMessages(ctx, msg)
	duration := time.Since(start).Seconds()

	if p.metrics != nil {
		p.metrics.RecordMessagingPublish(ctx, p.eventsTopic, duration)
	}

	if err != nil {
		p.recordEvent(ctx, "error")
		return fmt.Errorf("write trip completed event: %w", err)
	}

	p.recordEvent(ctx, "ok")
	return nil
}

func (p *Producer) SendToDLQ(ctx context.Context, orig kafka.Message, reason, errText string) error {
	dlqMsg := buildDLQMessage(orig, reason, errText, time.Now().UTC())

	start := time.Now()
	err := p.dlqWriter.WriteMessages(ctx, dlqMsg)
	duration := time.Since(start).Seconds()

	if p.metrics != nil {
		p.metrics.RecordMessagingPublish(ctx, p.dlqTopic, duration)
	}

	if err != nil {
		return fmt.Errorf("write message to dlq: %w", err)
	}

	return nil
}

func buildTripCompletedMessage(trip model.Trip, occurredAt time.Time) (kafka.Message, error) {
	eventID := uuid.NewString()
	finishedAt := occurredAt
	if trip.FinishedAt != nil {
		finishedAt = trip.FinishedAt.UTC()
	}

	payload := tripCompletedPayload{
		EventID:    eventID,
		EventType:  eventTypeTripCompleted,
		TripID:     trip.ID,
		UserID:     trip.UserID,
		DriverID:   trip.DriverID,
		Price:      trip.Price,
		StartedAt:  trip.StartedAt.UTC().Format(time.RFC3339),
		FinishedAt: finishedAt.Format(time.RFC3339),
		OccurredAt: occurredAt.UTC().Format(time.RFC3339),
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return kafka.Message{}, fmt.Errorf("marshal trip completed event: %w", err)
	}

	return kafka.Message{
		Key:   []byte(trip.ID),
		Value: raw,
		Headers: []kafka.Header{
			{Key: "event_type", Value: []byte(eventTypeTripCompleted)},
			{Key: "event_id", Value: []byte(eventID)},
			{Key: "content-type", Value: []byte("application/json")},
		},
	}, nil
}

func buildDLQMessage(orig kafka.Message, reason, errText string, occurredAt time.Time) kafka.Message {
	headers := make([]kafka.Header, 0, len(orig.Headers)+6)
	headers = append(headers, orig.Headers...)
	headers = append(headers,
		kafka.Header{Key: "dlq.reason", Value: []byte(reason)},
		kafka.Header{Key: "dlq.error", Value: []byte(errText)},
		kafka.Header{Key: "dlq.original_topic", Value: []byte(orig.Topic)},
		kafka.Header{Key: "dlq.original_partition", Value: []byte(strconv.Itoa(orig.Partition))},
		kafka.Header{Key: "dlq.original_offset", Value: []byte(strconv.FormatInt(orig.Offset, 10))},
		kafka.Header{Key: "dlq.occurred_at", Value: []byte(occurredAt.UTC().Format(time.RFC3339))},
	)

	return kafka.Message{
		Key:     orig.Key,
		Value:   orig.Value,
		Headers: headers,
	}
}

func (p *Producer) Close() error {
	var errs []error
	if p.eventsWriter != nil {
		if err := p.eventsWriter.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if p.dlqWriter != nil {
		if err := p.dlqWriter.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (p *Producer) recordEvent(ctx context.Context, result string) {
	if p.metrics != nil {
		p.metrics.EventPublished(ctx, eventTypeTripCompleted, result)
	}
}
