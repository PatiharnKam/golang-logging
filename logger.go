// Package logging provides drop-in HTTP logging middleware for Gin and
// Echo. Everything is preconfigured with defaults — there is no
// constructor, no options struct, and no logger to wire up. Mount the
// middleware once and pull a request-scoped logger from the request's
// context inside any handler.
//
//	r := gin.New()
//	r.Use(logging.Middleware())
//
//	r.GET("/work", func(c *gin.Context) {
//	    log := logging.FromContext(c.Request.Context())
//	    log.Info("doing work", "step", 1) // includes correlation_id
//	})
package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/google/uuid"
)

// CorrelationIDHeader is the request/response header used to propagate
// the trace ID across services. Inbound values are honored; missing
// values are generated.
const CorrelationIDHeader = "X-Correlation-ID"

// baseLogger is the package-level logger used by the middleware. It
// emits JSON to stdout at INFO level — the shape that AWS CloudWatch,
// Vercel, Datadog, etc. parse natively. We build it once at init() so
// callers never see a "logger not initialized" failure mode.
var baseLogger = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
	Level: slog.LevelInfo,
}))

// ctxKey is unexported so external packages cannot accidentally collide
// when storing values in a context.Context.
type ctxKey int

const loggerKey ctxKey = iota

// FromContext returns the request-scoped *slog.Logger placed into ctx
// by the middleware. When called outside a request (or with a context
// that has no logger) it returns the package's base logger so handlers
// never have to nil-check.
func FromContext(ctx context.Context) *slog.Logger {
	if ctx == nil {
		return baseLogger
	}
	if l, ok := ctx.Value(loggerKey).(*slog.Logger); ok && l != nil {
		return l
	}
	return baseLogger
}

// withLogger returns a new context that carries log. Used internally by
// the middleware; not exported because there is no public construction
// path that produces a logger worth injecting on the user's behalf.
func withLogger(ctx context.Context, log *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey, log)
}

// resolveCorrelationID returns the inbound correlation ID if present,
// otherwise a freshly generated UUID v4. Pulled out of the middleware
// so both the Gin and Echo adapters share the exact same rule.
func resolveCorrelationID(h http.Header) string {
	if id := strings.TrimSpace(h.Get(CorrelationIDHeader)); id != "" {
		return id
	}
	return uuid.NewString()
}

// sensitiveHeaders is the set of header names whose values are replaced
// with [REDACTED] before being logged. Match is case-insensitive via
// http.CanonicalHeaderKey. Kept short on purpose — the goal is to stop
// the most obvious credential leaks, not to be a full DLP solution.
var sensitiveHeaders = map[string]struct{}{
	http.CanonicalHeaderKey("Authorization"):       {},
	http.CanonicalHeaderKey("Proxy-Authorization"): {},
	http.CanonicalHeaderKey("Cookie"):              {},
	http.CanonicalHeaderKey("Set-Cookie"):          {},
	http.CanonicalHeaderKey("X-Api-Key"):           {},
}

// maskHeaders returns a flattened, log-safe view of h. Multi-valued
// headers are joined with "," (the HTTP convention for log lines).
// Sensitive header values are replaced with "[REDACTED]" without
// mutating the original map, so the downstream handler still sees the
// real values.
func maskHeaders(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for name, values := range h {
		canon := http.CanonicalHeaderKey(name)
		if _, ok := sensitiveHeaders[canon]; ok {
			out[canon] = "[REDACTED]"
			continue
		}
		out[canon] = strings.Join(values, ",")
	}
	return out
}

// parseBody returns the body as a json.RawMessage so slog renders JSON
// bodies as nested objects instead of escaped strings. Non-JSON content
// is wrapped as a JSON string; empty input returns nil.
func parseBody(b []byte) json.RawMessage {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return nil
	}
	if json.Valid(b) {
		return json.RawMessage(b)
	}
	// fallback: wrap เป็น JSON string
	quoted, _ := json.Marshal(string(b))
	return json.RawMessage(quoted)
}
