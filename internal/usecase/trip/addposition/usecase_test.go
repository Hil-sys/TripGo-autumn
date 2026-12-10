package addposition_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
	usecase "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/addposition"
)

func TestUsecase_Execute(t *testing.T) {
	t.Parallel()

	tripID := uuid.New().String()
	now := time.Now().UTC()

	tests := []struct {
		name          string
		input         usecase.Input
		setupMocks    func(r *MocktripRepository, tm *MocktxManager, c *MockpositionQueueCanceller)
		expectedError error
		checkValErr   bool
	}{
		{
			name: "success: saves position, updates last_position_at, cancels queue task",
			input: usecase.Input{
				TripID:      tripID,
				Coordinates: model.Point{Latitude: 59.93, Longitude: 30.33},
				RecordedAt:  now.Add(-5 * time.Second),
			},
			setupMocks: func(r *MocktripRepository, tm *MocktxManager, c *MockpositionQueueCanceller) {
				tm.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
					return fn(ctx)
				})
				r.EXPECT().GetByIDForUpdate(gomock.Any(), tripID).Return(model.Trip{
					ID:     tripID,
					Status: string(domain.StatusActive),
				}, nil)
				r.EXPECT().SavePosition(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, pos *model.TripPosition) error {
					pos.ID = 42
					return nil
				})
				r.EXPECT().UpdateLastPositionAt(gomock.Any(), tripID, gomock.Any()).Return(nil)
				c.EXPECT().Cancel(tripID)
			},
		},
		{
			name: "validation error: invalid uuid",
			input: usecase.Input{
				TripID:      "not-a-uuid",
				Coordinates: model.Point{Latitude: 59.93, Longitude: 30.33},
				RecordedAt:  now,
			},
			setupMocks:  func(_ *MocktripRepository, _ *MocktxManager, _ *MockpositionQueueCanceller) {},
			checkValErr: true,
		},
		{
			name: "validation error: recorded_at far in future",
			input: usecase.Input{
				TripID:      tripID,
				Coordinates: model.Point{Latitude: 59.93, Longitude: 30.33},
				RecordedAt:  now.Add(5 * time.Minute),
			},
			setupMocks:  func(_ *MocktripRepository, _ *MocktxManager, _ *MockpositionQueueCanceller) {},
			checkValErr: true,
		},
		{
			name: "not found: trip does not exist",
			input: usecase.Input{
				TripID:      tripID,
				Coordinates: model.Point{Latitude: 59.93, Longitude: 30.33},
				RecordedAt:  now,
			},
			setupMocks: func(r *MocktripRepository, tm *MocktxManager, _ *MockpositionQueueCanceller) {
				tm.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
					return fn(ctx)
				})
				r.EXPECT().GetByIDForUpdate(gomock.Any(), tripID).Return(model.Trip{}, domain.ErrTripNotFound)
			},
			expectedError: domain.ErrTripNotFound,
		},
		{
			name: "conflict: trip already completed",
			input: usecase.Input{
				TripID:      tripID,
				Coordinates: model.Point{Latitude: 59.93, Longitude: 30.33},
				RecordedAt:  now,
			},
			setupMocks: func(r *MocktripRepository, tm *MocktxManager, _ *MockpositionQueueCanceller) {
				tm.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
					return fn(ctx)
				})
				r.EXPECT().GetByIDForUpdate(gomock.Any(), tripID).Return(model.Trip{
					ID:     tripID,
					Status: string(domain.StatusCompleted),
				}, nil)
			},
			expectedError: domain.ErrTripCompleted,
		},
		{
			name: "db failure: rollback does not cancel queue task",
			input: usecase.Input{
				TripID:      tripID,
				Coordinates: model.Point{Latitude: 59.93, Longitude: 30.33},
				RecordedAt:  now,
			},
			setupMocks: func(r *MocktripRepository, tm *MocktxManager, _ *MockpositionQueueCanceller) {
				tm.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
					return fn(ctx)
				})
				r.EXPECT().GetByIDForUpdate(gomock.Any(), tripID).Return(model.Trip{
					ID:     tripID,
					Status: string(domain.StatusActive),
				}, nil)
				r.EXPECT().SavePosition(gomock.Any(), gomock.Any()).Return(errors.New("insert failed"))
			},
			expectedError: errors.New("insert failed"),
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			repoMock := NewMocktripRepository(ctrl)
			txMock := NewMocktxManager(ctrl)
			cancellerMock := NewMockpositionQueueCanceller(ctrl)
			tt.setupMocks(repoMock, txMock, cancellerMock)

			uc := usecase.New(repoMock, txMock, cancellerMock)
			res, err := uc.Execute(context.Background(), tt.input)

			switch {
			case tt.checkValErr:
				var valErr domain.ValidationError
				require.ErrorAs(t, err, &valErr)
			case tt.expectedError != nil:
				require.Error(t, err)
				if errors.Is(tt.expectedError, domain.ErrTripNotFound) || errors.Is(tt.expectedError, domain.ErrTripCompleted) {
					assert.ErrorIs(t, err, tt.expectedError)
				}
			default:
				require.NoError(t, err)
				assert.Equal(t, int64(42), res.ID)
				assert.Equal(t, tt.input.TripID, res.TripID)
			}
		})
	}
}
