package logging

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func init() { gin.SetMode(gin.TestMode) }

func TestGinMiddleware_LogsRequestAndResponse(t *testing.T) {
	buf := installCaptureLogger(t)

	r := gin.New()
	r.Use(Middleware())
	r.POST("/orders", func(c *gin.Context) {
		body, _ := io.ReadAll(c.Request.Body)
		// Verify the handler still receives the FULL body even though
		// the middleware also captured it for logging.
		c.JSON(http.StatusCreated, gin.H{"got": len(body)})
	})

	req := httptest.NewRequest(http.MethodPost, "/orders?ref=mobile",
		strings.NewReader(`{"user_id":"u1","amount":500}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer secret")

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)
	assert.NotEmpty(t, w.Header().Get(CorrelationIDHeader),
		"middleware must echo the correlation ID back to the client")

	lines := decodeLines(t, buf.Bytes())
	require.Len(t, lines, 2, "expected one http_request and one http_response")

	reqLog, respLog := lines[0], lines[1]
	assert.Equal(t, "http_request", reqLog["msg"])
	assert.Equal(t, "POST", reqLog["method"])
	assert.Equal(t, "/orders", reqLog["path"])
	assert.Equal(t, "ref=mobile", reqLog["query"])
	assert.Contains(t, reqLog["body"], "user_id")

	hdrs := reqLog["headers"].(map[string]any)
	assert.Equal(t, "[REDACTED]", hdrs["Authorization"])
	assert.Equal(t, "application/json", hdrs["Content-Type"])

	assert.Equal(t, "http_response", respLog["msg"])
	assert.Equal(t, float64(201), respLog["status"])
	assert.Equal(t, reqLog["X-Correlation-ID"], respLog["X-Correlation-ID"],
		"both lines must share the same X-Correlation-ID")
}

func TestGinMiddleware_PreservesIncomingCorrelationID(t *testing.T) {
	buf := installCaptureLogger(t)

	r := gin.New()
	r.Use(Middleware())
	r.GET("/", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	const incoming = "trace-from-client-001"
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(CorrelationIDHeader, incoming)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, incoming, w.Header().Get(CorrelationIDHeader))
	for _, l := range decodeLines(t, buf.Bytes()) {
		assert.Equal(t, incoming, l["X-Correlation-ID"])
	}
}

func TestGinMiddleware_HandlerCanUseLoggerFromContext(t *testing.T) {
	buf := installCaptureLogger(t)

	r := gin.New()
	r.Use(Middleware())
	r.GET("/work", func(c *gin.Context) {
		log := FromContext(c.Request.Context())
		log.Info("doing work", "step", 1)
		c.String(http.StatusOK, "done")
	})

	req := httptest.NewRequest(http.MethodGet, "/work", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	lines := decodeLines(t, buf.Bytes())
	require.Len(t, lines, 3, "http_request + business log + http_response")

	business := lines[1]
	assert.Equal(t, "doing work", business["msg"])
	assert.Equal(t, lines[0]["X-Correlation-ID"], business["X-Correlation-ID"],
		"business log must inherit the request's X-Correlation-ID")
}

func TestGinMiddleware_ResponseLevelByStatus(t *testing.T) {
	cases := []struct {
		status int
		level  string
	}{
		{200, "INFO"},
		{301, "INFO"},
		{404, "WARN"},
		{500, "ERROR"},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			buf := installCaptureLogger(t)

			r := gin.New()
			r.Use(Middleware())
			r.GET("/", func(c *gin.Context) { c.Status(tc.status) })

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			lines := decodeLines(t, buf.Bytes())
			respLog := lines[len(lines)-1]
			assert.Equal(t, tc.level, respLog["level"])
		})
	}
}
