package logging

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
)

// echoResponseWriter mirrors the technique used by Echo's official
// BodyDump middleware. We embed an io.Writer (handles Write, which
// routes through our buffer) and an http.ResponseWriter (handles
// everything else, including Flush and Hijack via NewResponseController).
// Replacing only Response.Writer with a bare struct would lose those
// optional interfaces and break SSE / WebSocket use cases.
type echoResponseWriter struct {
	io.Writer
	http.ResponseWriter
}

func (w *echoResponseWriter) WriteHeader(code int) { w.ResponseWriter.WriteHeader(code) }
func (w *echoResponseWriter) Write(b []byte) (int, error) {
	return w.Writer.Write(b)
}
func (w *echoResponseWriter) Flush() {
	if err := http.NewResponseController(w.ResponseWriter).Flush(); err != nil &&
		errors.Is(err, http.ErrNotSupported) {
		panic(errors.New("response writer flushing is not supported"))
	}
}
func (w *echoResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}
func (w *echoResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// EchoMiddleware is the Echo counterpart of Middleware. The behavior
// (correlation ID, masking, two log lines per request, level by status)
// is identical — only the framework adapter differs.
func EchoMiddleware() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			req := c.Request()

			id := resolveCorrelationID(req.Header)
			c.Response().Header().Set(CorrelationIDHeader, id)

			reqLog := baseLogger.With(CorrelationIDHeader, id)
			ctx := withLogger(req.Context(), reqLog)
			c.SetRequest(req.WithContext(ctx))
			req = c.Request()

			var reqBody []byte
			if req.Body != nil {
				reqBody, _ = io.ReadAll(req.Body)
				_ = req.Body.Close()
				req.Body = io.NopCloser(bytes.NewReader(reqBody))
			}

			attrsRequest := []any{
				"method", req.Method,
				"path", req.URL.Path,
				"remote_addr", c.RealIP(),
				"headers", maskHeaders(req.Header),
			}
			query := req.URL.RawQuery
			if query != "" {
				attrsRequest = append(attrsRequest, "query", query)
			}
			if body := parseBody(reqBody); body != nil {
				attrsRequest = append(attrsRequest, "body", body)
			}

			reqLog.InfoContext(ctx, "http_request", attrsRequest...)

			// Tee the response body into a buffer, then route writes
			// through that tee while preserving the original writer
			// for the optional interfaces.
			origResp := c.Response()
			var buf bytes.Buffer
			tee := io.MultiWriter(origResp.Writer, &buf)
			wrapped := &echoResponseWriter{
				Writer:         tee,
				ResponseWriter: origResp.Writer,
			}
			origResp.Writer = wrapped

			started := time.Now()
			err := next(c)
			duration := time.Since(started)

			// Restore so any framework cleanup writes go straight to
			// the network without further buffering.
			origResp.Writer = wrapped.ResponseWriter

			status := origResp.Status
			attrs := []any{
				"status", status,
				"duration_ms", duration.Milliseconds(),
				"headers", maskHeaders(origResp.Header()),
			}
			if body := parseBody(buf.Bytes()); body != nil {
				attrs = append(attrs, "body", body)
			}
			switch {
			case status >= 500:
				reqLog.ErrorContext(ctx, "http_response", attrs...)
			case status >= 400:
				reqLog.WarnContext(ctx, "http_response", attrs...)
			default:
				reqLog.InfoContext(ctx, "http_response", attrs...)
			}
			return err
		}
	}
}
