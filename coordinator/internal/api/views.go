package api

import (
	"coordinator/internal/app"
	"coordinator/internal/domain"
	"coordinator/internal/utility"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// LoadViewsRouter loads saved video table views
func LoadViewsRouter(router gin.IRouter, app *app.App) {
	auth := router.Group("", bearerAuthMiddleware(app))
	manage := router.Group("", bearerAuthMiddleware(app, domain.UserRoleOperator, domain.UserRoleAdministrator))

	// List saved views
	auth.GET("", func(c *gin.Context) {
		views, err := app.View.GetViews(c.Request.Context())
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, views)
	})

	// Create a saved view
	manage.POST("", func(c *gin.Context) {
		var payload struct {
			Name    string             `json:"name" form:"name" binding:"required,min=1,max=80"`
			Filters domain.ViewFilters `json:"filters" form:"filters" binding:"required"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			utility.SendBindingError(c, err)
			return
		}

		view, err := app.View.CreateView(c.Request.Context(), domain.SavedView{
			Name:    payload.Name,
			Filters: payload.Filters,
		})
		if err != nil {
			utility.SendError(c, err)
			return
		}

		slog.Info("Saved view created", "viewID", view.ID, "name", view.Name)
		c.JSON(http.StatusCreated, view)
	})

	// Delete a saved view
	manage.DELETE("/:viewId", func(c *gin.Context) {
		viewID, err := strconv.Atoi(c.Param("viewId"))
		if err != nil {
			utility.SendError(c, utility.NewValidationError("validation failed due to viewId not being a valid integer"))
			return
		}

		if err := app.View.DeleteView(c.Request.Context(), viewID); err != nil {
			utility.SendError(c, err)
			return
		}

		slog.Info("Saved view deleted", "viewID", viewID)
		c.Status(http.StatusNoContent)
	})
}
