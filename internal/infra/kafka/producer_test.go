package kafka

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/segmentio/kafka-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

func TestBuildTripCompletedMessage(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 8, 24, 12, 18, 0, 0, time.UTC)
	started := now.Add(-18 * time.Minute)
	trip := model.Trip{
		ID:         uuid.NewString(),
		UserID:     uuid.NewString(),
		DriverID:   uuid.NewString(),
		Price:      1450,
		StartedAt:  started,
		FinishedAt: &now,
	}

	msg, err := buildTripCompletedMessage(trip, now)
	require.NoError(t, err)

	assert.Equal(t, []byte(trip.ID), msg.Key)

	var payload tripCompletedPayload
	require.NoError(t, json.Unmarshal(msg.Value, &payload))
	assert.Equal(t, eventTypeTripCompleted, payload.EventType)
	assert.Equal(t, trip.ID, payload.TripID)
	assert.Equal(t, trip.Price, payload.Price)
	assert.NotEmpty(t, payload.EventID)

	headerMap := make(map[string]string, len(msg.Headers))
	for _, h := range msg.Headers {
		headerMap[h.Key] = string(h.Value)
	}
	assert.Equal(t, eventTypeTripCompleted, headerMap["event_type"])
	assert.Equal(t, payload.EventID, headerMap["event_id"])
	assert.Equal(t, "application/json", headerMap["content-type"])
}

func TestBuildDLQMessage(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 8, 24, 12, 20, 0, 0, time.UTC)
	orig := kafka.Message{
		Topic:     "trip.commands.v1",
		Partition: 2,
		Offset:    15,
		Key:       []byte("driver-1"),
		Value:     []byte(`{"bad":"payload"}`),
		Headers:   []kafka.Header{{Key: "content-type", Value: []byte("application/json")}},
	}

	dlq := buildDLQMessage(orig, "validation_failed", "price is required", now)
	assert.Equal(t, orig.Key, dlq.Key)
	assert.Equal(t, orig.Value, dlq.Value)

	headerMap := make(map[string]string, len(dlq.Headers))
	for _, h := range dlq.Headers {
		headerMap[h.Key] = string(h.Value)
	}
	assert.Equal(t, "application/json", headerMap["content-type"])
	assert.Equal(t, "validation_failed", headerMap["dlq.reason"])
	assert.Equal(t, "price is required", headerMap["dlq.error"])
	assert.Equal(t, "trip.commands.v1", headerMap["dlq.original_topic"])
	assert.Equal(t, "2", headerMap["dlq.original_partition"])
	assert.Equal(t, "15", headerMap["dlq.original_offset"])
	assert.Equal(t, "2026-08-24T12:20:00Z", headerMap["dlq.occurred_at"])
}
