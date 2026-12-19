package trip

import (
	"context"
	"errors"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

func (r *Repository) GetByID(ctx context.Context, id string) (model.Trip, error) {
	return r.getTrip(ctx, id, false)
}

func (r *Repository) GetByIDForUpdate(ctx context.Context, id string) (model.Trip, error) {
	return r.getTrip(ctx, id, true)
}

func (r *Repository) getTrip(ctx context.Context, id string, forUpdate bool) (model.Trip, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	q := r.txManager.GetQueryer(ctx)

	builder := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select("id", "user_id", "driver_id", "start_latitude", "start_longitude",
			"end_latitude", "end_longitude", "price", "status", "started_at", "finished_at", "last_position_at").
		From("trips").
		Where(sq.Eq{"id": id})

	if forUpdate {
		builder = builder.Suffix("FOR UPDATE")
	}

	query, args, err := builder.ToSql()
	if err != nil {
		return model.Trip{}, fmt.Errorf("build select trip sql: %w", err)
	}

	var row dbTripRow
	err = q.QueryRow(ctx, query, args...).Scan(
		&row.ID, &row.UserID, &row.DriverID,
		&row.StartLatitude, &row.StartLongitude,
		&row.EndLatitude, &row.EndLongitude,
		&row.Price, &row.Status, &row.StartedAt, &row.FinishedAt, &row.LastPositionAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.Trip{}, domain.ErrTripNotFound
		}
		return model.Trip{}, fmt.Errorf("scan trip row: %w", err)
	}

	return toModelTrip(row), nil
}

func (r *Repository) ListPositionsByTripID(ctx context.Context, tripID string) ([]model.TripPosition, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	q := r.txManager.GetQueryer(ctx)

	query, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select("id", "trip_id", "latitude", "longitude", "recorded_at").
		From("trip_positions").
		Where(sq.Eq{"trip_id": tripID}).
		OrderBy("recorded_at ASC", "id ASC").
		ToSql()
	if err != nil {
		return nil, fmt.Errorf("build select positions sql: %w", err)
	}

	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query positions: %w", err)
	}
	defer rows.Close()

	var positions []model.TripPosition
	for rows.Next() {
		var row dbPositionRow
		if err := rows.Scan(&row.ID, &row.TripID, &row.Latitude, &row.Longitude, &row.RecordedAt); err != nil {
			return nil, fmt.Errorf("scan position row: %w", err)
		}
		positions = append(positions, toModelPosition(row))
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate position rows: %w", err)
	}

	return positions, nil
}

func (r *Repository) ListStaleTrips(ctx context.Context, staleAfter time.Duration) ([]model.StaleTrip, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	q := r.txManager.GetQueryer(ctx)

	query, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select("id", "driver_id").
		From("trips").
		Where(sq.Eq{"status": string(domain.StatusActive)}).
		Where(sq.Expr("COALESCE(last_position_at, started_at) < now() - make_interval(secs => ?)", staleAfter.Seconds())).
		OrderBy("COALESCE(last_position_at, started_at) ASC", "id ASC").
		ToSql()
	if err != nil {
		return nil, fmt.Errorf("build select stale trips sql: %w", err)
	}

	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query stale trips: %w", err)
	}
	defer rows.Close()

	var trips []model.StaleTrip
	for rows.Next() {
		var item model.StaleTrip
		if err := rows.Scan(&item.TripID, &item.DriverID); err != nil {
			return nil, fmt.Errorf("scan stale trip row: %w", err)
		}
		trips = append(trips, item)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate stale trip rows: %w", err)
	}

	return trips, nil
}

func (r *Repository) CountActiveTrips(ctx context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	q := r.txManager.GetQueryer(ctx)

	query, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select("COUNT(*)").
		From("trips").
		Where(sq.Eq{"status": string(domain.StatusActive)}).
		ToSql()
	if err != nil {
		return 0, fmt.Errorf("build count active trips sql: %w", err)
	}

	var count int64
	if err := q.QueryRow(ctx, query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("scan active trips count: %w", err)
	}

	return count, nil
}

func (r *Repository) IsCommandProcessed(ctx context.Context, commandID string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	q := r.txManager.GetQueryer(ctx)

	query, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select("EXISTS(SELECT 1 FROM processed_commands WHERE command_id = ?)").
		ToSql()
	if err != nil {
		return false, fmt.Errorf("build check processed command sql: %w", err)
	}

	var exists bool
	if err := q.QueryRow(ctx, query, commandID).Scan(&exists); err != nil {
		return false, fmt.Errorf("scan processed command exists: %w", err)
	}
	_ = args

	return exists, nil
}

func (r *Repository) LockCommand(ctx context.Context, commandID string) error {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	q := r.txManager.GetQueryer(ctx)

	if _, err := q.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", commandID); err != nil {
		return fmt.Errorf("acquire command advisory lock: %w", err)
	}

	return nil
}
