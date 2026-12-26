package trip

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	tripv1 "github.com/Hil-sys/TripGo-autumn/internal/generated/trip/v1"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
	addposuc "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/addposition"
	createuc "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/create"
)

type stubCreateUC struct {
	fn func(ctx context.Context, input createuc.Input) (model.Trip, error)
}

func (s *stubCreateUC) Execute(ctx context.Context, input createuc.Input) (model.Trip, error) {
	return s.fn(ctx, input)
}

type stubGetUC struct {
	fn func(ctx context.Context, id string) (model.Trip, error)
}

func (s *stubGetUC) Execute(ctx context.Context, id string) (model.Trip, error) {
	return s.fn(ctx, id)
}

type stubFinishUC struct {
	fn func(ctx context.Context, id string) (model.Trip, error)
}

func (s *stubFinishUC) Execute(ctx context.Context, id string) (model.Trip, error) {
	return s.fn(ctx, id)
}

type stubAddPosUC struct {
	fn func(ctx context.Context, input addposuc.Input) (model.TripPosition, error)
}

func (s *stubAddPosUC) Execute(ctx context.Context, input addposuc.Input) (model.TripPosition, error) {
	return s.fn(ctx, input)
}

type stubListPosUC struct {
	fn func(ctx context.Context, tripID string) ([]model.TripPosition, error)
}

func (s *stubListPosUC) Execute(ctx context.Context, tripID string) ([]model.TripPosition, error) {
	return s.fn(ctx, tripID)
}

func TestServer_AllMethodsAndErrors(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC().Truncate(time.Second)
	tripID := uuid.NewString()
	userID := uuid.NewString()
	driverID := uuid.NewString()

	sampleTrip := model.Trip{
		ID:         tripID,
		UserID:     userID,
		DriverID:   driverID,
		StartPoint: model.Point{Latitude: 59.93, Longitude: 30.31},
		EndPoint:   model.Point{Latitude: 59.94, Longitude: 30.32},
		Price:      1200,
		Status:     string(domain.StatusActive),
		StartedAt:  now,
	}

	srv := NewServer(
		&stubCreateUC{fn: func(_ context.Context, _ createuc.Input) (model.Trip, error) { return sampleTrip, nil }},
		&stubGetUC{fn: func(_ context.Context, _ string) (model.Trip, error) { return sampleTrip, nil }},
		&stubFinishUC{fn: func(_ context.Context, _ string) (model.Trip, error) {
			done := sampleTrip
			done.Status = string(domain.StatusCompleted)
			done.FinishedAt = &now
			return done, nil
		}},
		&stubAddPosUC{fn: func(_ context.Context, _ addposuc.Input) (model.TripPosition, error) {
			return model.TripPosition{
				ID:          10,
				TripID:      tripID,
				Coordinates: model.Point{Latitude: 59.93, Longitude: 30.31},
				RecordedAt:  now,
			}, nil
		}},
		&stubListPosUC{fn: func(_ context.Context, _ string) ([]model.TripPosition, error) {
			return []model.TripPosition{{ID: 10, TripID: tripID, RecordedAt: now}}, nil
		}},
		nil,
		nil,
	)

	ctx := context.Background()

	created, err := srv.CreateTrip(ctx, &tripv1.CreateTripRequest{
		UserId:     userID,
		DriverId:   driverID,
		StartPoint: &tripv1.Coordinates{Latitude: 59.93, Longitude: 30.31},
		EndPoint:   &tripv1.Coordinates{Latitude: 59.94, Longitude: 30.32},
		Price:      1200,
	})
	require.NoError(t, err)
	assert.Equal(t, tripID, created.GetId())
	assert.Equal(t, tripv1.TripStatus_TRIP_STATUS_ACTIVE, created.GetStatus())

	got, err := srv.GetTrip(ctx, &tripv1.GetTripRequest{TripId: tripID})
	require.NoError(t, err)
	assert.Equal(t, tripID, got.GetId())

	finished, err := srv.FinishTrip(ctx, &tripv1.FinishTripRequest{TripId: tripID})
	require.NoError(t, err)
	assert.Equal(t, tripv1.TripStatus_TRIP_STATUS_COMPLETED, finished.GetStatus())
	assert.NotNil(t, finished.GetFinishedAt())

	pos, err := srv.AddPosition(ctx, &tripv1.AddPositionRequest{
		TripId:      tripID,
		Coordinates: &tripv1.Coordinates{Latitude: 59.93, Longitude: 30.31},
		RecordedAt:  timestamppb.New(now),
	})
	require.NoError(t, err)
	assert.Equal(t, int64(10), pos.GetId())

	listResp, err := srv.ListPositions(ctx, &tripv1.ListPositionsRequest{TripId: tripID})
	require.NoError(t, err)
	assert.Len(t, listResp.GetPositions(), 1)
}

func TestToGRPCError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		err      error
		expected codes.Code
	}{
		{"validation", domain.ValidationError{Field: "price", Reason: "negative"}, codes.InvalidArgument},
		{"not found", domain.ErrTripNotFound, codes.NotFound},
		{"completed", domain.ErrTripCompleted, codes.FailedPrecondition},
		{"driver busy", domain.ErrDriverBusy, codes.AlreadyExists},
		{"internal", errors.New("secret pg error"), codes.Internal},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			grpcErr := toGRPCError(tt.err)
			assert.Equal(t, tt.expected, status.Code(grpcErr))
			if tt.expected == codes.Internal {
				assert.NotContains(t, grpcErr.Error(), "secret pg error")
			}
		})
	}
}

func TestProtoConversions_NilAndZeroTimes(t *testing.T) {
	t.Parallel()

	m := model.Trip{
		ID:         uuid.NewString(),
		UserID:     uuid.NewString(),
		DriverID:   uuid.NewString(),
		StartPoint: model.Point{Latitude: 1, Longitude: 2},
		EndPoint:   model.Point{Latitude: 3, Longitude: 4},
		Price:      500,
		Status:     "unknown",
	}

	p := toProtoTrip(m)
	assert.Equal(t, tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED, p.GetStatus())
	assert.Nil(t, p.GetStartedAt())
	assert.Nil(t, p.GetFinishedAt())
	assert.Nil(t, p.GetLastPositionAt())
	assert.Equal(t, model.Point{}, fromProtoCoordinates(nil))
	assert.True(t, fromProtoTimestamp(nil).IsZero())
}

func TestServer_AddPosition_InvalidTimestamp(t *testing.T) {
	t.Parallel()

	srv := NewServer(
		nil, nil, nil,
		&stubAddPosUC{fn: func(_ context.Context, _ addposuc.Input) (model.TripPosition, error) {
			t.Fatal("addPositionUC must not be called for invalid timestamp")
			return model.TripPosition{}, nil
		}},
		nil, nil, nil,
	)

	tests := []struct {
		name string
		ts   *timestamppb.Timestamp
	}{
		{"negative nanos", &timestamppb.Timestamp{Seconds: 100, Nanos: -1}},
		{"nanos >= 1e9", &timestamppb.Timestamp{Seconds: 100, Nanos: 1_500_000_000}},
		{"seconds out of range", &timestamppb.Timestamp{Seconds: 253402300800, Nanos: 0}},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := srv.AddPosition(context.Background(), &tripv1.AddPositionRequest{
				TripId:      uuid.NewString(),
				Coordinates: &tripv1.Coordinates{Latitude: 59.93, Longitude: 30.31},
				RecordedAt:  tt.ts,
			})
			assert.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
}
