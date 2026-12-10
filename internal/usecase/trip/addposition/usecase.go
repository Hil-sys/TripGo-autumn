package addposition

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

type Usecase struct {
	repo      tripRepository
	txManager txManager
	canceller positionQueueCanceller
}

func New(repo tripRepository, tm txManager, canceller positionQueueCanceller) *Usecase {
	return &Usecase{
		repo:      repo,
		txManager: tm,
		canceller: canceller,
	}
}

type Input struct {
	TripID      string
	Coordinates model.Point
	RecordedAt  time.Time
}

func (u *Usecase) Execute(ctx context.Context, input Input) (model.TripPosition, error) {
	tripUUID, err := uuid.Parse(input.TripID)
	if err != nil {
		return model.TripPosition{}, domain.ValidationError{Field: "trip_id", Reason: "must be a valid UUID"}
	}

	err = domain.ValidatePosition(
		tripUUID,
		domain.Point{Latitude: input.Coordinates.Latitude, Longitude: input.Coordinates.Longitude},
		input.RecordedAt,
		time.Now().UTC(),
	)
	if err != nil {
		return model.TripPosition{}, err
	}

	pos := model.TripPosition{
		TripID:      input.TripID,
		Coordinates: input.Coordinates,
		RecordedAt:  input.RecordedAt.UTC(),
	}

	err = u.txManager.Do(ctx, func(txCtx context.Context) error {
		currentTrip, err := u.repo.GetByIDForUpdate(txCtx, input.TripID)
		if err != nil {
			return err
		}

		dTrip := domain.Trip{
			ID:     currentTrip.ID,
			Status: domain.Status(currentTrip.Status),
		}
		if err := dTrip.CanAddPosition(); err != nil {
			return err
		}

		if err := u.repo.SavePosition(txCtx, &pos); err != nil {
			return fmt.Errorf("save position: %w", err)
		}

		if err := u.repo.UpdateLastPositionAt(txCtx, input.TripID, pos.RecordedAt); err != nil {
			return fmt.Errorf("update last position at: %w", err)
		}

		return nil
	})
	if err != nil {
		return model.TripPosition{}, err
	}

	if u.canceller != nil {
		u.canceller.Cancel(input.TripID)
	}

	return pos, nil
}
