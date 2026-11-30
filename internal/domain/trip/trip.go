package trip

import (
	"time"

	"github.com/google/uuid"
)

type Status string

const (
	StatusActive    Status = "active"
	StatusCompleted Status = "completed"
)

const (
	reasonCannotBeEmpty         = "cannot be empty"
	reasonCoordinatesOutOfRange = "coordinates out of range"
)

type Point struct {
	Latitude  float64
	Longitude float64
}

type Trip struct {
	ID             string
	UserID         string
	DriverID       string
	StartPoint     Point
	EndPoint       Point
	Price          int64
	Status         Status
	StartedAt      time.Time
	FinishedAt     *time.Time
	LastPositionAt *time.Time
}

func (t *Trip) Finish(at time.Time) error {
	if t.Status != StatusActive {
		return ErrTripCompleted
	}
	t.Status = StatusCompleted
	t.FinishedAt = &at
	return nil
}

func (t *Trip) CanAddPosition() error {
	if t.Status != StatusActive {
		return ErrTripCompleted
	}
	return nil
}

func ValidateCreate(userID, driverID uuid.UUID, start, end Point, price int64) error {
	if userID == uuid.Nil {
		return ValidationError{Field: "user_id", Reason: reasonCannotBeEmpty}
	}
	if driverID == uuid.Nil {
		return ValidationError{Field: "driver_id", Reason: reasonCannotBeEmpty}
	}
	if price < 0 {
		return ValidationError{Field: "price", Reason: "cannot be negative"}
	}
	if !validCoordinates(start) {
		return ValidationError{Field: "start_point", Reason: reasonCoordinatesOutOfRange}
	}
	if !validCoordinates(end) {
		return ValidationError{Field: "end_point", Reason: reasonCoordinatesOutOfRange}
	}
	return nil
}

func ValidatePosition(tripID uuid.UUID, coords Point, recordedAt, now time.Time) error {
	if tripID == uuid.Nil {
		return ValidationError{Field: "trip_id", Reason: reasonCannotBeEmpty}
	}
	if !validCoordinates(coords) {
		return ValidationError{Field: "coordinates", Reason: reasonCoordinatesOutOfRange}
	}
	if recordedAt.IsZero() {
		return ValidationError{Field: "recorded_at", Reason: reasonCannotBeEmpty}
	}
	if recordedAt.After(now.Add(time.Minute)) {
		return ValidationError{Field: "recorded_at", Reason: "cannot be more than 1 minute in the future"}
	}
	return nil
}

func validCoordinates(p Point) bool {
	return p.Latitude >= -90 && p.Latitude <= 90 && p.Longitude >= -180 && p.Longitude <= 180
}
