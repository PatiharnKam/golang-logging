package logging

import (
	"bytes"
	"io"
	"time"

	"github.com/gin-gonic/gin"
)

// ginResponseCapture tees the response body into a buffer so the
// middleware can include it in the response log. The original
// gin.ResponseWriter is embedded so all the methods we don't override
// (Status, Header, Hijack, Flush, etc.) keep working unchanged.
type ginResponseCapture struct {
	gin.ResponseWriter
	buf bytes.Buffer
}

func (g *ginResponseCapture) Write(b []byte) (int, error) {
	g.buf.Write(b)
	return g.ResponseWriter.Write(b)
}

// Middleware returns a Gin handler that logs every inbound request and
// outbound response, threads a correlation ID through context, and
// stashes a request-scoped logger that downstream handlers can pull out
// with FromContext.
//
// Two log lines are emitted per request:
//
//	http_request   — method, path, query, headers (masked), body
//	http_response  — status, duration_ms, headers, body
//
// The response level mirrors the status: 5xx → ERROR, 4xx → WARN,
// otherwise INFO. Both lines share the same correlation_id.
func Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 1. Correlation ID — honor inbound header, otherwise generate.
		id := resolveCorrelationID(c.Request.Header)
		c.Header(CorrelationIDHeader, id)

		// 2. Build the request-scoped logger and put it on the request
		//    context. Handlers down the chain pull it out via
		//    FromContext, so every business log line carries the same
		//    correlation_id automatically.
		reqLog := baseLogger.With(CorrelationIDHeader, id)
		c.Request = c.Request.WithContext(withLogger(c.Request.Context(), reqLog))

		// 3. Capture the request body. We must read it fully and put a
		//    fresh reader back on c.Request.Body so the handler still
		//    receives the exact bytes the client sent.
		var reqBody []byte
		if c.Request.Body != nil {
			reqBody, _ = io.ReadAll(c.Request.Body)
			_ = c.Request.Body.Close()
			c.Request.Body = io.NopCloser(bytes.NewReader(reqBody))
		}
		attrsRequest := []any{
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"remote_addr", c.ClientIP(),
			"headers", maskHeaders(c.Request.Header),
		}
		query := c.Request.URL.RawQuery
		if query != "" {
			attrsRequest = append(attrsRequest, "query", query)
		}
		if body := parseBody(reqBody); body != nil {
			attrsRequest = append(attrsRequest, "body", body)
		}

		reqLog.InfoContext(c.Request.Context(), "http_request", attrsRequest...)

		// 4. Wrap the writer so we can capture the response body.
		capture := &ginResponseCapture{ResponseWriter: c.Writer}
		c.Writer = capture

		started := time.Now()
		c.Next()
		duration := time.Since(started)

		// 5. Emit the response log at the level appropriate to the
		//    status code, so dashboards can filter by severity.
		status := c.Writer.Status()
		attrsResponse := []any{
			"status", status,
			"duration_ms", duration.Milliseconds(),
			"headers", maskHeaders(c.Writer.Header()),
		}
		if body := parseBody(capture.buf.Bytes()); body != nil {
			attrsResponse = append(attrsResponse, "body", body)
		}
		ctx := c.Request.Context()
		switch {
		case status >= 500:
			reqLog.ErrorContext(ctx, "http_response", attrsResponse...)
		case status >= 400:
			reqLog.WarnContext(ctx, "http_response", attrsResponse...)
		default:
			reqLog.InfoContext(ctx, "http_response", attrsResponse...)
		}
	}
}
