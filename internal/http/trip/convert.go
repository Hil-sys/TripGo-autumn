package trip

import (
	"github.com/google/uuid"

	"github.com/Hil-sys/TripGo-autumn/internal/generated"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

func ToAPI(t model.Trip) api.Trip {
	tripUUID, _ := uuid.Parse(t.ID)
	userID, _ := uuid.Parse(t.UserID)
	driverUUID, _ := uuid.Parse(t.DriverID)

	status := api.TripStatus(t.Status)

	return api.Trip{
		Id:       tripUUID,
		UserId:   userID,
		DriverId: driverUUID,
		StartPoint: api.Coordinates{
			Latitude:  t.StartPoint.Latitude,
			Longitude: t.StartPoint.Longitude,
		},
		EndPoint: api.Coordinates{
			Latitude:  t.EndPoint.Latitude,
			Longitude: t.EndPoint.Longitude,
		},
		Price:          t.Price,
		Status:         status,
		StartedAt:      t.StartedAt,
		FinishedAt:     t.FinishedAt,
		LastPositionAt: t.LastPositionAt,
	}
}

func PositionToAPI(p model.TripPosition) api.TripPosition {
	tripUUID, _ := uuid.Parse(p.TripID)

	return api.TripPosition{
		Id:     p.ID,
		TripId: tripUUID,
		Coordinates: api.Coordinates{
			Latitude:  p.Coordinates.Latitude,
			Longitude: p.Coordinates.Longitude,
		},
		RecordedAt: p.RecordedAt,
	}
}

func PositionsToAPI(positions []model.TripPosition) api.TripPositionsResponse {
	res := make([]api.TripPosition, 0, len(positions))
	for _, p := range positions {
		res = append(res, PositionToAPI(p))
	}

	return api.TripPositionsResponse{
		Positions: res,
	}
}
