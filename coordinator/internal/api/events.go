package api

import (
	"coordinator/internal/app"
	"coordinator/internal/domain"
	"coordinator/internal/utility"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// LoadEventsRouter loads the event feed endpoint
func LoadEventsRouter(router gin.IRouter, app *app.App) {
	auth := router.Group("", bearerAuthMiddleware(app))

	// List recent events, newest first
	auth.GET("", func(c *gin.Context) {
		events, err := app.Event.GetEvents(c.Request.Context())
		if err != nil {
			utility.SendError(c, err)
			return
		}

		filters, err := parseEventFilters(c)
		if err != nil {
			utility.SendError(c, err)
			return
		}
		events = filterEvents(events, filters)

		sort.Slice(events, func(i, j int) bool {
			return events[i].Time.After(events[j].Time)
		})

		if raw := c.Query("limit"); raw != "" {
			limit, err := strconv.Atoi(raw)
			if err != nil || limit <= 0 {
				utility.SendError(c, utility.NewValidationError("query parameter 'limit' must be a positive integer"))
				return
			}
			if limit < len(events) {
				events = events[:limit]
			}
		}

		c.JSON(http.StatusOK, events)
	})
}

type eventFilters struct {
	jobID      int
	workerID   int
	rangeID    int
	resourceID int
	level      string
	component  string
	result     string
	search     string
	from       time.Time
	to         time.Time
}

func parseEventFilters(c *gin.Context) (eventFilters, error) {
	filters := eventFilters{
		level:     strings.TrimSpace(c.Query("level")),
		component: strings.TrimSpace(c.Query("component")),
		result:    strings.TrimSpace(c.Query("result")),
		search:    strings.ToLower(strings.TrimSpace(c.Query("q"))),
	}
	for name, target := range map[string]*int{
		"job_id":      &filters.jobID,
		"worker_id":   &filters.workerID,
		"range_id":    &filters.rangeID,
		"resource_id": &filters.resourceID,
	} {
		raw := c.Query(name)
		if raw == "" {
			continue
		}
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			return eventFilters{}, utility.NewValidationError("query parameter '" + name + "' must be a non-negative integer")
		}
		*target = value
	}
	for name, target := range map[string]*time.Time{
		"from": &filters.from,
		"to":   &filters.to,
	} {
		raw := c.Query(name)
		if raw == "" {
			continue
		}
		value, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return eventFilters{}, utility.NewValidationError("query parameter '" + name + "' must use RFC3339 time")
		}
		*target = value
	}
	return filters, nil
}

func filterEvents(events []domain.Event, filters eventFilters) []domain.Event {
	result := make([]domain.Event, 0, len(events))
	for _, event := range events {
		if filters.jobID > 0 && event.JobID != filters.jobID {
			continue
		}
		if filters.workerID > 0 && event.WorkerID != filters.workerID {
			continue
		}
		if filters.rangeID > 0 && event.RangeID != filters.rangeID {
			continue
		}
		if filters.resourceID > 0 && event.ResourceID != filters.resourceID {
			continue
		}
		if filters.level != "" && !strings.EqualFold(event.Level, filters.level) {
			continue
		}
		if filters.component != "" && !strings.EqualFold(event.Component, filters.component) {
			continue
		}
		if filters.result != "" && !strings.EqualFold(event.Result, filters.result) {
			continue
		}
		if !filters.from.IsZero() && event.Time.Before(filters.from) {
			continue
		}
		if !filters.to.IsZero() && event.Time.After(filters.to) {
			continue
		}
		if filters.search != "" {
			haystack := strings.ToLower(event.Component + " " + event.Operation + " " + event.Result + " " + event.Message)
			if !strings.Contains(haystack, filters.search) {
				continue
			}
		}
		result = append(result, event)
	}
	return result
}
