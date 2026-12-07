package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/go-faster/jx"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// ErrorHandler answers ogen's own failures (bad path, undecodable body,
// missing bearer) with the same Problem shape handlers produce.
func ErrorHandler(h *Handler) oas.ErrorHandler {
	return func(ctx context.Context, w http.ResponseWriter, _ *http.Request, err error) {
		p := h.NewError(ctx, err)
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(p.StatusCode)
		e := jx.GetEncoder()
		defer jx.PutEncoder(e)
		p.Response.Encode(e)
		_, _ = w.Write(e.Bytes()) //nolint:errcheck // client went away
	}
}

// RetryAfter adds the quota refresh interval to rate-limited API responses.
func RetryAfter(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(quotaResponse{WrapResponseWriter: middleware.NewWrapResponseWriter(w, r.ProtoMajor)}, r)
	})
}

type quotaResponse struct{ middleware.WrapResponseWriter }

func (w quotaResponse) WriteHeader(status int) {
	if status == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", strconv.FormatInt(int64(provider.QuotaFreshness/time.Second), 10))
	}

	w.WrapResponseWriter.WriteHeader(status)
}
