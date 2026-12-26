package trip

import (
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
)

func toGRPCError(err error) error {
	var valErr domain.ValidationError
	if errors.As(err, &valErr) {
		return status.Error(codes.InvalidArgument, valErr.Error())
	}

	switch {
	case errors.Is(err, domain.ErrTripNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, domain.ErrTripCompleted):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, domain.ErrDriverBusy):
		return status.Error(codes.AlreadyExists, err.Error())
	default:
		return status.Error(codes.Internal, "internal server error")
	}
}
