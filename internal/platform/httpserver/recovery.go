package httpserver

import (
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Recoverer retains Chi's native writer capabilities and produces the same JSON
// failure as other handlers. A partially written response must be aborted.
func Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writer := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		defer func() {
			if cause := recover(); cause != nil {
				if cause == http.ErrAbortHandler {
					panic(cause)
				}
				slog.ErrorContext(r.Context(), "unhandled HTTP error", "error", cause, "stack", string(debug.Stack()))
				if writer.Status() != 0 {
					panic(http.ErrAbortHandler)
				}
				httpresponse.Error(writer, http.StatusInternalServerError, httpresponse.ServerError, "Internal server error")
			}
		}()
		next.ServeHTTP(writer, r)
	})
}
