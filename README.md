# PatiharnKam-logging

Drop-in HTTP logging middleware for Gin and Echo. JSON output, correlation
ID propagation, sensitive header masking — all preconfigured. No setup, no
options struct, no logger to wire up.

## Install

```bash
go get github.com/PatiharnKam/PatiharnKam-logging
```

Requires Go 1.25 or newer.

## Usage

### Gin

```go
import (
    "github.com/gin-gonic/gin"
    logging "github.com/PatiharnKam/PatiharnKam-logging"
)

func main() {
    r := gin.New()
    r.Use(logging.Middleware())

    r.GET("/work", func(c *gin.Context) {
        log := logging.FromContext(c.Request.Context())
        log.Info("doing work", "step", 1) // includes X-Correlation-ID automatically
        c.String(200, "done")
    })

    r.Run(":8080")
}
```

### Echo

```go
import (
    "github.com/labstack/echo/v4"
    logging "github.com/PatiharnKam/PatiharnKam-logging"
)

func main() {
    e := echo.New()
    e.Use(logging.EchoMiddleware())

    e.GET("/work", func(c echo.Context) error {
        log := logging.FromContext(c.Request().Context())
        log.Info("doing work", "step", 1)
        return c.String(200, "done")
    })

    e.Start(":8080")
}
```

## What you get

For every request the middleware emits two JSON log lines to stdout:

```json
{"time":"...","level":"INFO","msg":"http_request","X-Correlation-ID":"550e8400-...","method":"POST","path":"/orders","query":"ref=mobile","remote_addr":"203.0.113.5","headers":{"Authorization":"[REDACTED]","Content-Type":"application/json"},"body":"{\"user_id\":\"u123\"}"}
{"time":"...","level":"INFO","msg":"http_response","X-Correlation-ID":"550e8400-...","status":201,"duration_ms":64,"headers":{"Content-Type":"application/json"},"body":"{\"order_id\":\"o789\"}"}
```

Plus any business logs your handler emits via `FromContext` — all sharing
the same `X-Correlation-ID`.

## Behavior

- **Correlation ID** — read from the `X-Correlation-ID` header on inbound
  requests. If absent, a new UUID v4 is generated. Always echoed back in
  the response header so clients can include it in support tickets.
- **Header masking** — `Authorization`, `Proxy-Authorization`, `Cookie`,
  `Set-Cookie`, and `X-Api-Key` are replaced with `[REDACTED]` in logs.
  The original headers are not modified, so handlers still see real values.
- **Log levels** — response status drives the level:
  `5xx` → ERROR, `4xx` → WARN, otherwise INFO. Filter by level in your
  log aggregator to surface failures.
- **Output** — JSON to stdout. Container platforms (ECS, EKS, Vercel,
  Cloud Run) ingest stdout into their log systems automatically.

## API

| Symbol                          | Purpose                                                    |
| ------------------------------- | ---------------------------------------------------------- |
| `logging.Middleware()`          | Gin middleware constructor                                 |
| `logging.EchoMiddleware()`      | Echo middleware constructor                                |
| `logging.FromContext(ctx)`      | Pull the request-scoped `*slog.Logger` from a context      |
| `logging.CorrelationIDHeader`   | The header name used for trace IDs (`X-Correlation-ID`)    |

## Examples

- [`examples/gin`](examples/gin) — Gin server
- [`examples/echo`](examples/echo) — Echo server

## License

MIT
