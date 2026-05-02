package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// installCaptureLogger swaps the package-level baseLogger for one that
// writes into the returned buffer, and registers a cleanup hook that
// restores the original at test end. Tests in this package share state
// because baseLogger is a package var; t.Cleanup keeps that scoped.
func installCaptureLogger(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	original := baseLogger
	baseLogger = slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}))
	t.Cleanup(func() { baseLogger = original })
	return &buf
}

func decodeLines(t *testing.T, b []byte) []map[string]any {
	t.Helper()
	out := []map[string]any{}
	for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var m map[string]any
		require.NoError(t, json.Unmarshal(line, &m), "line: %s", line)
		out = append(out, m)
	}
	return out
}

func TestFromContext_FallbackWhenAbsent(t *testing.T) {
	buf := installCaptureLogger(t)

	got := FromContext(context.Background())
	require.NotNil(t, got, "fallback logger must never be nil")
	got.Info("fallback ok")

	lines := decodeLines(t, buf.Bytes())
	require.Len(t, lines, 1)
	assert.Equal(t, "fallback ok", lines[0]["msg"])
}

func TestFromContext_ReturnsInjectedLogger(t *testing.T) {
	buf := installCaptureLogger(t)

	scoped := baseLogger.With("user_id", "u1")
	ctx := withLogger(context.Background(), scoped)

	got := FromContext(ctx)
	got.Info("hello")

	lines := decodeLines(t, buf.Bytes())
	require.Len(t, lines, 1)
	assert.Equal(t, "u1", lines[0]["user_id"],
		"FromContext must return the logger we injected, complete with its scoped fields")
}

func TestResolveCorrelationID_PrefersInbound(t *testing.T) {
	h := http.Header{}
	h.Set(CorrelationIDHeader, "abc-1234")
	assert.Equal(t, "abc-1234", resolveCorrelationID(h))
}

func TestResolveCorrelationID_GeneratesWhenAbsent(t *testing.T) {
	id := resolveCorrelationID(http.Header{})
	assert.Len(t, id, 36, "generated ID must be a UUID v4 (36 chars including dashes)")
}

func TestResolveCorrelationID_TreatsBlankAsAbsent(t *testing.T) {
	h := http.Header{}
	h.Set(CorrelationIDHeader, "   ") // whitespace-only
	id := resolveCorrelationID(h)
	assert.Len(t, id, 36, "whitespace-only header should be treated as missing")
}

func TestMaskHeaders_RedactsSensitiveValues(t *testing.T) {
	h := http.Header{}
	h.Set("Authorization", "Bearer secret-token")
	h.Set("Cookie", "session=xyz")
	h.Set("Content-Type", "application/json")
	h.Add("X-Forwarded-For", "1.1.1.1")
	h.Add("X-Forwarded-For", "2.2.2.2")

	out := maskHeaders(h)

	assert.Equal(t, "[REDACTED]", out["Authorization"])
	assert.Equal(t, "[REDACTED]", out["Cookie"])
	assert.Equal(t, "application/json", out["Content-Type"])
	assert.Equal(t, "1.1.1.1,2.2.2.2", out["X-Forwarded-For"],
		"multi-value headers should be joined with comma")
}

func TestMaskHeaders_DoesNotMutateOriginal(t *testing.T) {
	h := http.Header{}
	h.Set("Authorization", "Bearer secret")
	_ = maskHeaders(h)
	assert.Equal(t, "Bearer secret", h.Get("Authorization"),
		"masking must not mutate the original header so the handler still sees the real value")
}
