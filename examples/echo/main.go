// Run with: go run ./examples/echo
//
// Then:
//
//	curl -v -X POST http://localhost:8080/orders \
//	     -H "Content-Type: application/json" \
//	     -d '{"user_id":"u123","amount":500}'
package main

import (
	"net/http"

	"github.com/labstack/echo/v4"

	logging "github.com/PatiharnKam/PatiharnKam-logging"
)

func main() {
	e := echo.New()
	e.HideBanner = true
	e.Use(logging.EchoMiddleware())

	e.POST("/orders", func(c echo.Context) error {
		log := logging.FromContext(c.Request().Context())
		log.Info("creating order")

		return c.JSON(http.StatusCreated, map[string]string{
			"order_id": "ord_456",
			"status":   "created",
		})
	})

	_ = e.Start(":8080")
}
