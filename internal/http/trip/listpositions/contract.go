//go:generate mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package listpositions

import (
	"context"

	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

type usecaseInterface interface {
	Execute(ctx context.Context, tripID string) ([]model.TripPosition, error)
}
