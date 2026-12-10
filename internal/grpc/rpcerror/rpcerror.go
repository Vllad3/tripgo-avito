package rpcerror

import (
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

func FromError(err error) error {
	if err == nil {
		return nil
	}

	var validationErr *trip.ValidationError

	switch {
	case errors.As(err, &validationErr):
		return status.Error(codes.InvalidArgument, validationErr.Error())
	case errors.Is(err, trip.ErrTripNotFound):
		return status.Error(codes.NotFound, "trip not found")
	case errors.Is(err, trip.ErrTripCompleted):
		return status.Error(codes.FailedPrecondition, "trip is already completed")
	case errors.Is(err, trip.ErrDriverBusy):
		return status.Error(codes.AlreadyExists, "driver already has an active trip")
	default:
		return status.Error(codes.Internal, "internal error")
	}
}
