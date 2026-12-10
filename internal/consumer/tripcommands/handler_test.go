package tripcommands_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/segmentio/kafka-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Hil-sys/TripGo-autumn/internal/consumer/tripcommands"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
	"github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/createbycommand"
)

type stubUC struct {
	fn func(ctx context.Context, input createbycommand.Input) (model.Trip, bool, error)
}

func (s *stubUC) Execute(ctx context.Context, input createbycommand.Input) (model.Trip, bool, error) {
	return s.fn(ctx, input)
}

type stubDLQ struct {
	calls []dlqCall
}

type dlqCall struct {
	msg     kafka.Message
	reason  string
	errText string
}

func (s *stubDLQ) SendToDLQ(_ context.Context, orig kafka.Message, reason, errText string) error {
	s.calls = append(s.calls, dlqCall{msg: orig, reason: reason, errText: errText})
	return nil
}

type stubMetrics struct {
	results []string
}

func (s *stubMetrics) CommandConsumed(_ context.Context, result string) {
	s.results = append(s.results, result)
}

func TestHandler_Handle(t *testing.T) {
	t.Parallel()

	cmdID := uuid.NewString()
	userID := uuid.NewString()
	driverID := uuid.NewString()

	validBody := []byte(`{
		"command_id":"` + cmdID + `",
		"user_id":"` + userID + `",
		"driver_id":"` + driverID + `",
		"start_point":{"latitude":59.93,"longitude":30.31},
		"end_point":{"latitude":59.94,"longitude":30.32},
		"price":1450,
		"issued_at":"2026-08-24T12:00:00Z",
		"unknown_future_field":"ignored"
	}`)

	t.Run("valid command creates trip", func(t *testing.T) {
		t.Parallel()
		dlq := &stubDLQ{}
		metrics := &stubMetrics{}
		uc := &stubUC{fn: func(_ context.Context, input createbycommand.Input) (model.Trip, bool, error) {
			assert.Equal(t, cmdID, input.CommandID)
			return model.Trip{ID: uuid.NewString()}, true, nil
		}}

		h := tripcommands.NewHandler(uc, dlq, metrics, nil)
		err := h.Handle(context.Background(), kafka.Message{Value: validBody})
		require.NoError(t, err)
		assert.Empty(t, dlq.calls)
		assert.Equal(t, []string{"ok"}, metrics.results)
	})

	t.Run("duplicate command does not go to dlq", func(t *testing.T) {
		t.Parallel()
		dlq := &stubDLQ{}
		metrics := &stubMetrics{}
		uc := &stubUC{fn: func(_ context.Context, _ createbycommand.Input) (model.Trip, bool, error) {
			return model.Trip{}, false, nil
		}}

		h := tripcommands.NewHandler(uc, dlq, metrics, nil)
		err := h.Handle(context.Background(), kafka.Message{Value: validBody})
		require.NoError(t, err)
		assert.Empty(t, dlq.calls)
		assert.Equal(t, []string{"duplicate"}, metrics.results)
	})

	t.Run("malformed json goes to dlq and commits offset", func(t *testing.T) {
		t.Parallel()
		dlq := &stubDLQ{}
		metrics := &stubMetrics{}
		uc := &stubUC{fn: func(_ context.Context, _ createbycommand.Input) (model.Trip, bool, error) {
			t.Fatal("usecase should not be called")
			return model.Trip{}, false, nil
		}}

		h := tripcommands.NewHandler(uc, dlq, metrics, nil)
		origMsg := kafka.Message{Topic: "trip.commands.v1", Partition: 1, Offset: 42, Value: []byte(`{bad json`)}
		err := h.Handle(context.Background(), origMsg)
		require.NoError(t, err)
		require.Len(t, dlq.calls, 1)
		assert.Equal(t, "invalid_json", dlq.calls[0].reason)
		assert.Equal(t, int64(42), dlq.calls[0].msg.Offset)
		assert.Equal(t, []string{"dlq"}, metrics.results)
	})

	t.Run("execution error goes to dlq", func(t *testing.T) {
		t.Parallel()
		dlq := &stubDLQ{}
		metrics := &stubMetrics{}
		uc := &stubUC{fn: func(_ context.Context, _ createbycommand.Input) (model.Trip, bool, error) {
			return model.Trip{}, false, errors.New("driver busy")
		}}

		h := tripcommands.NewHandler(uc, dlq, metrics, nil)
		err := h.Handle(context.Background(), kafka.Message{Topic: "trip.commands.v1", Value: validBody})
		require.NoError(t, err)
		require.Len(t, dlq.calls, 1)
		assert.Equal(t, "execution_failed", dlq.calls[0].reason)
		assert.Contains(t, dlq.calls[0].errText, "driver busy")
		assert.Equal(t, []string{"dlq"}, metrics.results)
	})
}
