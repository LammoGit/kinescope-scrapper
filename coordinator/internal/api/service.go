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

var (
	ErrEmptyQueryParameter   = utility.NewValidationError("query parameter 'q' is required")
	ErrInvalidLimitParameter = utility.NewValidationError("query parameter 'limit' must be a positive integer")
	ErrInvalidOffsetParamter = utility.NewValidationError("query parameter 'offset' must be a non-negative integer")
	ErrInvalidVideoID        = utility.NewValidationError("validation failed due to video id not being a valid integer")
)

func LoadServiceRouter(router gin.IRouter, app *app.App) {
	manage := router.Group("", bearerAuthMiddleware(app, domain.UserRoleOperator, domain.UserRoleAdministrator))

	router.GET("/search", func(c *gin.Context) {
		var queries struct {
			Query  string `form:"q" binding:"required"`
			Limit  int    `form:"limit" binding:"required,gt=0"`
			Offset int    `form:"offset" binding:"omitempty,min=0"`
		}
		if err := c.ShouldBindQuery(&queries); err != nil {
			utility.SendBindingError(c, err)
			return
		}

		ctx := c.Request.Context()
		videos, err := app.Video.Search(ctx, queries.Query, queries.Limit, queries.Offset)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"items":    videos,
			"quantity": len(videos),
		})
	})

	router.GET("/recommended", func(c *gin.Context) {
		var queries struct {
			Limit  int `form:"limit" binding:"required,gt=0"`
			Offset int `form:"offset" binding:"omitempty,min=0"`
		}
		if err := c.ShouldBindQuery(&queries); err != nil {
			utility.SendBindingError(c, err)
			return
		}

		ctx := c.Request.Context()
		videos, err := app.Video.GetRecommended(ctx, queries.Limit, queries.Offset)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"items":    videos,
			"quantity": len(videos),
		})
	})

	router.GET("/video/:videoId", func(c *gin.Context) {
		videoID, err := strconv.Atoi(c.Param("videoId"))
		if err != nil {
			utility.SendError(c, ErrInvalidVideoID)
			return
		}

		ctx := c.Request.Context()
		video, streamURL, err := app.Video.GetVideoByID(ctx, videoID)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"video_id": video.ID,
			"url":      streamURL,
			"metadata": video.Metadata,
		})
	})

	// Redirect to the first-frame preview stored next to the video
	router.GET("/video/:videoId/thumbnail", func(c *gin.Context) {
		videoID, err := strconv.Atoi(c.Param("videoId"))
		if err != nil {
			utility.SendError(c, ErrInvalidVideoID)
			return
		}

		link, err := app.Video.ThumbnailLink(c.Request.Context(), videoID)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.Redirect(http.StatusTemporaryRedirect, link)
	})

	router.GET("/video/:videoId/recommended", func(c *gin.Context) {
		videoID, err := strconv.Atoi(c.Param("videoId"))
		if err != nil {
			utility.SendError(c, ErrInvalidVideoID)
			return
		}

		var queries struct {
			Limit  int `form:"limit" binding:"required,gt=0"`
			Offset int `form:"offset" binding:"omitempty,min=0"`
		}
		if err := c.ShouldBindQuery(&queries); err != nil {
			utility.SendBindingError(c, err)
			return
		}

		ctx := c.Request.Context()
		videos, err := app.Video.GetRecommendedForVideo(ctx, videoID, queries.Limit, queries.Offset)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"items":    videos,
			"quantity": len(videos),
		})
	})

	// Delete a video
	manage.DELETE("/video/:videoId", func(c *gin.Context) {
		videoID, err := strconv.Atoi(c.Param("videoId"))
		if err != nil {
			utility.SendError(c, ErrInvalidVideoID)
			return
		}

		if err := app.Video.DeleteVideo(c.Request.Context(), videoID); err != nil {
			utility.SendError(c, err)
			return
		}
		if err := app.Job.RemoveVideoItems(c.Request.Context(), []int{videoID}); err != nil {
			slog.Warn("Could not remove deleted video from download jobs", "videoID", videoID, "error", err)
		}

		slog.Info("Video deleted", "videoID", videoID)
		c.Status(http.StatusNoContent)
	})

	// Delete several videos at once
	manage.POST("/videos/delete", func(c *gin.Context) {
		var payload struct {
			IDs []int `json:"ids" form:"ids" binding:"required,min=1"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			utility.SendBindingError(c, err)
			return
		}

		if err := app.Video.DeleteVideos(c.Request.Context(), payload.IDs); err != nil {
			utility.SendError(c, err)
			return
		}
		if err := app.Job.RemoveVideoItems(c.Request.Context(), payload.IDs); err != nil {
			slog.Warn("Could not remove deleted videos from download jobs", "count", len(payload.IDs), "error", err)
		}

		slog.Info("Videos deleted", "count", len(payload.IDs))
		c.Status(http.StatusNoContent)
	})
}
