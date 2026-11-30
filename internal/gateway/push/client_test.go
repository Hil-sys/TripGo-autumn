package push_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/Hil-sys/TripGo-autumn/internal/gateway/push"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestClient_RequestPosition_Success(t *testing.T) {
	t.Parallel()

	driverID := uuid.NewString()
	tripID := uuid.NewString()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/api/v1/push", r.URL.Path)

		var payload struct {
			RequestID   string            `json:"request_id"`
			RecipientID string            `json:"recipient_id"`
			Kind        string            `json:"kind"`
			Data        map[string]string `json:"data"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		assert.NotEmpty(t, payload.RequestID)
		assert.Equal(t, driverID, payload.RecipientID)
		assert.Equal(t, "REQUEST_POSITION", payload.Kind)
		assert.Equal(t, tripID, payload.Data["trip_id"])

		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"message_id":"m1","accepted_at":"2026-09-01T10:00:00Z"}`))
	}))
	defer srv.Close()

	client := push.NewClient(srv.URL, time.Second)
	defer client.Close()

	err := client.RequestPosition(context.Background(), driverID, tripID)
	assert.NoError(t, err)
}

func TestClient_RequestPosition_StatusErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		statusCode  int
		expectedErr error
	}{
		{
			name:        "4xx error",
			statusCode:  http.StatusBadRequest,
			expectedErr: push.ErrClientResponse,
		},
		{
			name:        "429 too many requests",
			statusCode:  http.StatusTooManyRequests,
			expectedErr: push.ErrClientResponse,
		},
		{
			name:        "5xx error",
			statusCode:  http.StatusServiceUnavailable,
			expectedErr: push.ErrServerResponse,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.statusCode)
				_, _ = w.Write([]byte("error detail"))
			}))
			defer srv.Close()

			client := push.NewClient(srv.URL, time.Second)
			defer client.Close()

			err := client.RequestPosition(context.Background(), uuid.NewString(), uuid.NewString())
			require.Error(t, err)
			assert.ErrorIs(t, err, tt.expectedErr)

			var statusErr *push.StatusError
			require.ErrorAs(t, err, &statusErr)
			assert.Equal(t, tt.statusCode, statusErr.StatusCode)
		})
	}
}

func TestClient_RequestPosition_Timeout(t *testing.T) {
	t.Parallel()

	blockCh := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-blockCh:
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer func() {
		close(blockCh)
		srv.Close()
	}()

	client := push.NewClient(srv.URL, 50*time.Millisecond)
	defer client.Close()

	err := client.RequestPosition(context.Background(), uuid.NewString(), uuid.NewString())
	require.Error(t, err)

	var statusErr *push.StatusError
	assert.False(t, errors.As(err, &statusErr))
	assert.ErrorIs(t, err, context.DeadlineExceeded)
}
