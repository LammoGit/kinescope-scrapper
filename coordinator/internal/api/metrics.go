package api

import (
	"coordinator/internal/app"
	"coordinator/internal/utility"
	"net/http"

	"github.com/gin-gonic/gin"
)

// LoadMetricsRouter loads snapshot endpoints for worker and job telemetry
func LoadMetricsRouter(router gin.IRouter, app *app.App) {
	auth := router.Group("", bearerAuthMiddleware(app))

	// Every worker's latest metrics
	auth.GET("/workers", func(c *gin.Context) {
		metrics, err := app.Telemetry.GetWorkersMetrics(c.Request.Context())
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, metrics)
	})

	// Every job's latest metrics
	auth.GET("/jobs", func(c *gin.Context) {
		metrics, err := app.Telemetry.GetJobsMetrics(c.Request.Context())
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, metrics)
	})
}
