package createbycommand_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
	usecase "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/createbycommand"
)

func TestUsecase_Execute(t *testing.T) {
	t.Parallel()

	cmdID := uuid.NewString()
	userID := uuid.NewString()
	driverID := uuid.NewString()

	validInput := usecase.Input{
		CommandID:  cmdID,
		UserID:     userID,
		DriverID:   driverID,
		StartPoint: model.Point{Latitude: 59.93, Longitude: 30.31},
		EndPoint:   model.Point{Latitude: 59.94, Longitude: 30.32},
		Price:      1450,
	}

	t.Run("success: creates trip and saves processed command", func(t *testing.T) {
		t.Parallel()
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		repo := NewMocktripRepository(ctrl)
		tm := NewMocktxManager(ctrl)

		tm.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
		repo.EXPECT().LockCommand(gomock.Any(), cmdID).Return(nil)
		repo.EXPECT().IsCommandProcessed(gomock.Any(), cmdID).Return(false, nil)
		repo.EXPECT().SaveTrip(gomock.Any(), gomock.Any()).Return(nil)
		repo.EXPECT().SaveStatusHistory(gomock.Any(), gomock.Any(), nil, string(domain.StatusActive)).Return(nil)
		repo.EXPECT().SaveProcessedCommand(gomock.Any(), cmdID, gomock.Any()).Return(true, nil)

		uc := usecase.New(repo, tm, nil)
		tr, created, err := uc.Execute(context.Background(), validInput)
		require.NoError(t, err)
		assert.True(t, created)
		assert.NotEmpty(t, tr.ID)
	})

	t.Run("duplicate: command already processed", func(t *testing.T) {
		t.Parallel()
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		repo := NewMocktripRepository(ctrl)
		tm := NewMocktxManager(ctrl)

		tm.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
		repo.EXPECT().LockCommand(gomock.Any(), cmdID).Return(nil)
		repo.EXPECT().IsCommandProcessed(gomock.Any(), cmdID).Return(true, nil)

		uc := usecase.New(repo, tm, nil)
		_, created, err := uc.Execute(context.Background(), validInput)
		require.NoError(t, err)
		assert.False(t, created)
	})

	t.Run("conflict: new command but driver is busy", func(t *testing.T) {
		t.Parallel()
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		repo := NewMocktripRepository(ctrl)
		tm := NewMocktxManager(ctrl)

		tm.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		})
		repo.EXPECT().LockCommand(gomock.Any(), cmdID).Return(nil)
		repo.EXPECT().IsCommandProcessed(gomock.Any(), cmdID).Return(false, nil)
		repo.EXPECT().SaveTrip(gomock.Any(), gomock.Any()).Return(domain.ErrDriverBusy)

		uc := usecase.New(repo, tm, nil)
		_, created, err := uc.Execute(context.Background(), validInput)
		assert.False(t, created)
		assert.ErrorIs(t, err, domain.ErrDriverBusy)
	})

	t.Run("validation error: invalid command_id", func(t *testing.T) {
		t.Parallel()
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		uc := usecase.New(NewMocktripRepository(ctrl), NewMocktxManager(ctrl), nil)
		bad := validInput
		bad.CommandID = "not-uuid"
		_, created, err := uc.Execute(context.Background(), bad)
		assert.False(t, created)
		var valErr domain.ValidationError
		require.ErrorAs(t, err, &valErr)
	})
}
