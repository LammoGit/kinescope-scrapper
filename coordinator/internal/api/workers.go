package api

import (
	"context"
	"coordinator/internal/app"
	"coordinator/internal/domain"
	"coordinator/internal/utility"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

var (
	ErrInvalidResourceID = utility.NewValidationError("validation failed due to resource id not being a valid integer")
)

func LoadWorkersRouter(router gin.IRouter, app *app.App) {
	user := router.Group("", bearerAuthMiddleware(app, domain.UserRoleAdministrator, domain.UserRoleOperator))
	worker := router.Group("", signatureAuthMiddleware(app))

	// Register a new worker
	user.POST("/register", func(c *gin.Context) {
		slog.Info("Got worker registration request")
		var payload struct {
			Name           string `json:"name" form:"name" binding:"required,min=1,max=64"`
			Host           string `json:"host" form:"host" binding:"required"`
			SSHPort        uint16 `json:"ssh_port" form:"ssh_port" binding:"required,port"`
			SSHUser        string `json:"ssh_user" form:"ssh_user" binding:"required"`
			SSHPassword    string `json:"ssh_password" form:"ssh_password"`
			SSHKey         string `json:"ssh_key" form:"ssh_key"`
			Threads        int    `json:"threads" form:"threads" binding:"required,gt=0"`
			StoragePath    string `json:"storage_path" form:"storage_path" binding:"required"`
			MinFreeSpaceGB int    `json:"min_free_space_gb" form:"min_free_space_gb" binding:"gte=0"`
		}

		if err := c.ShouldBindJSON(&payload); err != nil {
			slog.Info("Registration request body didn't pass validation")
			utility.SendBindingError(c, err)
			return
		}
		if payload.SSHPassword == "" && payload.SSHKey == "" {
			utility.SendError(c, utility.NewValidationError("either ssh_password or ssh_key must be provided"))
			return
		}

		pubKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			slog.Error("Failed to generate the worker signing key", "error", err)
			utility.SendError(c, utility.NewInternalError("failed to generate the worker signing key"))
			return
		}

		ctx := c.Request.Context()
		slog.Info("Creating new worker record", "host", payload.Host)
		worker, err := app.Worker.CreateWorker(
			ctx,
			domain.WorkerConfig{
				Name:           payload.Name,
				Host:           payload.Host,
				SSHPort:        payload.SSHPort,
				SSHUser:        payload.SSHUser,
				Threads:        payload.Threads,
				StoragePath:    payload.StoragePath,
				MinFreeSpaceGB: payload.MinFreeSpaceGB,
			},
			pubKey,
		)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		slog.Info("Starting Ansible provisioning", "workerID", worker.ID, "host", payload.Host)
		managedKey, storagePath, err := app.Provisioning.Setup(
			ctx,
			worker,
			privateKey.Seed(),
			payload.SSHPassword,
			payload.SSHKey,
		)
		if err != nil {
			slog.Error("Provisioning failed, rolling back the worker", "workerID", worker.ID, "error", err)
			rollbackCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			deleteErr := app.Worker.DeleteWorkerByID(rollbackCtx, worker.ID)
			cancel()
			if deleteErr != nil {
				slog.Error("Failed to roll back the worker", "workerID", worker.ID, "error", deleteErr)
			}
			utility.SendError(c, err)
			return
		}

		worker.Config.SSHKey = managedKey
		if storagePath != "" {
			worker.Config.StoragePath = storagePath
		}
		persistCtx, persistCancel := context.WithTimeout(context.Background(), 15*time.Second)
		persistErr := app.Worker.ReplaceWorkerByID(persistCtx, worker)
		persistCancel()
		if persistErr != nil {
			slog.Error("Failed to store the managed SSH key path", "workerID", worker.ID, "error", persistErr)
			utility.SendError(c, persistErr)
			return
		}

		c.Header("Location", "/api/workers/"+strconv.Itoa(worker.ID))
		c.JSON(http.StatusCreated, worker)
	})

	// Heartbeat to prolong worker-coordinator connection
	worker.POST("/:workerId/heartbeat", func(c *gin.Context) {
		workerID := c.GetInt("workerID")

		var payload struct {
			Metrics *domain.Metrics `json:"metrics"`
			Version string          `json:"version"`
		}

		if err := json.NewDecoder(c.Request.Body).Decode(&payload); err != nil && !errors.Is(err, io.EOF) {
			utility.SendBindingError(c, err)
			return
		}

		ctx := c.Request.Context()
		rangeLost := false
		if payload.Metrics != nil {
			err := app.Telemetry.AddWorkerMetricsByID(ctx, workerID, *payload.Metrics)
			if err != nil {
				utility.SendError(c, err)
				return
			}
			if payload.Metrics.RangeID > 0 && payload.Metrics.NextID > 0 {
				if err := app.Job.AdvanceRange(ctx, workerID, payload.Metrics.RangeID, payload.Metrics.NextID); err != nil {
					if errors.Is(err, domain.ErrRangeReleased) {
						rangeLost = true
					}
					slog.Warn("Worker checkpoint was rejected",
						"workerID", workerID,
						"rangeID", payload.Metrics.RangeID,
						"nextID", payload.Metrics.NextID,
						"error", err,
					)
				}
			}
		}

		err := app.Job.ReceiveWorkerHeartbeat(ctx, workerID)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		if err := app.Worker.TouchWorker(ctx, workerID); err != nil {
			utility.SendError(c, err)
			return
		}

		if err := app.Worker.SetWorkerVersion(ctx, workerID, payload.Version); err != nil {
			utility.SendError(c, err)
			return
		}

		response := gin.H{}
		if rangeLost {
			response["range_lost"] = true
		}
		// Paused/stopped download jobs may still be transferring on the worker.
		// Tell it to abort those files on this heartbeat.
		if cancelled, err := app.Job.CancelledDownloadVideos(ctx, workerID); err == nil && len(cancelled) > 0 {
			response["cancel_videos"] = cancelled
		}
		if len(response) == 0 {
			c.Status(http.StatusOK)
			return
		}
		c.JSON(http.StatusOK, response)
	})

	// Lease an available range
	worker.POST("/:workerId/lease", func(c *gin.Context) {
		workerID := c.GetInt("workerID")

		timeout := 30 * time.Second

		ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
		defer cancel()

		r, err := app.Job.Lease(ctx, workerID)
		if err != nil {
			switch {
			case errors.Is(err, context.DeadlineExceeded):
				c.Status(http.StatusNoContent)
			case errors.Is(err, context.Canceled):
				c.Status(http.StatusRequestTimeout)
			default:
				utility.SendError(c, err)
			}
			return
		}

		c.JSON(http.StatusOK, r)
	})

	// Report progress metrics
	worker.POST("/:workerId/progress", func(c *gin.Context) {
		workerID := c.GetInt("workerID")

		var payload domain.Metrics
		if err := json.NewDecoder(c.Request.Body).Decode(&payload); err != nil {
			utility.SendBindingError(c, err)
			return
		}

		ctx := c.Request.Context()
		err := app.Telemetry.AddWorkerMetricsByID(ctx, workerID, payload)
		if err != nil {
			utility.SendError(c, err)
			return
		}
		if payload.RangeID > 0 && payload.NextID > 0 {
			if err := app.Job.AdvanceRange(ctx, workerID, payload.RangeID, payload.NextID); err != nil {
				slog.Warn("Worker checkpoint was rejected",
					"workerID", workerID,
					"rangeID", payload.RangeID,
					"nextID", payload.NextID,
					"error", err,
				)
			}
		}

		c.Status(http.StatusOK)
	})

	// Notify about a completed job
	worker.POST("/:workerId/complete", func(c *gin.Context) {
		workerID := c.GetInt("workerID")

		var payload struct {
			RangeID int             `json:"range_id"`
			Metrics *domain.Metrics `json:"metrics"`
		}
		if err := json.NewDecoder(c.Request.Body).Decode(&payload); err != nil && !errors.Is(err, io.EOF) {
			utility.SendBindingError(c, err)
			return
		}
		if payload.RangeID <= 0 {
			utility.SendError(c, utility.NewValidationError("range_id must be a positive integer"))
			return
		}

		ctx := c.Request.Context()
		if payload.Metrics != nil {
			if err := app.Telemetry.AddWorkerMetricsByID(ctx, workerID, *payload.Metrics); err != nil {
				utility.SendError(c, err)
				return
			}
		}

		if err := app.Job.WorkerCompleted(ctx, workerID, payload.RangeID); err != nil {
			utility.SendError(c, err)
			return
		}

		c.Status(http.StatusOK)
	})

	// Lease the next unit of work, either a parse range or one download item
	worker.POST("/:workerId/next", func(c *gin.Context) {
		workerID := c.GetInt("workerID")
		ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
		defer cancel()

		work, err := app.Job.NextWork(ctx, workerID)
		if err != nil {
			switch {
			case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
				c.Status(http.StatusNoContent)
			default:
				utility.SendError(c, err)
			}
			return
		}

		c.JSON(http.StatusOK, work)
	})

	// Lease only a pending download item. The agent runs this dispatcher in a
	// separate thread so downloads continue while a parse range is running.
	worker.POST("/:workerId/next/download", func(c *gin.Context) {
		workerID := c.GetInt("workerID")
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()

		work, ok, err := app.Job.NextDownload(ctx, workerID)
		if err != nil {
			switch {
			case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
				c.Status(http.StatusNoContent)
			default:
				utility.SendError(c, err)
			}
			return
		}
		if !ok {
			c.Status(http.StatusNoContent)
			return
		}
		c.JSON(http.StatusOK, work)
	})

	// Lease only a parse range for the main agent loop
	worker.POST("/:workerId/next/range", func(c *gin.Context) {
		workerID := c.GetInt("workerID")
		ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
		defer cancel()

		work, err := app.Job.NextRange(ctx, workerID)
		if err != nil {
			switch {
			case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
				c.Status(http.StatusNoContent)
			default:
				utility.SendError(c, err)
			}
			return
		}
		c.JSON(http.StatusOK, work)
	})

	// Store metadata of a newly discovered Kinescope video
	worker.POST("/:workerId/videos", func(c *gin.Context) {
		workerID := c.GetInt("workerID")

		var payload struct {
			JobID       int    `json:"job_id"`
			Title       string `json:"title"`
			SourceURL   string `json:"source_url"`
			DownloadURL string `json:"download_url"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			utility.SendBindingError(c, err)
			return
		}
		if payload.JobID <= 0 || payload.Title == "" || payload.SourceURL == "" || payload.DownloadURL == "" {
			utility.SendError(c, utility.NewValidationError("job_id, title, source_url and download_url are required"))
			return
		}

		ctx := c.Request.Context()
		if _, err := app.Job.GetJobByID(ctx, payload.JobID); err != nil {
			utility.SendError(c, err)
			return
		}

		video, created, err := app.Video.RegisterDiscovered(
			ctx, payload.JobID, payload.Title, payload.SourceURL, payload.DownloadURL,
		)
		if err != nil {
			utility.SendError(c, err)
			return
		}
		if created {
			if err := app.Job.RecordFound(ctx, payload.JobID); err != nil {
				utility.SendError(c, err)
				return
			}
		}
		// Every new find is queued for download. This also covers videos that
		// were recorded by an earlier run but never stored, and videos whose
		// previous download attempt failed.
		if _, err := app.Job.EnsureDownload(ctx, video); err != nil {
			slog.Error("Failed to enqueue the discovered video for download",
				"videoID", video.ID, "jobID", payload.JobID, "error", err)
		}

		slog.Info("Worker discovered video", "workerID", workerID, "jobID", payload.JobID, "videoID", video.ID, "created", created)
		c.JSON(http.StatusCreated, video)
	})

	// Release download items left in "downloading" by a previous agent process
	worker.POST("/:workerId/downloads/reset", func(c *gin.Context) {
		workerID := c.GetInt("workerID")
		reset, err := app.Job.ResetWorkerDownloads(c.Request.Context(), workerID)
		if err != nil {
			utility.SendError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"reset": reset})
	})

	// Publish an uploaded video object
	// Report live byte progress for an item while it is downloading
	worker.POST("/:workerId/videos/:videoId/progress", func(c *gin.Context) {
		workerID := c.GetInt("workerID")
		videoID, err := strconv.Atoi(c.Param("videoId"))
		if err != nil {
			utility.SendError(c, ErrInvalidVideoID)
			return
		}
		var payload struct {
			Bytes int `json:"bytes"`
			Speed int `json:"speed"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			utility.SendBindingError(c, err)
			return
		}
		if err := app.Job.ReportDownloadProgress(c.Request.Context(), workerID, videoID, payload.Bytes, payload.Speed); err != nil {
			utility.SendError(c, err)
			return
		}
		c.Status(http.StatusOK)
	})

	worker.POST("/:workerId/videos/:videoId/complete", func(c *gin.Context) {
		workerID := c.GetInt("workerID")
		videoID, err := strconv.Atoi(c.Param("videoId"))
		if err != nil {
			utility.SendError(c, ErrInvalidVideoID)
			return
		}

		var payload struct {
			FileSize  int    `json:"file_size"`
			MimeType  string `json:"mime_type"`
			Checksum  string `json:"checksum"`
			LocalPath string `json:"local_path"`
			Thumbnail bool   `json:"thumbnail"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			utility.SendBindingError(c, err)
			return
		}
		if payload.FileSize <= 0 || payload.MimeType == "" || payload.Checksum == "" {
			utility.SendError(c, utility.NewValidationError("file_size, mime_type and checksum are required"))
			return
		}

		ctx := c.Request.Context()
		worker, err := app.Worker.GetWorkerByID(ctx, workerID)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		thumbnailKey := ""
		if payload.Thumbnail {
			_, thumbnailKey = app.Video.ThumbnailStorageKey(videoID)
		}

		video, err := app.Video.CompleteDownload(
			ctx, worker.Config.Name, videoID, payload.FileSize,
			payload.MimeType, payload.Checksum, payload.LocalPath, thumbnailKey,
		)
		if err != nil {
			utility.SendError(c, err)
			return
		}
		if err := app.Job.CompleteDownloadItem(ctx, workerID, videoID, payload.FileSize); err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, video)
	})

	// Mark a video download as failed
	worker.POST("/:workerId/videos/:videoId/fail", func(c *gin.Context) {
		workerID := c.GetInt("workerID")
		videoID, err := strconv.Atoi(c.Param("videoId"))
		if err != nil {
			utility.SendError(c, ErrInvalidVideoID)
			return
		}

		var payload struct {
			ErrorMessage string `json:"error_message"`
			Missing      bool   `json:"missing"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			utility.SendBindingError(c, err)
			return
		}

		ctx := c.Request.Context()
		if payload.Missing {
			if err := app.Video.MarkDownloadMissing(ctx, videoID); err != nil {
				utility.SendError(c, err)
				return
			}
			if err := app.Job.SkipDownloadItem(ctx, workerID, videoID, payload.ErrorMessage); err != nil {
				utility.SendError(c, err)
				return
			}
			c.Status(http.StatusOK)
			return
		}
		if err := app.Video.MarkDownloadFailed(ctx, videoID); err != nil {
			utility.SendError(c, err)
			return
		}
		if err := app.Job.FailDownloadItem(ctx, workerID, videoID, payload.ErrorMessage); err != nil {
			utility.SendError(c, err)
			return
		}

		c.Status(http.StatusOK)
	})

	// Notify about a failed link
	worker.POST("/:workerId/fail", func(c *gin.Context) {
		workerID := c.GetInt("workerID")

		var payload struct {
			URL string `json:"url" form:"url" binding:"required,url"`
			Msg string `json:"error_message" form:"error_message" binding:"required"`
		}

		if err := c.ShouldBindJSON(&payload); err != nil {
			utility.SendBindingError(c, err)
			return
		}

		ctx := c.Request.Context()
		err := app.Job.FailedLink(ctx, workerID, payload.URL, payload.Msg)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.Status(http.StatusOK)
	})

	// List all workers
	router.GET("", func(c *gin.Context) {
		ctx := c.Request.Context()
		workers, err := app.Worker.GetWorkers(ctx)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, workers)
	})

	// Get one worker
	router.GET("/:workerId", func(c *gin.Context) {
		workerID, err := strconv.Atoi(c.Param("workerId"))
		if err != nil {
			utility.SendError(c, ErrInvalidWorkerID)
			return
		}

		ctx := c.Request.Context()
		worker, err := app.Worker.GetWorkerByID(ctx, workerID)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, worker)
	})

	// Patch a worker
	user.PATCH("/:workerId", func(c *gin.Context) {
		workerID, err := strconv.Atoi(c.Param("workerId"))
		if err != nil {
			utility.SendError(c, ErrInvalidWorkerID)
			return
		}

		var patch map[string]any
		if err := c.ShouldBind(&patch); err != nil {
			utility.SendBindingError(c, err)
			return
		}

		ctx := c.Request.Context()
		worker, err := app.Worker.GetWorkerByID(ctx, workerID)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		err = utility.ApplyMergePatch(worker, patch)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		err = app.Worker.ReplaceWorkerByID(ctx, worker)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, worker)
	})

	// Restart a worker's agent
	user.POST("/:workerId/restart", func(c *gin.Context) {
		workerID, err := strconv.Atoi(c.Param("workerId"))
		if err != nil {
			utility.SendError(c, ErrInvalidWorkerID)
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		worker, err := app.Worker.GetWorkerByID(ctx, workerID)
		if err != nil {
			utility.SendError(c, err)
			return
		}
		if err := app.Provisioning.Restart(ctx, worker); err != nil {
			// A failed restart must never leave a phantom online server. If the
			// agent is actually alive its next heartbeat will restore it to idle.
			failCtx, failCancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _ = app.Worker.SetWorkerStatus(failCtx, workerID, domain.WorkerStatusOff)
			failCancel()
			utility.SendError(c, err)
			return
		}
		worker, err = app.Worker.GetWorkerByID(ctx, workerID)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		slog.Info("Worker restart requested", "workerID", workerID)
		c.JSON(http.StatusOK, worker)
	})

	// Upgrade a worker's agent
	user.POST("/:workerId/upgrade", func(c *gin.Context) {
		workerID, err := strconv.Atoi(c.Param("workerId"))
		if err != nil {
			utility.SendError(c, ErrInvalidWorkerID)
			return
		}

		worker, err := app.Worker.SetWorkerStatus(c.Request.Context(), workerID, domain.WorkerStatusUpgrading)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		slog.Info("Worker upgrade requested", "workerID", workerID)
		c.JSON(http.StatusOK, worker)
	})

	// Delete a worker
	user.DELETE("/:workerId", func(c *gin.Context) {
		workerID, err := strconv.Atoi(c.Param("workerId"))
		if err != nil {
			utility.SendError(c, ErrInvalidWorkerID)
			return
		}

		ctx := c.Request.Context()
		err = app.Worker.DeleteWorkerByID(ctx, workerID)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.Status(http.StatusNoContent)
	})

	// Get worker metrics
	router.GET("/:workerId/metrics", func(c *gin.Context) {
		workerID, err := strconv.Atoi(c.Param("workerId"))
		if err != nil {
			utility.SendError(c, ErrInvalidWorkerID)
			return
		}

		ctx := c.Request.Context()
		metrics, err := app.Telemetry.GetWorkerMetricsByID(ctx, workerID)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, metrics)
	})

	// Get upload link for video download. The same route issues a link for the
	// first-frame preview when the thumbnail flag is set.
	worker.POST("/:workerId/upload/:resourceId", func(c *gin.Context) {
		resourceID, err := strconv.Atoi(c.Param("resourceId"))
		if err != nil {
			utility.SendError(c, ErrInvalidResourceID)
			return
		}

		var link string
		if c.Query("thumbnail") == "1" {
			link, err = app.Video.ThumbnailUploadLink(resourceID)
		} else {
			link, err = app.Video.UploadLink(resourceID)
		}
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"link": link,
		})
	})
}
