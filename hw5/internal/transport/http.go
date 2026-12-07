package transport

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	httpSwagger "github.com/swaggo/http-swagger"

	"hw5/docs/api"
	"hw5/internal/model"
	"hw5/internal/service"
	"hw5/internal/transport/openapi"
)

var errInvalidRequest = errors.New("invalid request")

func (h *Server) Routes(logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}

	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(requestIDHeader)
	router.Use(loggingMiddleware(logger))
	router.Use(recoveryMiddleware(logger))

	writeError := func(w http.ResponseWriter, r *http.Request, err error) {
		writeAPIError(w, r, logger, err)
	}
	requestError := func(w http.ResponseWriter, r *http.Request, _ error) {
		writeError(w, r, errInvalidRequest)
	}
	strictHandler := openapi.NewStrictHandlerWithOptions(h, nil, openapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  requestError,
		ResponseErrorHandlerFunc: writeError,
	})
	openapi.HandlerWithOptions(strictHandler, openapi.ChiServerOptions{
		BaseRouter:       router,
		ErrorHandlerFunc: requestError,
	})

	router.Get("/swagger", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/swagger/index.html", http.StatusTemporaryRedirect)
	})
	router.Get("/swagger/openapi.yaml", swaggerSpec)
	router.Get("/swagger/doc.json", http.NotFound)
	router.Get("/swagger/*", httpSwagger.Handler(
		httpSwagger.URL("/swagger/openapi.yaml"),
		httpSwagger.DocExpansion("list"),
	))

	return router
}

func swaggerSpec(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	_, _ = w.Write(api.OpenAPI())
}

func requestIDHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(middleware.RequestIDHeader, middleware.GetReqID(r.Context()))
		next.ServeHTTP(w, r)
	})
}

func writeAPIError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	response := openapi.Error{Error: "unexpected internal error", Code: "INTERNAL_ERROR"}
	status := http.StatusInternalServerError

	switch {
	case errors.Is(err, errInvalidRequest):
		status = http.StatusBadRequest
		response = openapi.Error{Error: errInvalidRequest.Error(), Code: "INVALID_REQUEST"}
	case errors.Is(err, service.ErrInvalidOrder):
		status = http.StatusBadRequest
		response = openapi.Error{Error: err.Error(), Code: "INVALID_REQUEST"}
	case errors.Is(err, model.ErrNotFound):
		status = http.StatusNotFound
		response = openapi.Error{Error: "order not found", Code: "ORDER_NOT_FOUND"}
	case errors.Is(err, service.ErrInvalidStatusTransition):
		status = http.StatusConflict
		response = openapi.Error{Error: "status transition is not allowed", Code: "INVALID_STATUS_TRANSITION"}
	default:
		logger.ErrorContext(r.Context(), "http request failed",
			"error", err, "request_id", middleware.GetReqID(r.Context()))
	}
	writeJSON(w, status, response)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

type responseRecorder struct {
	http.ResponseWriter
	status int
}

func (w *responseRecorder) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *responseRecorder) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func loggingMiddleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			started := time.Now()
			recorder := &responseRecorder{ResponseWriter: w}
			next.ServeHTTP(recorder, r)
			logger.Info("http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", recorder.status,
				"duration", time.Since(started),
				"request_id", middleware.GetReqID(r.Context()),
			)
		})
	}
}

func recoveryMiddleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if recovered := recover(); recovered != nil {
					logger.Error("panic recovered",
						"panic", recovered,
						"request_id", middleware.GetReqID(r.Context()),
					)
					writeJSON(w, http.StatusInternalServerError, openapi.Error{
						Error: "unexpected internal error",
						Code:  "INTERNAL_ERROR",
					})
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
