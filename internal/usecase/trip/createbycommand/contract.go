//go:generate mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package createbycommand

import (
	"context"

	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

type (
	tripRepository interface {
		LockCommand(ctx context.Context, commandID string) error
		IsCommandProcessed(ctx context.Context, commandID string) (bool, error)
		SaveTrip(ctx context.Context, trip *model.Trip) error
		SaveStatusHistory(ctx context.Context, tripID string, fromStatus *string, toStatus string) error
		SaveProcessedCommand(ctx context.Context, commandID, tripID string) (bool, error)
	}

	txManager interface {
		Do(ctx context.Context, fn func(ctx context.Context) error) error
	}
)
