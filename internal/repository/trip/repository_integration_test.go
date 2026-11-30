//go:build integration

package trip

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Hil-sys/TripGo-autumn/internal/config"
	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	"github.com/Hil-sys/TripGo-autumn/internal/infra/postgres"
	"github.com/Hil-sys/TripGo-autumn/internal/infra/postgres/transaction"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

func setupIntegrationTest(t *testing.T) (*pgxpool.Pool, *Repository, *transaction.TxManager) {
	t.Helper()
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		// #nosec G101
		dbURL = "postgres://tripgo:tripgo@localhost:5432/tripgo?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cfg := config.DatabaseConfig{
		URL:             dbURL,
		MaxConns:        5,
		MinConns:        1,
		ConnectTimeout:  3 * time.Second,
		QueryTimeout:    3 * time.Second,
		MaxConnLifetime: time.Minute,
	}

	pool, err := postgres.NewPool(ctx, cfg)
	if err != nil {
		t.Skipf("skipping integration test: database not available at %s: %v", dbURL, err)
	}

	tm := transaction.NewTxManager(pool)
	repo := NewRepository(tm, 3*time.Second)

	return pool, repo, tm
}

func TestRepository_Integration_SuccessLifecycle(t *testing.T) {
	pool, repo, tm := setupIntegrationTest(t)

	tripID := uuid.New().String()
	userID := uuid.New().String()
	driverID := uuid.New().String()

	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, "DELETE FROM trip_positions WHERE trip_id = $1", tripID)
		_, _ = pool.Exec(ctx, "DELETE FROM trip_status_history WHERE trip_id = $1", tripID)
		_, _ = pool.Exec(ctx, "DELETE FROM trips WHERE id = $1", tripID)
		pool.Close()
	})

	ctx := context.Background()

	tr := &model.Trip{
		ID:       tripID,
		UserID:   userID,
		DriverID: driverID,
		StartPoint: model.Point{
			Latitude:  55.751244,
			Longitude: 37.618423,
		},
		EndPoint: model.Point{
			Latitude:  55.761244,
			Longitude: 37.628423,
		},
		Price:  750,
		Status: string(domain.StatusActive),
	}

	err := tm.Do(ctx, func(ctx context.Context) error {
		if err := repo.SaveTrip(ctx, tr); err != nil {
			return err
		}
		fromStatus := string(domain.StatusActive)
		return repo.SaveStatusHistory(ctx, tripID, &fromStatus, string(domain.StatusActive))
	})
	require.NoError(t, err)
	assert.False(t, tr.StartedAt.IsZero())

	fetched, err := repo.GetByID(ctx, tripID)
	require.NoError(t, err)
	assert.Equal(t, tripID, fetched.ID)
	assert.Equal(t, userID, fetched.UserID)
	assert.Equal(t, driverID, fetched.DriverID)
	assert.Equal(t, string(domain.StatusActive), fetched.Status)

	finishedAt := time.Now().UTC()
	err = tm.Do(ctx, func(ctx context.Context) error {
		if err := repo.UpdateFinishedStatus(ctx, tripID, finishedAt); err != nil {
			return err
		}
		fromStatus := string(domain.StatusActive)
		return repo.SaveStatusHistory(ctx, tripID, &fromStatus, string(domain.StatusCompleted))
	})
	require.NoError(t, err)

	fetchedCompleted, err := repo.GetByID(ctx, tripID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.StatusCompleted), fetchedCompleted.Status)
	require.NotNil(t, fetchedCompleted.FinishedAt)
}

func TestRepository_Integration_RollbackOnHistoryFailure(t *testing.T) {
	pool, repo, tm := setupIntegrationTest(t)

	tripID := uuid.New().String()
	userID := uuid.New().String()
	driverID := uuid.New().String()

	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, "DELETE FROM trip_status_history WHERE trip_id = $1", tripID)
		_, _ = pool.Exec(ctx, "DELETE FROM trips WHERE id = $1", tripID)
		pool.Close()
	})

	ctx := context.Background()

	tr := &model.Trip{
		ID:       tripID,
		UserID:   userID,
		DriverID: driverID,
		StartPoint: model.Point{
			Latitude:  55.751244,
			Longitude: 37.618423,
		},
		EndPoint: model.Point{
			Latitude:  55.761244,
			Longitude: 37.628423,
		},
		Price:  1000,
		Status: string(domain.StatusActive),
	}

	err := tm.Do(ctx, func(ctx context.Context) error {
		if err := repo.SaveTrip(ctx, tr); err != nil {
			return err
		}
		fromStatus := string(domain.StatusActive)
		return repo.SaveStatusHistory(ctx, tripID, &fromStatus, "invalid_status")
	})
	require.Error(t, err)

	_, err = repo.GetByID(ctx, tripID)
	assert.ErrorIs(t, err, domain.ErrTripNotFound)
}

