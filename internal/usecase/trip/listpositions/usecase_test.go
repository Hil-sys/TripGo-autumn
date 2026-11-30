package listpositions_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
	usecase "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/listpositions"
)

func TestUsecase_Execute(t *testing.T) {
	t.Parallel()

	tripID := uuid.New().String()
	now := time.Now().UTC()

	tests := []struct {
		name          string
		tripID        string
		setupMocks    func(r *MocktripRepository)
		expectedLen   int
		expectedError error
		checkValErr   bool
	}{
		{
			name:   "success: returns positions",
			tripID: tripID,
			setupMocks: func(r *MocktripRepository) {
				r.EXPECT().GetByID(gomock.Any(), tripID).Return(model.Trip{ID: tripID}, nil)
				r.EXPECT().ListPositionsByTripID(gomock.Any(), tripID).Return([]model.TripPosition{
					{ID: 1, TripID: tripID, RecordedAt: now.Add(-time.Minute)},
					{ID: 2, TripID: tripID, RecordedAt: now},
				}, nil)
			},
			expectedLen: 2,
		},
		{
			name:   "success: empty route",
			tripID: tripID,
			setupMocks: func(r *MocktripRepository) {
				r.EXPECT().GetByID(gomock.Any(), tripID).Return(model.Trip{ID: tripID}, nil)
				r.EXPECT().ListPositionsByTripID(gomock.Any(), tripID).Return(nil, nil)
			},
			expectedLen: 0,
		},
		{
			name:        "validation error: invalid uuid",
			tripID:      "bad-uuid",
			setupMocks:  func(_ *MocktripRepository) {},
			checkValErr: true,
		},
		{
			name:   "not found: trip does not exist",
			tripID: tripID,
			setupMocks: func(r *MocktripRepository) {
				r.EXPECT().GetByID(gomock.Any(), tripID).Return(model.Trip{}, domain.ErrTripNotFound)
			},
			expectedError: domain.ErrTripNotFound,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			repoMock := NewMocktripRepository(ctrl)
			tt.setupMocks(repoMock)

			uc := usecase.New(repoMock)
			res, err := uc.Execute(context.Background(), tt.tripID)

			switch {
			case tt.checkValErr:
				var valErr domain.ValidationError
				require.ErrorAs(t, err, &valErr)
			case tt.expectedError != nil:
				assert.ErrorIs(t, err, tt.expectedError)
			default:
				require.NoError(t, err)
				assert.Len(t, res, tt.expectedLen)
			}
		})
	}
}
