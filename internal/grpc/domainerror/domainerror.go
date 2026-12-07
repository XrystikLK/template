package domainerror

import (
	"context"
	"errors"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
	otelCodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
)

func FromError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}

	var valErr *domainTrip.ValidationError
	if errors.As(err, &valErr) {
		return status.Error(codes.InvalidArgument, valErr.Error())
	}

	if errors.Is(err, domainTrip.ErrTripNotFound) {
		return status.Error(codes.NotFound, err.Error())
	}

	if errors.Is(err, domainTrip.ErrTripCompleted) {
		return status.Error(codes.FailedPrecondition, err.Error())
	}

	if errors.Is(err, domainTrip.ErrDriverBusy) {
		return status.Error(codes.AlreadyExists, err.Error())
	}

	span := trace.SpanFromContext(ctx)
	if span != nil && span.IsRecording() {
		span.RecordError(err)
		span.SetAttributes(attribute.String("error.type", "internal_error"))
		span.SetStatus(otelCodes.Error, "internal error")
	}

	slog.ErrorContext(ctx, "internal gRPC error", "error", err.Error())
	return status.Error(codes.Internal, "internal server error")
}
