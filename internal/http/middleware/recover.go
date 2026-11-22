package middleware

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/Vllad3/tripgo-avito/internal/http/domainerror"
)

func Recover(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				rec := recover()
				if rec == nil {
					return
				}

				if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(rec)
				}

				log.ErrorContext(r.Context(), "panic recovered",
					slog.Any("panic", rec),
					slog.String("stack", string(debug.Stack())),
				)

				status, body := domainerror.Problem(fmt.Errorf("panic: %v", rec))
				if writeErr := domainerror.Write(w, r, status, body); writeErr != nil {
					log.ErrorContext(r.Context(), "failed to encode panic response", slog.Any("error", writeErr))
				}
			}()

			next.ServeHTTP(w, r)
		})
	}
}
