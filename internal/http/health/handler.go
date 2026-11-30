package health

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	api "github.com/Vllad3/tripgo-avito/internal/generated"
	"github.com/Vllad3/tripgo-avito/internal/http/response"
)

type Handler struct {
	db      pinger
	timeout time.Duration
	log     *slog.Logger
}

func New(db pinger, timeout time.Duration, log *slog.Logger) *Handler {
	return &Handler{db: db, timeout: timeout, log: log}
}

func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	if err := response.JSON(w, http.StatusOK, api.HealthResponse{Status: api.Ok}); err != nil {
		h.log.ErrorContext(r.Context(), "failed to encode health response", slog.Any("error", err))
	}
}

func (h *Handler) Ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	if err := h.db.Ping(ctx); err != nil {
		if writeErr := response.JSON(w, http.StatusServiceUnavailable, api.HealthResponse{Status: api.Unavailable}); writeErr != nil {
			h.log.ErrorContext(r.Context(), "failed to encode ready response", slog.Any("error", writeErr))
		}
		return
	}

	if err := response.JSON(w, http.StatusOK, api.HealthResponse{Status: api.Ok}); err != nil {
		h.log.ErrorContext(r.Context(), "failed to encode ready response", slog.Any("error", err))
	}
}
