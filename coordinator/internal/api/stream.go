package api

import (
	"coordinator/internal/app"
	"coordinator/internal/domain"
	"coordinator/pkg/sse"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

func LoadStreamRouter(router gin.IRouter, app *app.App) {
	user := router.Group("", bearerAuthMiddleware(app))

	// Single multiplexed stream for browser clients. Browsers cap HTTP/1.1
	// connections per origin (usually six); keeping every live feed on one
	// connection leaves room for regular API requests.
	user.GET("/updates", func(c *gin.Context) {
		topics := []string{
			"worker-update-*",
			"worker-metrics-*",
			"job-update-*",
			"job-metrics-*",
			"video-*",
			"events-*",
		}
		app.Hub.ServeSSE(c, topics, func() ([]sse.SSEMessage, bool) {
			ctx := c.Request.Context()
			workers, err := app.Worker.GetWorkers(ctx)
			if err != nil {
				return nil, false
			}
			workerMetrics, err := app.Telemetry.GetWorkersMetrics(ctx)
			if err != nil {
				return nil, false
			}
			jobs, err := app.Job.GetJobs(ctx)
			if err != nil {
				return nil, false
			}
			jobMetrics, err := app.Telemetry.GetJobsMetrics(ctx)
			if err != nil {
				return nil, false
			}
			videos, err := app.Video.GetRecommended(ctx, 1000, 0)
			if err != nil {
				return nil, false
			}
			events, err := app.Event.GetEvents(ctx)
			if err != nil {
				return nil, false
			}
			return []sse.SSEMessage{
				{Event: "worker.update", Data: workers},
				{Event: "worker.metrics", Data: workerMetrics},
				{Event: "job.update", Data: jobs},
				{Event: "job.metrics", Data: jobMetrics},
				{Event: "video.update", Data: videos},
				{Event: "event", Data: events},
			}, true
		})
	})

	// Channel for worker to receive commands
	router.GET("/workers/commands", func(c *gin.Context) {
		var topics []string
		workerIds, ok := c.GetQueryArray("workers")
		if !ok {
			topics = []string{"worker-*"}
		} else {
			for _, id := range workerIds {
				if _, err := strconv.Atoi(id); err != nil {
					c.AbortWithStatus(http.StatusBadRequest)
					return
				}
				topics = append(topics, fmt.Sprintf("worker-%s", id))
			}
		}
		app.Hub.ServeSSE(c, topics, func() ([]sse.SSEMessage, bool) { return nil, false })
	})

	// Channel for user to receive worker updates
	user.GET("/workers/updates", func(c *gin.Context) {
		var topics []string
		workerIds, ok := c.GetQueryArray("workers")
		if !ok {
			topics = []string{"worker-update-*"}
		} else {
			for _, id := range workerIds {
				if _, err := strconv.Atoi(id); err != nil {
					c.AbortWithStatus(http.StatusBadRequest)
					return
				}
				topics = append(topics, fmt.Sprintf("worker-update-%s", id))
			}
		}
		app.Hub.ServeSSE(c, topics, func() ([]sse.SSEMessage, bool) {
			ctx := c.Request.Context()
			var msgs []sse.SSEMessage
			for _, topic := range topics {
				if topic == "worker-update-*" {
					workers, err := app.Worker.GetWorkers(ctx)
					if err != nil {
						return nil, false
					}
					return []sse.SSEMessage{{Event: "worker.update", Data: workers}}, true
				}
				id, _ := strconv.Atoi(strings.TrimPrefix(topic, "worker-update-"))
				worker, err := app.Worker.GetWorkerByID(ctx, id)
				if err != nil {
					continue
				}
				msgs = append(msgs, sse.SSEMessage{Event: "worker.update", Data: []domain.Worker{worker}})
			}
			return msgs, true
		})
	})

	// Channel for user to receive worker metrics
	user.GET("/workers/metrics", func(c *gin.Context) {
		var topics []string
		workerIds, ok := c.GetQueryArray("workers")
		if !ok {
			topics = []string{"worker-metrics-*"}
		} else {
			for _, id := range workerIds {
				if _, err := strconv.Atoi(id); err != nil {
					c.AbortWithStatus(http.StatusBadRequest)
					return
				}
				topics = append(topics, fmt.Sprintf("worker-metrics-%s", id))
			}
		}
		app.Hub.ServeSSE(c, topics, func() ([]sse.SSEMessage, bool) {
			ctx := c.Request.Context()
			var msgs []sse.SSEMessage
			for _, topic := range topics {
				if topic == "worker-metrics-*" {
					metrics, err := app.Telemetry.GetWorkersMetrics(ctx)
					if err != nil {
						return nil, false
					}
					return []sse.SSEMessage{{Event: "worker.metrics", Data: metrics}}, true
				}
				id, _ := strconv.Atoi(strings.TrimPrefix(topic, "worker-metrics-"))
				metrics, err := app.Telemetry.GetWorkerMetricsByID(ctx, id)
				if err != nil {
					continue
				}
				msgs = append(msgs, sse.SSEMessage{Event: "worker.metrics", Data: []domain.Metrics{metrics}})
			}
			return msgs, true
		})
	})

	// Channel for user to receive job updates
	user.GET("/jobs/updates", func(c *gin.Context) {
		var topics []string
		jobIds, ok := c.GetQueryArray("jobs")
		if !ok {
			topics = []string{"job-update-*"}
		} else {
			for _, id := range jobIds {
				if _, err := strconv.Atoi(id); err != nil {
					c.AbortWithStatus(http.StatusBadRequest)
					return
				}
				topics = append(topics, fmt.Sprintf("job-update-%s", id))
			}
		}
		app.Hub.ServeSSE(c, topics, func() ([]sse.SSEMessage, bool) {
			ctx := c.Request.Context()
			var msgs []sse.SSEMessage
			for _, topic := range topics {
				if topic == "job-update-*" {
					jobs, err := app.Job.GetJobs(ctx)
					if err != nil {
						return nil, false
					}
					return []sse.SSEMessage{{Event: "job.update", Data: jobs}}, true
				}
				id, _ := strconv.Atoi(strings.TrimPrefix(topic, "job-update-"))
				job, err := app.Job.GetJobByID(ctx, id)
				if err != nil {
					continue
				}
				msgs = append(msgs, sse.SSEMessage{Event: "job.update", Data: []domain.Job{job}})
			}
			return msgs, true
		})
	})

	// Channel for user to receive job metrics
	user.GET("/jobs/metrics", func(c *gin.Context) {
		var topics []string
		jobIds, ok := c.GetQueryArray("jobs")
		if !ok {
			topics = []string{"job-metrics-*"}
		} else {
			for _, id := range jobIds {
				if _, err := strconv.Atoi(id); err != nil {
					c.AbortWithStatus(http.StatusBadRequest)
					return
				}
				topics = append(topics, fmt.Sprintf("job-metrics-%s", id))
			}
		}
		app.Hub.ServeSSE(c, topics, func() ([]sse.SSEMessage, bool) {
			ctx := c.Request.Context()
			var msgs []sse.SSEMessage
			for _, topic := range topics {
				if topic == "job-metrics-*" {
					metrics, err := app.Telemetry.GetJobsMetrics(ctx)
					if err != nil {
						return nil, false
					}
					return []sse.SSEMessage{{Event: "job.metrics", Data: metrics}}, true
				}
				id, _ := strconv.Atoi(strings.TrimPrefix(topic, "job-metrics-"))
				metrics, err := app.Telemetry.GetJobMetricsByID(ctx, id)
				if err != nil {
					continue
				}
				msgs = append(msgs, sse.SSEMessage{Event: "job.metrics", Data: []domain.Metrics{metrics}})
			}
			return msgs, true
		})
	})

	// Channel for user to receive video updates
	user.GET("/videos", func(c *gin.Context) {
		app.Hub.ServeSSE(c, []string{"video-*"}, func() ([]sse.SSEMessage, bool) {
			videos, err := app.Video.GetRecommended(c.Request.Context(), 1000, 0)
			if err != nil {
				return nil, false
			}
			return []sse.SSEMessage{{Event: "video.update", Data: videos}}, true
		})
	})

	// Channel for user to receive events
	user.GET("/events", func(c *gin.Context) {
		var topics []string
		jobIds := c.QueryArray("jobs")
		workerIds := c.QueryArray("workers")

		if len(jobIds) == 0 && len(workerIds) == 0 {
			topics = append(topics, "events-*")
		}
		for _, id := range jobIds {
			topics = append(topics, fmt.Sprintf("events-job-%s", id))
		}
		for _, id := range workerIds {
			topics = append(topics, fmt.Sprintf("events-worker-%s", id))
		}

		app.Hub.ServeSSE(c, topics, func() ([]sse.SSEMessage, bool) {
			ctx := c.Request.Context()
			var msgs []sse.SSEMessage
			for _, topic := range topics {
				if topic == "events-*" {
					events, err := app.Event.GetEvents(ctx)
					if err != nil {
						return nil, false
					}
					return []sse.SSEMessage{{Event: "event", Data: events}}, true
				}
				if ids, ok := strings.CutPrefix(topic, "events-job-"); ok {
					id, _ := strconv.Atoi(ids)
					events, err := app.Event.GetEventsByJobID(ctx, id)
					if err != nil {
						continue
					}
					msgs = append(msgs, sse.SSEMessage{Event: "event", Data: events})
				} else if ids, ok := strings.CutPrefix(topic, "events-worker-"); ok {
					id, _ := strconv.Atoi(ids)
					events, err := app.Event.GetEventsByWorkerID(ctx, id)
					if err != nil {
						continue
					}
					msgs = append(msgs, sse.SSEMessage{Event: "event", Data: events})
				}
			}
			return msgs, true
		})
	})
}
