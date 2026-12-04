package api

import (
	"context"
	"coordinator/internal/app"
	"coordinator/internal/domain"
	"coordinator/internal/services"
	"coordinator/internal/utility"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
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
			SSHPassword    string `json:"ssh_password" form:"ssh_password" binding:"omitempty"`
			Threads        int    `json:"threads" form:"threads" binding:"required,gt=0"`
			StoragePath    string `json:"storage_path" form:"storage_path" binding:"required,filepath"`
			MinFreeSpaceGB int    `json:"min_free_space_gb" form:"min_free_space_gb" binding:"min=0"`
		}

		if err := c.ShouldBindJSON(&payload); err != nil {
			slog.Info("Registration request body didn't pass validation")
			utility.SendBindingError(c, err)
			return
		}

		// Generating filename for a new ssh key
		safeName := regexp.MustCompile(`[^a-zA-Z0-9_-]+`).ReplaceAllString(payload.Name, "_")
		safeName = strings.Trim(safeName, "_")
		if safeName == "" {
			safeName = "worker"
		}
		fileName := fmt.Sprintf("%s_%d.pem", safeName, time.Now().UnixNano())
		sshKey := filepath.Join("/keys", fileName)

		ctx := c.Request.Context()
		config := domain.WorkerConfig{
			Name:           payload.Name,
			Host:           payload.Host,
			SSHPort:        payload.SSHPort,
			SSHUser:        payload.SSHUser,
			SSHKey:         sshKey,
			Threads:        payload.Threads,
			StoragePath:    payload.StoragePath,
			MinFreeSpaceGB: payload.MinFreeSpaceGB,
		}

		// The worker has to exist before the agent configuration is written
		// because the configuration contains the worker identifier.
		slog.Info("Creating new worker")
		worker, err := app.Worker.CreateWorker(ctx, config, nil)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		cleanup := func() {
			if err := app.Worker.DeleteWorkerByID(context.Background(), worker.ID); err != nil {
				slog.Error("Failed to remove partially provisioned worker", "workerID", worker.ID, "error", err)
			}
		}

		provisionConfig := services.ProvisionConfig{
			WorkerID:       worker.ID,
			Name:           payload.Name,
			CoordinatorURL: coordinatorBaseURL(c),
			Host:           payload.Host,
			SSHPort:        payload.SSHPort,
			SSHUser:        payload.SSHUser,
			Password:       payload.SSHPassword,
			SSHKey:         sshKey,
			StoragePath:    payload.StoragePath,
			Threads:        payload.Threads,
			MinFreeSpaceGB: payload.MinFreeSpaceGB,
			CAFile:         os.Getenv("COORDINATOR_CA_FILE"),
		}

		slog.Info("Starting provisioning", "workerID", worker.ID)
		result, err := app.Provisioning.Setup(ctx, provisionConfig)
		if err != nil {
			cleanup()
			utility.SendError(c, err)
			return
		}

		worker.PublicKey = result.SignatureKey
		worker.HostKey = result.HostKey
		worker.Status = domain.WorkerStatusIdle
		if err := app.Worker.ReplaceWorkerByID(ctx, worker); err != nil {
			cleanup()
			utility.SendError(c, err)
			return
		}

		slog.Info("Starting agent", "workerID", worker.ID)
		if err := app.Provisioning.Start(ctx, provisionConfig, result); err != nil {
			cleanup()
			utility.SendError(c, err)
			return
		}

		c.Header("Location", "/api/workers/"+strconv.Itoa(worker.ID))
		c.JSON(http.StatusCreated, worker)
	})

	// Heartbeat to prolong worker-coordinator connection
	worker.POST("/:workerId/heartbeat", func(c *gin.Context) {
		workerID := c.GetInt("workerID")

		var payload struct {
			Metrics *domain.Metrics `json:"metrics" form:"metrics"`
		}

		if err := c.ShouldBind(&payload); err != nil && !errors.Is(err, io.EOF) {
			utility.SendBindingError(c, err)
			return
		}

		ctx := c.Request.Context()
		if payload.Metrics != nil {
			err := app.Telemetry.AddWorkerMetricsByID(ctx, workerID, *payload.Metrics)
			if err != nil {
				utility.SendError(c, err)
				return
			}
		}

		err := app.Job.ReceiveWorkerHeartbeat(ctx, workerID)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.Status(http.StatusOK)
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
		if err := c.ShouldBindJSON(&payload); err != nil {
			utility.SendBindingError(c, err)
			return
		}

		ctx := c.Request.Context()
		err := app.Telemetry.AddWorkerMetricsByID(ctx, workerID, payload)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.Status(http.StatusOK)
	})

	// Notify about a completed job
	worker.POST("/:workerId/complete", func(c *gin.Context) {
		workerID := c.GetInt("workerID")

		var payload domain.Metrics
		if err := c.ShouldBindJSON(&payload); err != nil {
			utility.SendBindingError(c, err)
			return
		}

		ctx := c.Request.Context()
		err := app.Telemetry.AddWorkerMetricsByID(ctx, workerID, payload)
		if err != nil {
			utility.SendError(c, err)
			return
		}

		if err := app.Job.WorkerCompleted(ctx, workerID, payload.RangeID); err != nil {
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

	// Get upload link for video download
	worker.POST("/:workerId/upload/:resourceId", func(c *gin.Context) {
		resourceID, err := strconv.Atoi(c.Param("resourceId"))
		if err != nil {
			utility.SendError(c, ErrInvalidResourceID)
			return
		}

		link, err := app.Video.UploadLink(resourceID, s3PublicBase(c))
		if err != nil {
			utility.SendError(c, err)
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"link": link,
		})
	})
}

// coordinatorBaseURL returns the URL workers should use to reach this coordinator.
func coordinatorBaseURL(c *gin.Context) string {
	if value := strings.TrimRight(os.Getenv("COORDINATOR_PUBLIC_URL"), "/"); value != "" {
		return value
	}

	scheme := c.GetHeader("X-Forwarded-Proto")
	if scheme == "" {
		scheme = "http"
		if c.Request.TLS != nil {
			scheme = "https"
		}
	}

	host := c.GetHeader("Host")
	if host == "" {
		host = c.Request.Host
	}
	return scheme + "://" + host
}

// s3PublicBase returns the gateway prefix browsers and workers use to reach S3.
// An explicit S3_PUBLIC_URL takes precedence over the request-derived value.
func s3PublicBase(c *gin.Context) string {
	if os.Getenv("S3_PUBLIC_URL") != "" {
		return ""
	}
	if os.Getenv("COORDINATOR_PUBLIC_URL") == "" &&
		c.GetHeader("X-Forwarded-Proto") == "" &&
		c.Request.TLS == nil {
		return ""
	}
	return strings.TrimRight(coordinatorBaseURL(c), "/") + "/s3"
}
