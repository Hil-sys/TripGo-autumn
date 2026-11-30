package addposition_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	"github.com/Hil-sys/TripGo-autumn/internal/generated"
	addposhandler "github.com/Hil-sys/TripGo-autumn/internal/http/trip/addposition"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

const codeInvalidRequest = "invalid_request"

func TestHandler_Handle(t *testing.T) {
	t.Parallel()

	tripID := uuid.New().String()
	now := time.Now().UTC().Truncate(time.Second)

	tests := []struct {
		name           string
		body           string
		setupMocks     func(uc *MockusecaseInterface, metrics *MockmetricsRecorder)
		expectedStatus int
		expectedCode   string
	}{
		{
			name: "success: 201 created",
			body: `{
				"coordinates": {"latitude": 59.9350, "longitude": 30.3350},
				"recorded_at": "` + now.Format(time.RFC3339) + `"
			}`,
			setupMocks: func(uc *MockusecaseInterface, metrics *MockmetricsRecorder) {
				uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(model.TripPosition{
					ID:          42,
					TripID:      tripID,
					Coordinates: model.Point{Latitude: 59.9350, Longitude: 30.3350},
					RecordedAt:  now,
				}, nil)
				metrics.EXPECT().PositionSaved(gomock.Any())
			},
			expectedStatus: http.StatusCreated,
		},
		{
			name: "success: zero coordinates allowed",
			body: `{
				"coordinates": {"latitude": 0, "longitude": 0},
				"recorded_at": "` + now.Format(time.RFC3339) + `"
			}`,
			setupMocks: func(uc *MockusecaseInterface, metrics *MockmetricsRecorder) {
				uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(model.TripPosition{
					ID:          1,
					TripID:      tripID,
					Coordinates: model.Point{Latitude: 0, Longitude: 0},
					RecordedAt:  now,
				}, nil)
				metrics.EXPECT().PositionSaved(gomock.Any())
			},
			expectedStatus: http.StatusCreated,
		},
		{
			name: "bad request: missing coordinates",
			body: `{
				"recorded_at": "` + now.Format(time.RFC3339) + `"
			}`,
			setupMocks:     func(_ *MockusecaseInterface, _ *MockmetricsRecorder) {},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   codeInvalidRequest,
		},
		{
			name: "bad request: null latitude",
			body: `{
				"coordinates": {"latitude": null, "longitude": 30.3350},
				"recorded_at": "` + now.Format(time.RFC3339) + `"
			}`,
			setupMocks:     func(_ *MockusecaseInterface, _ *MockmetricsRecorder) {},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   codeInvalidRequest,
		},
		{
			name: "bad request: missing recorded_at",
			body: `{
				"coordinates": {"latitude": 59.9350, "longitude": 30.3350}
			}`,
			setupMocks:     func(_ *MockusecaseInterface, _ *MockmetricsRecorder) {},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   codeInvalidRequest,
		},
		{
			name: "bad request: invalid recorded_at format",
			body: `{
				"coordinates": {"latitude": 59.9350, "longitude": 30.3350},
				"recorded_at": "not-a-timestamp"
			}`,
			setupMocks:     func(_ *MockusecaseInterface, _ *MockmetricsRecorder) {},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   codeInvalidRequest,
		},
		{
			name: "bad request: unknown field",
			body: `{
				"coordinates": {"latitude": 59.9350, "longitude": 30.3350},
				"recorded_at": "` + now.Format(time.RFC3339) + `",
				"extra": 123
			}`,
			setupMocks:     func(_ *MockusecaseInterface, _ *MockmetricsRecorder) {},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   codeInvalidRequest,
		},
		{
			name: "bad request: trailing json object",
			body: `{"coordinates":{"latitude":59.93,"longitude":30.33},"recorded_at":"` + now.Format(time.RFC3339) + `"}{"x":1}`,
			setupMocks: func(_ *MockusecaseInterface, _ *MockmetricsRecorder) {
			},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   codeInvalidRequest,
		},
		{
			name: "not found: 404 trip_not_found",
			body: `{
				"coordinates": {"latitude": 59.9350, "longitude": 30.3350},
				"recorded_at": "` + now.Format(time.RFC3339) + `"
			}`,
			setupMocks: func(uc *MockusecaseInterface, _ *MockmetricsRecorder) {
				uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(model.TripPosition{}, domain.ErrTripNotFound)
			},
			expectedStatus: http.StatusNotFound,
			expectedCode:   "trip_not_found",
		},
		{
			name: "conflict: 409 trip_completed",
			body: `{
				"coordinates": {"latitude": 59.9350, "longitude": 30.3350},
				"recorded_at": "` + now.Format(time.RFC3339) + `"
			}`,
			setupMocks: func(uc *MockusecaseInterface, _ *MockmetricsRecorder) {
				uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(model.TripPosition{}, domain.ErrTripCompleted)
			},
			expectedStatus: http.StatusConflict,
			expectedCode:   "trip_completed",
		},
		{
			name: "internal error: 500 without leaking details",
			body: `{
				"coordinates": {"latitude": 59.9350, "longitude": 30.3350},
				"recorded_at": "` + now.Format(time.RFC3339) + `"
			}`,
			setupMocks: func(uc *MockusecaseInterface, _ *MockmetricsRecorder) {
				uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(model.TripPosition{}, errors.New("secret pg error"))
			},
			expectedStatus: http.StatusInternalServerError,
			expectedCode:   "internal_error",
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			ucMock := NewMockusecaseInterface(ctrl)
			metricsMock := NewMockmetricsRecorder(ctrl)
			tt.setupMocks(ucMock, metricsMock)

			h := addposhandler.NewHandler(ucMock, metricsMock, nil)

			req := httptest.NewRequest(http.MethodPost, "/api/v1/trips/"+tripID+"/positions", bytes.NewBufferString(tt.body))
			w := httptest.NewRecorder()

			h.Handle(w, req, tripID)

			assert.Equal(t, tt.expectedStatus, w.Code)

			if tt.expectedCode != "" {
				assert.Equal(t, "application/problem+json", w.Header().Get("Content-Type"))
				var prob api.Problem
				require.NoError(t, json.NewDecoder(w.Body).Decode(&prob))
				assert.Equal(t, tt.expectedCode, prob.Code)
				assert.Equal(t, tt.expectedStatus, int(prob.Status))
				if tt.expectedStatus == http.StatusInternalServerError {
					assert.NotContains(t, *prob.Detail, "secret pg error")
				}
			} else {
				assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
				var resp api.TripPosition
				require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
				assert.Equal(t, tripID, resp.TripId.String())
			}
		})
	}
}
