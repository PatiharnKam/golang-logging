package logging

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEchoMiddleware_LogsRequestAndResponse(t *testing.T) {
	buf := installCaptureLogger(t)

	e := echo.New()
	e.Use(EchoMiddleware())
	e.POST("/orders", func(c echo.Context) error {
		body, _ := io.ReadAll(c.Request().Body)
		return c.JSON(http.StatusCreated, map[string]int{"got": len(body)})
	})

	req := httptest.NewRequest(http.MethodPost, "/orders?ref=mobile",
		strings.NewReader(`{"user_id":"u1","amount":500}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer secret")

	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)
	assert.NotEmpty(t, w.Header().Get(CorrelationIDHeader))

	lines := decodeLines(t, buf.Bytes())
	require.Len(t, lines, 2)

	reqLog, respLog := lines[0], lines[1]
	assert.Equal(t, "http_request", reqLog["msg"])
	assert.Equal(t, "POST", reqLog["method"])
	assert.Equal(t, "/orders", reqLog["path"])

	hdrs := reqLog["headers"].(map[string]any)
	assert.Equal(t, "[REDACTED]", hdrs["Authorization"])

	assert.Equal(t, "http_response", respLog["msg"])
	assert.Equal(t, float64(201), respLog["status"])
	assert.Equal(t, reqLog["X-Correlation-ID"], respLog["X-Correlation-ID"])
}

func TestEchoMiddleware_PreservesIncomingCorrelationID(t *testing.T) {
	buf := installCaptureLogger(t)

	e := echo.New()
	e.Use(EchoMiddleware())
	e.GET("/", func(c echo.Context) error {
		return c.String(http.StatusOK, "ok")
	})

	const incoming = "trace-from-client-002"
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(CorrelationIDHeader, incoming)

	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)

	assert.Equal(t, incoming, w.Header().Get(CorrelationIDHeader))
	for _, l := range decodeLines(t, buf.Bytes()) {
		assert.Equal(t, incoming, l["X-Correlation-ID"])
	}
}

func TestEchoMiddleware_HandlerCanUseLoggerFromContext(t *testing.T) {
	buf := installCaptureLogger(t)

	e := echo.New()
	e.Use(EchoMiddleware())
	e.GET("/work", func(c echo.Context) error {
		log := FromContext(c.Request().Context())
		log.Info("doing work", "step", 1)
		return c.String(http.StatusOK, "done")
	})

	req := httptest.NewRequest(http.MethodGet, "/work", nil)
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)

	lines := decodeLines(t, buf.Bytes())
	require.Len(t, lines, 3)

	business := lines[1]
	assert.Equal(t, "doing work", business["msg"])
	assert.Equal(t, lines[0]["X-Correlation-ID"], business["X-Correlation-ID"])
}

func TestEchoMiddleware_ResponseLevelByStatus(t *testing.T) {
	cases := []struct {
		status int
		level  string
	}{
		{200, "INFO"},
		{404, "WARN"},
		{503, "ERROR"},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			buf := installCaptureLogger(t)

			e := echo.New()
			e.Use(EchoMiddleware())
			e.GET("/", func(c echo.Context) error {
				return c.NoContent(tc.status)
			})

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			w := httptest.NewRecorder()
			e.ServeHTTP(w, req)

			lines := decodeLines(t, buf.Bytes())
			respLog := lines[len(lines)-1]
			assert.Equal(t, tc.level, respLog["level"])
		})
	}
}
