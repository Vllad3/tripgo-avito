package middleware

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/Vllad3/tripgo-avito/internal/http/domainerror"
)

func ValidateRequest(spec *openapi3.T, log *slog.Logger) (func(http.Handler) http.Handler, error) {
	spec.Servers = nil
	openapi3.SchemaErrorDetailsDisabled = true

	router, err := gorillamux.NewRouter(spec)
	if err != nil {
		return nil, fmt.Errorf("build openapi router: %w", err)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			route, pathParams, err := router.FindRoute(r)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}

			input := &openapi3filter.RequestValidationInput{
				Request:    r,
				PathParams: pathParams,
				Route:      route,
			}
			if err := openapi3filter.ValidateRequest(r.Context(), input); err != nil {
				status, body := domainerror.InvalidRequest(err.Error())
				if writeErr := domainerror.Write(w, r, status, body); writeErr != nil {
					log.ErrorContext(r.Context(), "failed to encode validation error response", slog.Any("error", writeErr))
				}
				return
			}

			next.ServeHTTP(w, r)
		})
	}, nil
}
