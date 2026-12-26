package tripcommands

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/segmentio/kafka-go"

	"github.com/Hil-sys/TripGo-autumn/internal/model"
	"github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/createbycommand"
)

const (
	resultOK        = "ok"
	resultDuplicate = "duplicate"
	resultDLQ       = "dlq"
)

type (
	createUsecase interface {
		Execute(ctx context.Context, input createbycommand.Input) (model.Trip, bool, error)
	}

	dlqWriter interface {
		SendToDLQ(ctx context.Context, orig kafka.Message, reason, errText string) error
	}

	metricsRecorder interface {
		CommandConsumed(ctx context.Context, result string)
	}
)

type rawCoordinates struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

type rawCreateTripCommand struct {
	CommandID  *uuid.UUID      `json:"command_id"`
	UserID     *uuid.UUID      `json:"user_id"`
	DriverID   *uuid.UUID      `json:"driver_id"`
	StartPoint *rawCoordinates `json:"start_point"`
	EndPoint   *rawCoordinates `json:"end_point"`
	Price      *int64          `json:"price"`
	IssuedAt   *time.Time      `json:"issued_at"`
}

func (c *rawCreateTripCommand) validate() error {
	if c.CommandID == nil || *c.CommandID == uuid.Nil {
		return fmt.Errorf("command_id is required")
	}
	if c.UserID == nil || *c.UserID == uuid.Nil {
		return fmt.Errorf("user_id is required")
	}
	if c.DriverID == nil || *c.DriverID == uuid.Nil {
		return fmt.Errorf("driver_id is required")
	}
	if c.StartPoint == nil || c.StartPoint.Latitude == nil || c.StartPoint.Longitude == nil {
		return fmt.Errorf("start_point coordinates are required")
	}
	if c.EndPoint == nil || c.EndPoint.Latitude == nil || c.EndPoint.Longitude == nil {
		return fmt.Errorf("end_point coordinates are required")
	}
	if c.Price == nil {
		return fmt.Errorf("price is required")
	}
	if c.IssuedAt == nil || c.IssuedAt.IsZero() {
		return fmt.Errorf("issued_at is required")
	}
	return nil
}

type Handler struct {
	uc      createUsecase
	dlq     dlqWriter
	metrics metricsRecorder
	logger  *slog.Logger
}

func NewHandler(uc createUsecase, dlq dlqWriter, metrics metricsRecorder, logger *slog.Logger) *Handler {
	return &Handler{
		uc:      uc,
		dlq:     dlq,
		metrics: metrics,
		logger:  logger,
	}
}

func (h *Handler) Handle(ctx context.Context, msg kafka.Message) error {
	var cmd rawCreateTripCommand
	if err := json.Unmarshal(msg.Value, &cmd); err != nil {
		return h.sendDLQ(ctx, msg, "invalid_json", err)
	}

	if err := cmd.validate(); err != nil {
		return h.sendDLQ(ctx, msg, "validation_failed", err)
	}

	_, created, err := h.uc.Execute(ctx, createbycommand.Input{
		CommandID: cmd.CommandID.String(),
		UserID:    cmd.UserID.String(),
		DriverID:  cmd.DriverID.String(),
		StartPoint: model.Point{
			Latitude:  *cmd.StartPoint.Latitude,
			Longitude: *cmd.StartPoint.Longitude,
		},
		EndPoint: model.Point{
			Latitude:  *cmd.EndPoint.Latitude,
			Longitude: *cmd.EndPoint.Longitude,
		},
		Price: *cmd.Price,
	})
	if err != nil {
		return h.sendDLQ(ctx, msg, "execution_failed", err)
	}

	if !created {
		h.recordConsumed(ctx, resultDuplicate)
		return nil
	}

	h.recordConsumed(ctx, resultOK)
	return nil
}

func (h *Handler) sendDLQ(ctx context.Context, msg kafka.Message, reason string, err error) error {
	if h.logger != nil {
		h.logger.ErrorContext(ctx, "sending failed command to dlq",
			slog.String("reason", reason),
			slog.String("topic", msg.Topic),
			slog.Int("partition", msg.Partition),
			slog.Int64("offset", msg.Offset),
			slog.Any("error", err),
		)
	}

	if h.dlq != nil {
		if dlqErr := h.dlq.SendToDLQ(ctx, msg, reason, err.Error()); dlqErr != nil {
			return dlqErr
		}
	}

	h.recordConsumed(ctx, resultDLQ)
	return nil
}

func (h *Handler) recordConsumed(ctx context.Context, result string) {
	if h.metrics != nil {
		h.metrics.CommandConsumed(ctx, result)
	}
}
