package listpositions_test

import (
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
	listposhandler "github.com/Hil-sys/TripGo-autumn/internal/http/trip/listpositions"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

func TestHandler_Handle(t *testing.T) {
	t.Parallel()

	tripID := uuid.New().String()
	now := time.Now().UTC()

	tests := []struct {
		name           string
		setupMocks     func(uc *MockusecaseInterface)
		expectedStatus int
		expectedCode   string
		expectedLen    int
	}{
		{
			name: "success: returns positions list",
			setupMocks: func(uc *MockusecaseInterface) {
				uc.EXPECT().Execute(gomock.Any(), tripID).Return([]model.TripPosition{
					{
						ID:          1,
						TripID:      tripID,
						Coordinates: model.Point{Latitude: 59.93, Longitude: 30.33},
						RecordedAt:  now,
					},
				}, nil)
			},
			expectedStatus: http.StatusOK,
			expectedLen:    1,
		},
		{
			name: "success: empty array when no positions",
			setupMocks: func(uc *MockusecaseInterface) {
				uc.EXPECT().Execute(gomock.Any(), tripID).Return(nil, nil)
			},
			expectedStatus: http.StatusOK,
			expectedLen:    0,
		},
		{
			name: "not found: 404 trip_not_found",
			setupMocks: func(uc *MockusecaseInterface) {
				uc.EXPECT().Execute(gomock.Any(), tripID).Return(nil, domain.ErrTripNotFound)
			},
			expectedStatus: http.StatusNotFound,
			expectedCode:   "trip_not_found",
		},
		{
			name: "internal error: 500 without leaking details",
			setupMocks: func(uc *MockusecaseInterface) {
				uc.EXPECT().Execute(gomock.Any(), tripID).Return(nil, errors.New("sql panic"))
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
			tt.setupMocks(ucMock)

			h := listposhandler.NewHandler(ucMock, nil)

			req := httptest.NewRequest(http.MethodGet, "/api/v1/trips/"+tripID+"/positions", nil)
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
					assert.NotContains(t, *prob.Detail, "sql panic")
				}
			} else {
				var resp api.TripPositionsResponse
				require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
				assert.NotNil(t, resp.Positions)
				assert.Len(t, resp.Positions, tt.expectedLen)
			}
		})
	}
}
