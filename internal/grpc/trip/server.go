package trip

import (
	"context"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	tripv1 "github.com/Hil-sys/TripGo-autumn/internal/generated/trip/v1"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
	addposuc "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/addposition"
	createuc "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/create"
)

type (
	createUsecase interface {
		Execute(ctx context.Context, input createuc.Input) (model.Trip, error)
	}

	getUsecase interface {
		Execute(ctx context.Context, id string) (model.Trip, error)
	}

	finishUsecase interface {
		Execute(ctx context.Context, id string) (model.Trip, error)
	}

	addPositionUsecase interface {
		Execute(ctx context.Context, input addposuc.Input) (model.TripPosition, error)
	}

	listPositionsUsecase interface {
		Execute(ctx context.Context, tripID string) ([]model.TripPosition, error)
	}

	metricsRecorder interface {
		TripCreated(ctx context.Context)
		TripCompleted(ctx context.Context)
		PositionSaved(ctx context.Context)
		RecordRPCServer(ctx context.Context, method, statusCode string, durationSeconds float64)
	}
)

type Server struct {
	tripv1.UnimplementedTripServiceServer
	createUC        createUsecase
	getUC           getUsecase
	finishUC        finishUsecase
	addPositionUC   addPositionUsecase
	listPositionsUC listPositionsUsecase
	metrics         metricsRecorder
	logger          *slog.Logger
}

func NewServer(
	createUC createUsecase,
	getUC getUsecase,
	finishUC finishUsecase,
	addPositionUC addPositionUsecase,
	listPositionsUC listPositionsUsecase,
	metrics metricsRecorder,
	logger *slog.Logger,
) *Server {
	return &Server{
		createUC:        createUC,
		getUC:           getUC,
		finishUC:        finishUC,
		addPositionUC:   addPositionUC,
		listPositionsUC: listPositionsUC,
		metrics:         metrics,
		logger:          logger,
	}
}

func (s *Server) CreateTrip(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	if req.GetStartPoint() == nil || req.GetEndPoint() == nil {
		return nil, status.Error(codes.InvalidArgument, "start_point and end_point are required")
	}

	created, err := s.createUC.Execute(ctx, createuc.Input{
		UserID:     req.GetUserId(),
		DriverID:   req.GetDriverId(),
		StartPoint: fromProtoCoordinates(req.GetStartPoint()),
		EndPoint:   fromProtoCoordinates(req.GetEndPoint()),
		Price:      req.GetPrice(),
	})
	if err != nil {
		return nil, s.mapAndLogError(ctx, "create trip", err)
	}

	if s.metrics != nil {
		s.metrics.TripCreated(ctx)
	}

	return toProtoTrip(created), nil
}

func (s *Server) GetTrip(ctx context.Context, req *tripv1.GetTripRequest) (*tripv1.Trip, error) {
	found, err := s.getUC.Execute(ctx, req.GetTripId())
	if err != nil {
		return nil, s.mapAndLogError(ctx, "get trip", err)
	}

	return toProtoTrip(found), nil
}

func (s *Server) FinishTrip(ctx context.Context, req *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	completed, err := s.finishUC.Execute(ctx, req.GetTripId())
	if err != nil {
		return nil, s.mapAndLogError(ctx, "finish trip", err)
	}

	if s.metrics != nil {
		s.metrics.TripCompleted(ctx)
	}

	return toProtoTrip(completed), nil
}

func (s *Server) AddPosition(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	if req.GetCoordinates() == nil || req.GetRecordedAt() == nil {
		return nil, status.Error(codes.InvalidArgument, "coordinates and recorded_at are required")
	}
	if err := req.GetRecordedAt().CheckValid(); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid recorded_at: "+err.Error())
	}

	pos, err := s.addPositionUC.Execute(ctx, addposuc.Input{
		TripID:      req.GetTripId(),
		Coordinates: fromProtoCoordinates(req.GetCoordinates()),
		RecordedAt:  fromProtoTimestamp(req.GetRecordedAt()),
	})
	if err != nil {
		return nil, s.mapAndLogError(ctx, "add position", err)
	}

	if s.metrics != nil {
		s.metrics.PositionSaved(ctx)
	}

	return toProtoPosition(pos), nil
}

func (s *Server) ListPositions(ctx context.Context, req *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	positions, err := s.listPositionsUC.Execute(ctx, req.GetTripId())
	if err != nil {
		return nil, s.mapAndLogError(ctx, "list positions", err)
	}

	protoPositions := make([]*tripv1.Position, 0, len(positions))
	for _, p := range positions {
		protoPositions = append(protoPositions, toProtoPosition(p))
	}

	return &tripv1.ListPositionsResponse{
		Positions: protoPositions,
	}, nil
}

func (s *Server) mapAndLogError(ctx context.Context, op string, err error) error {
	grpcErr := toGRPCError(err)
	if status.Code(grpcErr) == codes.Internal && s.logger != nil {
		s.logger.ErrorContext(ctx, "grpc "+op+" internal error", slog.Any("error", err))
	}
	return grpcErr
}