func TestRepository_Integration_PositionsOutOfOrderAndRollback(t *testing.T) {
	pool, repo, tm := setupIntegrationTest(t)

	tripID := uuid.New().String()
	userID := uuid.New().String()
	driverID := uuid.New().String()

	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, "DELETE FROM trip_positions WHERE trip_id = $1", tripID)
		_, _ = pool.Exec(ctx, "DELETE FROM trips WHERE id = $1", tripID)
		pool.Close()
	})

	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	tr := &model.Trip{
		ID:         tripID,
		UserID:     userID,
		DriverID:   driverID,
		StartPoint: model.Point{Latitude: 59.93, Longitude: 30.31},
		EndPoint:   model.Point{Latitude: 59.94, Longitude: 30.32},
		Price:      500,
		Status:     string(domain.StatusActive),
		StartedAt:  now.Add(-5 * time.Minute),
	}
	require.NoError(t, repo.SaveTrip(ctx, tr))

	newerTime := now.Add(-10 * time.Second)
	olderTime := now.Add(-60 * time.Second)

	// 1. Сохраняем свежую координату
	require.NoError(t, tm.Do(ctx, func(txCtx context.Context) error {
		pos := &model.TripPosition{
			TripID:      tripID,
			Coordinates: model.Point{Latitude: 59.935, Longitude: 30.315},
			RecordedAt:  newerTime,
		}
		if err := repo.SavePosition(txCtx, pos); err != nil {
			return err
		}
		return repo.UpdateLastPositionAt(txCtx, tripID, newerTime)
	}))

	// 2. Сохраняем запоздалую координату — last_position_at не должен откатиться назад
	require.NoError(t, tm.Do(ctx, func(txCtx context.Context) error {
		pos := &model.TripPosition{
			TripID:      tripID,
			Coordinates: model.Point{Latitude: 59.931, Longitude: 30.311},
			RecordedAt:  olderTime,
		}
		if err := repo.SavePosition(txCtx, pos); err != nil {
			return err
		}
		return repo.UpdateLastPositionAt(txCtx, tripID, olderTime)
	}))

	fetched, err := repo.GetByID(ctx, tripID)
	require.NoError(t, err)
	require.NotNil(t, fetched.LastPositionAt)
	assert.True(t, fetched.LastPositionAt.Equal(newerTime), "expected %v, got %v", newerTime, *fetched.LastPositionAt)

	positionsList, err := repo.ListPositionsByTripID(ctx, tripID)
	require.NoError(t, err)
	require.Len(t, positionsList, 2)
	assert.True(t, positionsList[0].RecordedAt.Equal(olderTime))
	assert.True(t, positionsList[1].RecordedAt.Equal(newerTime))

	// 3. Проверка атомарного отката при ошибке внутри транзакции
	futureTime := now.Add(time.Second)
	err = tm.Do(ctx, func(txCtx context.Context) error {
		if err := repo.UpdateLastPositionAt(txCtx, tripID, futureTime); err != nil {
			return err
		}
		// Нарушение CHECK-ограничения latitude > 90 вызывает ошибку и откат транзакции
		return repo.SavePosition(txCtx, &model.TripPosition{
			TripID:      tripID,
			Coordinates: model.Point{Latitude: 95.0, Longitude: 30.0},
			RecordedAt:  futureTime,
		})
	})
	require.Error(t, err)

	fetchedAfterRB, err := repo.GetByID(ctx, tripID)
	require.NoError(t, err)
	assert.True(t, fetchedAfterRB.LastPositionAt.Equal(newerTime))

	positionsAfterRB, err := repo.ListPositionsByTripID(ctx, tripID)
	require.NoError(t, err)
	assert.Len(t, positionsAfterRB, 2)
}

func TestRepository_Integration_ListStaleTrips(t *testing.T) {
	pool, repo, _ := setupIntegrationTest(t)

	freshTripID := uuid.New().String()
	completedTripID := uuid.New().String()
	staleNoPosTripID := uuid.New().String()
	staleOldPosTripID := uuid.New().String()

	createdIDs := []string{freshTripID, completedTripID, staleNoPosTripID, staleOldPosTripID}

	t.Cleanup(func() {
		ctx := context.Background()
		for _, id := range createdIDs {
			_, _ = pool.Exec(ctx, "DELETE FROM trips WHERE id = $1", id)
		}
		pool.Close()
	})

	ctx := context.Background()
	now := time.Now().UTC()

	insertTrip := func(id, status string, startedAt time.Time, lastPos *time.Time) {
		var finishedAt *time.Time
		if status == string(domain.StatusCompleted) {
			tFinish := startedAt.Add(time.Minute)
			finishedAt = &tFinish
		}
		_, err := pool.Exec(ctx, `
			INSERT INTO trips (id, user_id, driver_id, start_latitude, start_longitude, end_latitude, end_longitude, price, status, started_at, finished_at, last_position_at)
			VALUES ($1, $2, $3, 59.9, 30.3, 59.91, 30.31, 500, $4, $5, $6, $7)
		`, id, uuid.NewString(), uuid.NewString(), status, startedAt, finishedAt, lastPos)
		require.NoError(t, err)
	}

	freshPos := now.Add(-5 * time.Second)
	oldPos := now.Add(-90 * time.Second)

	insertTrip(freshTripID, string(domain.StatusActive), now.Add(-5*time.Minute), &freshPos)
	insertTrip(completedTripID, string(domain.StatusCompleted), now.Add(-10*time.Minute), nil)
	insertTrip(staleNoPosTripID, string(domain.StatusActive), now.Add(-2*time.Minute), nil)
	insertTrip(staleOldPosTripID, string(domain.StatusActive), now.Add(-5*time.Minute), &oldPos)

	staleTrips, err := repo.ListStaleTrips(ctx, 30*time.Second)
	require.NoError(t, err)

	foundIDs := make([]string, 0, len(staleTrips))
	for _, st := range staleTrips {
		for _, own := range createdIDs {
			if st.TripID == own {
				foundIDs = append(foundIDs, st.TripID)
			}
		}
	}

	assert.Equal(t, []string{staleNoPosTripID, staleOldPosTripID}, foundIDs)
}
