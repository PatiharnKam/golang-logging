// Run with: go run ./examples/gin
//
// Then:
//
//	curl -v -X POST http://localhost:8080/orders \
//	     -H "Content-Type: application/json" \
//	     -H "Authorization: Bearer secret" \
//	     -d '{"user_id":"u123","amount":500}'
package main

import (
	"net/http"

	"github.com/gin-gonic/gin"

	logging "github.com/PatiharnKam/PatiharnKam-logging"
)

func main() {
	r := gin.New()
	r.Use(logging.Middleware())

	r.POST("/orders", func(c *gin.Context) {
		log := logging.FromContext(c.Request.Context())
		log.Info("creating order")

		c.JSON(http.StatusCreated, gin.H{
			"order_id": "ord_123",
			"status":   "created",
		})
	})

	_ = r.Run(":8080")
}
