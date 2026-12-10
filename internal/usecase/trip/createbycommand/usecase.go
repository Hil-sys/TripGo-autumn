package createbycommand

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

const reasonMustBeUUID = "must be a valid UUID"

var errDuplicateCommand = errors.New("duplicate command")

type Usecase struct {
	repo      tripRepository
	txManager txManager
	logger    *slog.Logger
}

func New(repo tripRepository, tm txManager, logger *slog.Logger) *Usecase {
	return &Usecase{
		repo:      repo,
		txManager: tm,
		logger:    logger,
	}
}

type Input struct {
	CommandID  string
	UserID     string
	DriverID   string
	StartPoint model.Point
	EndPoint   model.Point
	Price      int64
}

func (u *Usecase) Execute(ctx context.Context, input Input) (model.Trip, bool, error) {
	if _, err := uuid.Parse(input.CommandID); err != nil {
		return model.Trip{}, false, domain.ValidationError{Field: "command_id", Reason: reasonMustBeUUID}
	}

	userUUID, err := uuid.Parse(input.UserID)
	if err != nil || userUUID == uuid.Nil {
		return model.Trip{}, false, domain.ValidationError{Field: "user_id", Reason: reasonMustBeUUID}
	}

	driverUUID, err := uuid.Parse(input.DriverID)
	if err != nil || driverUUID == uuid.Nil {
		return model.Trip{}, false, domain.ValidationError{Field: "driver_id", Reason: reasonMustBeUUID}
	}

	err = domain.ValidateCreate(
		userUUID,
		driverUUID,
		domain.Point{Latitude: input.StartPoint.Latitude, Longitude: input.StartPoint.Longitude},
		domain.Point{Latitude: input.EndPoint.Latitude, Longitude: input.EndPoint.Longitude},
		input.Price,
	)
	if err != nil {
		return model.Trip{}, false, err
	}

	trip := model.Trip{
		ID:         uuid.New().String(),
		UserID:     input.UserID,
		DriverID:   input.DriverID,
		StartPoint: input.StartPoint,
		EndPoint:   input.EndPoint,
		Price:      input.Price,
		Status:     string(domain.StatusActive),
		StartedAt:  time.Now().UTC(),
	}

	err = u.txManager.Do(ctx, func(txCtx context.Context) error {
		processed, err := u.repo.IsCommandProcessed(txCtx, input.CommandID)
		if err != nil {
			return fmt.Errorf("check processed command: %w", err)
		}
		if processed {
			return errDuplicateCommand
		}

		if err := u.repo.SaveTrip(txCtx, &trip); err != nil {
			if errors.Is(err, domain.ErrDriverBusy) {
				alreadyProcessed, checkErr := u.repo.IsCommandProcessed(txCtx, input.CommandID)
				if checkErr == nil && alreadyProcessed {
					return errDuplicateCommand
				}
			}
			return fmt.Errorf("save trip: %w", err)
		}

		if err := u.repo.SaveStatusHistory(txCtx, trip.ID, nil, trip.Status); err != nil {
			return fmt.Errorf("save status history: %w", err)
		}

		inserted, err := u.repo.SaveProcessedCommand(txCtx, input.CommandID, trip.ID)
		if err != nil {
			return fmt.Errorf("save processed command: %w", err)
		}
		if !inserted {
			return errDuplicateCommand
		}

		return nil
	})
	if err != nil {
		if errors.Is(err, errDuplicateCommand) {
			return model.Trip{}, false, nil
		}
		return model.Trip{}, false, err
	}

	if u.logger != nil {
		u.logger.InfoContext(ctx, "trip created by command",
			slog.String("command_id", input.CommandID),
			slog.String("trip_id", trip.ID),
			slog.String("user_id", trip.UserID),
			slog.String("driver_id", trip.DriverID),
		)
	}

	return trip, true, nil
}
