package domainerror_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domainTrip "github.com/XrystikLK/template/internal/domain/trip"
	"github.com/XrystikLK/template/internal/grpc/domainerror"
)

func TestFromError(t *testing.T) {
	tests := []struct {
		name         string
		err          error
		expectedCode codes.Code
		hideDetails  bool
	}{
		{
			name:         "nil error",
			err:          nil,
			expectedCode: codes.OK,
		},
		{
			name:         "validation error",
			err:          &domainTrip.ValidationError{Field: "price", Message: "must be >= 0"},
			expectedCode: codes.InvalidArgument,
		},
		{
			name:         "trip not found",
			err:          domainTrip.ErrTripNotFound,
			expectedCode: codes.NotFound,
		},
		{
			name:         "trip completed",
			err:          domainTrip.ErrTripCompleted,
			expectedCode: codes.FailedPrecondition,
		},
		{
			name:         "driver busy",
			err:          domainTrip.ErrDriverBusy,
			expectedCode: codes.AlreadyExists,
		},
		{
			name:         "unknown internal error hides details",
			err:          errors.New("pq: secret sql details"),
			expectedCode: codes.Internal,
			hideDetails:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			grpcErr := domainerror.FromError(context.Background(), tc.err)
			if tc.err == nil {
				require.NoError(t, grpcErr)
				return
			}
			st, ok := status.FromError(grpcErr)
			require.True(t, ok)
			require.Equal(t, tc.expectedCode, st.Code())
			if tc.hideDetails {
				require.NotContains(t, st.Message(), "secret sql")
			}
		})
	}
}
