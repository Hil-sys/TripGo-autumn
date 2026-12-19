package trip

import (
	"context"
	"errors"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5/pgconn"

	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

func (r *Repository) SaveTrip(ctx context.Context, t *model.Trip) error {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	q := r.txManager.GetQueryer(ctx)

	query, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Insert("trips").
		Columns("id", "user_id", "driver_id", "start_latitude", "start_longitude",
			"end_latitude", "end_longitude", "price", "status", "started_at").
		Values(t.ID, t.UserID, t.DriverID, t.StartPoint.Latitude, t.StartPoint.Longitude,
			t.EndPoint.Latitude, t.EndPoint.Longitude, t.Price, t.Status, t.StartedAt).
		Suffix("RETURNING started_at").
		ToSql()
	if err != nil {
		return fmt.Errorf("build insert trip sql: %w", err)
	}

	err = q.QueryRow(ctx, query, args...).Scan(&t.StartedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.ErrDriverBusy
		}
		return fmt.Errorf("execute insert trip: %w", err)
	}

	return nil
}

func (r *Repository) SaveStatusHistory(ctx context.Context, tripID string, fromStatus *string, toStatus string) error {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	q := r.txManager.GetQueryer(ctx)

	query, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Insert("trip_status_history").
		Columns("trip_id", "from_status", "to_status").
		Values(tripID, fromStatus, toStatus).
		ToSql()
	if err != nil {
		return fmt.Errorf("build insert history sql: %w", err)
	}

	if _, err := q.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("execute insert history: %w", err)
	}

	return nil
}

func (r *Repository) UpdateFinishedStatus(ctx context.Context, id string, finishedAt time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	q := r.txManager.GetQueryer(ctx)

	query, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Update("trips").
		Set("status", string(domain.StatusCompleted)).
		Set("finished_at", finishedAt).
		Set("updated_at", finishedAt).
		Where(sq.Eq{"id": id}).
		ToSql()
	if err != nil {
		return fmt.Errorf("build update trip sql: %w", err)
	}

	if _, err := q.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("execute update trip: %w", err)
	}

	return nil
}

func (r *Repository) SavePosition(ctx context.Context, pos *model.TripPosition) error {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	q := r.txManager.GetQueryer(ctx)

	query, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Insert("trip_positions").
		Columns("trip_id", "latitude", "longitude", "recorded_at").
		Values(pos.TripID, pos.Coordinates.Latitude, pos.Coordinates.Longitude, pos.RecordedAt).
		Suffix("RETURNING id").
		ToSql()
	if err != nil {
		return fmt.Errorf("build insert position sql: %w", err)
	}

	if err := q.QueryRow(ctx, query, args...).Scan(&pos.ID); err != nil {
		return fmt.Errorf("execute insert position: %w", err)
	}

	return nil
}

func (r *Repository) UpdateLastPositionAt(ctx context.Context, tripID string, recordedAt time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	q := r.txManager.GetQueryer(ctx)

	query, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Update("trips").
		Set("last_position_at", recordedAt).
		Set("updated_at", sq.Expr("now()")).
		Where(sq.Eq{"id": tripID}).
		Where(sq.Expr("(last_position_at IS NULL OR last_position_at < ?)", recordedAt)).
		ToSql()
	if err != nil {
		return fmt.Errorf("build update last_position_at sql: %w", err)
	}

	if _, err := q.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("execute update last_position_at: %w", err)
	}

	return nil
}

func (r *Repository) SaveProcessedCommand(ctx context.Context, commandID, tripID string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	q := r.txManager.GetQueryer(ctx)

	query, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Insert("processed_commands").
		Columns("command_id", "trip_id").
		Values(commandID, tripID).
		Suffix("ON CONFLICT (command_id) DO NOTHING").
		ToSql()
	if err != nil {
		return false, fmt.Errorf("build insert processed command sql: %w", err)
	}

	tag, err := q.Exec(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("execute insert processed command: %w", err)
	}

	return tag.RowsAffected() > 0, nil
}
