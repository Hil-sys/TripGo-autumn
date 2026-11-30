package listpositions

import (
	"context"

	"github.com/google/uuid"

	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

type Usecase struct {
	repo tripRepository
}

func New(repo tripRepository) *Usecase {
	return &Usecase{repo: repo}
}

func (u *Usecase) Execute(ctx context.Context, tripID string) ([]model.TripPosition, error) {
	if _, err := uuid.Parse(tripID); err != nil {
		return nil, domain.ValidationError{Field: "trip_id", Reason: "must be a valid UUID"}
	}

	if _, err := u.repo.GetByID(ctx, tripID); err != nil {
		return nil, err
	}

	return u.repo.ListPositionsByTripID(ctx, tripID)
}
