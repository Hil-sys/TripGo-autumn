package trip

import (
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	tripv1 "github.com/Hil-sys/TripGo-autumn/internal/generated/trip/v1"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

func toProtoTrip(t model.Trip) *tripv1.Trip {
	res := &tripv1.Trip{
		Id:       t.ID,
		UserId:   t.UserID,
		DriverId: t.DriverID,
		StartPoint: &tripv1.Coordinates{
			Latitude:  t.StartPoint.Latitude,
			Longitude: t.StartPoint.Longitude,
		},
		EndPoint: &tripv1.Coordinates{
			Latitude:  t.EndPoint.Latitude,
			Longitude: t.EndPoint.Longitude,
		},
		Price:     t.Price,
		Status:    toProtoStatus(t.Status),
		StartedAt: toProtoTimestamp(&t.StartedAt),
	}

	if t.FinishedAt != nil {
		res.FinishedAt = toProtoTimestamp(t.FinishedAt)
	}
	if t.LastPositionAt != nil {
		res.LastPositionAt = toProtoTimestamp(t.LastPositionAt)
	}

	return res
}

func toProtoStatus(s string) tripv1.TripStatus {
	switch domain.Status(s) {
	case domain.StatusActive:
		return tripv1.TripStatus_TRIP_STATUS_ACTIVE
	case domain.StatusCompleted:
		return tripv1.TripStatus_TRIP_STATUS_COMPLETED
	default:
		return tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED
	}
}

func toProtoPosition(p model.TripPosition) *tripv1.Position {
	return &tripv1.Position{
		Id:     p.ID,
		TripId: p.TripID,
		Coordinates: &tripv1.Coordinates{
			Latitude:  p.Coordinates.Latitude,
			Longitude: p.Coordinates.Longitude,
		},
		RecordedAt: toProtoTimestamp(&p.RecordedAt),
	}
}

func toProtoTimestamp(t *time.Time) *timestamppb.Timestamp {
	if t == nil || t.IsZero() {
		return nil
	}
	return timestamppb.New(*t)
}

func fromProtoCoordinates(c *tripv1.Coordinates) model.Point {
	if c == nil {
		return model.Point{}
	}
	return model.Point{
		Latitude:  c.Latitude,
		Longitude: c.Longitude,
	}
}

func fromProtoTimestamp(ts *timestamppb.Timestamp) time.Time {
	if ts == nil {
		return time.Time{}
	}
	return ts.AsTime().UTC()
}
