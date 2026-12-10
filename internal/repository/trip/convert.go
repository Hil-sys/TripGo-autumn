package trip

import (
	"time"

	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

type dbTripRow struct {
	ID             string
	UserID         string
	DriverID       string
	StartLatitude  float64
	StartLongitude float64
	EndLatitude    float64
	EndLongitude   float64
	Price          int64
	Status         string
	StartedAt      time.Time
	FinishedAt     *time.Time
	LastPositionAt *time.Time
}

func toModelTrip(row dbTripRow) model.Trip {
	return model.Trip{
		ID:       row.ID,
		UserID:   row.UserID,
		DriverID: row.DriverID,
		StartPoint: model.Point{
			Latitude:  row.StartLatitude,
			Longitude: row.StartLongitude,
		},
		EndPoint: model.Point{
			Latitude:  row.EndLatitude,
			Longitude: row.EndLongitude,
		},
		Price:          row.Price,
		Status:         row.Status,
		StartedAt:      row.StartedAt,
		FinishedAt:     row.FinishedAt,
		LastPositionAt: row.LastPositionAt,
	}
}

type dbPositionRow struct {
	ID         int64
	TripID     string
	Latitude   float64
	Longitude  float64
	RecordedAt time.Time
}

func toModelPosition(row dbPositionRow) model.TripPosition {
	return model.TripPosition{
		ID:     row.ID,
		TripID: row.TripID,
		Coordinates: model.Point{
			Latitude:  row.Latitude,
			Longitude: row.Longitude,
		},
		RecordedAt: row.RecordedAt,
	}
}
