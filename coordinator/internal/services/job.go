package services

import (
	"context"
	"coordinator/internal/domain"
	st "coordinator/internal/storage"
	"coordinator/internal/utility"
	"coordinator/pkg/sse"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Errors
var (
	ErrJobStorageUnavailable = utility.NewInternalError("job storage is not configured")
)

// JobService exposes scraping jobs and their lifecycle
type JobService struct {
	storage    st.Storage
	hub        *sse.Hub
	leasers    map[int]chan domain.Range
	scheduleCh chan struct{}
	downloadCh chan struct{}
	leaseTime  time.Duration
	mu         sync.RWMutex
	downloadMu sync.Mutex
	foundMu    sync.Mutex
	itemMu     sync.Mutex
}

// Work estimate used for open-ended jobs, they never run out of identifiers
const openRangeRemaining = 1 << 30

// NewJobService creates a new JobService
func NewJobService(ctx context.Context, hub *sse.Hub, storage st.Storage) (*JobService, error) {
	if storage == nil {
		return nil, ErrJobStorageUnavailable
	}
	s := &JobService{
		storage:    storage,
		hub:        hub,
		leasers:    make(map[int]chan domain.Range),
		scheduleCh: make(chan struct{}, 1),
		downloadCh: make(chan struct{}, 1),
		leaseTime:  2 * time.Minute,
	}
	go s.run(ctx)
	return s, nil
}

// CreateJob creates a job together with the ranges it processes
func (s *JobService) CreateJob(ctx context.Context, config domain.JobConfig) (domain.Job, error) {
	return s.createJob(ctx, config, true)
}

// createJob builds and persists a job, optionally starting it immediately.
// Paused jobs are saved directly in the paused state so a worker can never
// lease them between creation and the follow-up pause request.
func (s *JobService) createJob(ctx context.Context, config domain.JobConfig, start bool) (domain.Job, error) {
	if config.Type == "" {
		config.Type = domain.JobTypeParse
	}
	if config.Type == domain.JobTypeDownload {
		config.Range = domain.JobRange{From: 1, To: len(config.Items)}
	} else if config.MaxIdentifiers > 0 {
		limitTo := config.Range.From + config.MaxIdentifiers - 1
		if config.Range.To <= 0 || config.Range.To > limitTo {
			config.Range.To = limitTo
		}
	}
	workers, err := s.resolveJobWorkers(ctx, config)
	if err != nil {
		return domain.Job{}, err
	}
	job := domain.Job{Config: config, Workers: workers, Status: domain.JobStatusCreated, CreatedAt: time.Now()}
	if !start {
		job.Pause()
	}
	err = s.storage.SaveJob(ctx, &job)
	result := "success"
	code := 200
	msg := "job is created successfully"
	if err != nil {
		result = "fail"
		code = utility.StatusFromError(err)
		msg = err.Error()
	} else {
		slog.Info("Job created", "jobID", job.ID, "name", job.Config.Name)
		if start {
			// A new job starts working immediately; operators no longer need to
			// press Start after creating it.
			if startErr := s.StartJob(ctx, job.ID); startErr != nil {
				slog.Error("Failed to start created job", "jobID", job.ID, "error", startErr)
			} else if stored, loadErr := s.storage.GetJobByID(ctx, job.ID); loadErr == nil {
				job = stored
			}
		}
		// Publish the job so live subscribers never see a stale
		// "created/queued" snapshot for a job that is already running or paused.
		s.publish("job.create", job)
		s.signal()
		if job.IsDownload() {
			s.signalDownloads()
		}
	}
	s.record(ctx, job.ID, "create", result, code, msg)
	return job, err
}

// resolveJobWorkers maps the requested strategy or server list to worker ids
func (s *JobService) resolveJobWorkers(ctx context.Context, config domain.JobConfig) ([]int, error) {
	if len(config.Workers) > 0 {
		seen := map[int]struct{}{}
		ids := make([]int, 0, len(config.Workers))
		for _, workerID := range config.Workers {
			if workerID <= 0 {
				continue
			}
			if _, ok := seen[workerID]; ok {
				continue
			}
			if _, err := s.storage.GetWorkerByID(ctx, workerID); err != nil {
				return nil, utility.NewValidationError("selected worker does not exist")
			}
			seen[workerID] = struct{}{}
			ids = append(ids, workerID)
		}
		if len(ids) > 0 {
			return ids, nil
		}
	}
	if len(config.Servers) == 0 {
		strategy := strings.TrimSpace(config.Strategy)
		if strategy == "" || strings.EqualFold(strategy, "all") || strings.EqualFold(strategy, "auto") {
			return nil, nil
		}
		workerID, err := strconv.Atoi(strategy)
		if err != nil || workerID <= 0 {
			return nil, utility.NewValidationError("strategy must be all, auto or a worker id")
		}
		if _, err := s.storage.GetWorkerByID(ctx, workerID); err != nil {
			return nil, utility.NewValidationError("selected worker does not exist")
		}
		return []int{workerID}, nil
	}

	workers, err := s.storage.GetWorkers(ctx)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]int, len(workers))
	byHost := make(map[string]int, len(workers))
	for _, worker := range workers {
		byName[worker.Config.Name] = worker.ID
		byHost[worker.Config.Host] = worker.ID
	}

	ids := make([]int, 0, len(config.Servers))
	seen := make(map[int]struct{}, len(config.Servers))
	for _, server := range config.Servers {
		workerID, ok := byName[server.Name]
		if !ok {
			workerID, ok = byHost[server.Host]
		}
		if !ok {
			return nil, utility.NewValidationError("server " + server.Name + " is not registered")
		}
		if _, duplicate := seen[workerID]; duplicate {
			continue
		}
		seen[workerID] = struct{}{}
		ids = append(ids, workerID)
	}
	return ids, nil
}

// GetJobs returns every job
func (s *JobService) GetJobs(ctx context.Context) ([]domain.Job, error) {
	return s.storage.GetJobs(ctx)
}

// GetJobByID returns a job with the given id
func (s *JobService) GetJobByID(ctx context.Context, id int) (domain.Job, error) {
	return s.storage.GetJobByID(ctx, id)
}

// ReplaceJobByID replaces previous job with new one
func (s *JobService) ReplaceJobByID(ctx context.Context, job domain.Job) error {
	err := s.storage.SaveJob(ctx, &job)
	result := "success"
	code := 200
	msg := "job is updated successfully"
	if err != nil {
		result = "fail"
		code = utility.StatusFromError(err)
		msg = err.Error()
	} else {
		s.publish("job.update", job)
		slog.Info("Job updated", "jobID", job.ID)
	}
	s.record(ctx, job.ID, "update", result, code, msg)
	return err
}

// DeleteJob removes a job and its ranges while keeping every downloaded video.
// Videos are detached from the job so the media library and the agent's files
// survive; a later job for the same source reuses them.
func (s *JobService) DeleteJob(ctx context.Context, id int) error {
	job, err := s.storage.GetJobByID(ctx, id)
	if err != nil {
		return err
	}

	if err := s.storage.DetachVideosFromJob(ctx, id); err != nil {
		return err
	}

	err = s.storage.DeleteJobByID(ctx, id)
	result := "success"
	code := 200
	msg := "job is deleted successfully"
	if err != nil {
		result = "fail"
		code = utility.StatusFromError(err)
		msg = err.Error()
	} else if s.hub != nil {
		slog.Info("Job deleted", "jobID", id)
		msg := sse.SSEMessage{
			Event: "job.delete",
			Data:  map[string]any{"job_id": id},
		}

		var topics []string
		topics = append(topics, "job-*", "worker-*")
		topics = append(topics, fmt.Sprintf("job-%d", id))
		topics = append(topics, fmt.Sprintf("job-update-%d", id), "job-update-*")
		for _, id := range job.Workers {
			topics = append(topics, fmt.Sprintf("worker-%d", id))
		}
		s.hub.PublishAll(topics, msg)
	}
	s.record(ctx, id, "delete", result, code, msg)
	return nil
}

// RemoveVideoItems drops deleted videos from download jobs. Without it a
// finished download job keeps counting files that no longer exist, which made
// the auto-download card disagree with the video list.
func (s *JobService) RemoveVideoItems(ctx context.Context, videoIDs []int) error {
	if len(videoIDs) == 0 {
		return nil
	}

	s.itemMu.Lock()
	defer s.itemMu.Unlock()

	removed := make(map[int]struct{}, len(videoIDs))
	for _, id := range videoIDs {
		removed[id] = struct{}{}
	}

	jobs, err := s.storage.GetJobs(ctx)
	if err != nil {
		return err
	}

	for i := range jobs {
		job := jobs[i]
		if !job.IsDownload() {
			continue
		}

		kept := make([]domain.JobItem, 0, len(job.Config.Items))
		changed := false
		for _, item := range job.Config.Items {
			if _, ok := removed[item.VideoID]; ok {
				changed = true
				continue
			}
			kept = append(kept, item)
		}
		if !changed {
			continue
		}

		if len(kept) == 0 {
			if err := s.DeleteJob(ctx, job.ID); err != nil {
				return err
			}
			continue
		}

		job.Config.Items = kept
		if err := s.storage.SaveJob(ctx, &job); err != nil {
			return err
		}
		s.publish("job.update", job)
	}

	return nil
}

// StartJob moves a job into the running state
func (s *JobService) StartJob(ctx context.Context, id int) error {
	return s.changeState(ctx, id, "start", "job is started successfully")
}

// EnqueueDownload creates and immediately starts a download job for one video.
// It is called when a worker discovers a video so the media is fetched without
// waiting for an operator to create a separate download task.
func (s *JobService) EnqueueDownload(ctx context.Context, videoID int, name string) (domain.Job, error) {
	return s.enqueueDownload(ctx, videoID, name, true)
}

func (s *JobService) enqueueDownload(ctx context.Context, videoID int, name string, start bool) (domain.Job, error) {
	if videoID <= 0 {
		return domain.Job{}, utility.NewValidationError("video id must be positive")
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("auto-download-%d", videoID)
	}
	item := domain.JobItem{VideoID: videoID}
	if !start {
		item.Status = "pending"
	}
	config := domain.JobConfig{
		Name:     name,
		Type:     domain.JobTypeDownload,
		Strategy: "all",
		Priority: 1,
		Items:    []domain.JobItem{item},
	}
	job, err := s.createJob(ctx, config, start)
	if err != nil {
		return job, err
	}
	return s.GetJobByID(ctx, job.ID)
}

// EnsureDownload queues a video for download unless it is already stored or an
// active download job for it exists. Discovery calls this for every find, so a
// video that was recorded earlier but never downloaded is picked up too.
func (s *JobService) EnsureDownload(ctx context.Context, video domain.Video) (bool, error) {
	if video.ID <= 0 {
		return false, utility.NewValidationError("video id must be positive")
	}
	if video.Metadata.Status == "done" || video.StorageMetadata.ObjectKey != "" {
		return false, nil
	}
	if video.Metadata.Status == "missing" {
		return false, nil
	}

	s.downloadMu.Lock()
	defer s.downloadMu.Unlock()

	jobs, err := s.storage.GetJobs(ctx)
	if err != nil {
		return false, err
	}
	autoPaused := false
	for _, job := range jobs {
		if !job.IsDownload() {
			continue
		}
		// A paused auto-download run stays paused for newly discovered videos:
		// queue them as paused instead of starting a download behind the
		// operator's back. Paused jobs still own their video items, so a
		// repeated discovery must not create a duplicate job for the same file.
		if job.Status == domain.JobStatusPaused || job.Status == domain.JobStatusPausing {
			autoPaused = true
		}
		if job.Status != domain.JobStatusCreated &&
			job.Status != domain.JobStatusValidating &&
			job.Status != domain.JobStatusRunning &&
			job.Status != domain.JobStatusPausing &&
			job.Status != domain.JobStatusPaused {
			continue
		}
		for _, item := range job.Config.Items {
			if item.VideoID == video.ID {
				return false, nil
			}
		}
	}

	if _, err := s.enqueueDownload(ctx, video.ID, fmt.Sprintf("download video %d", video.ID), !autoPaused); err != nil {
		return false, err
	}
	return true, nil
}

// PauseJob moves a job into the paused state
func (s *JobService) PauseJob(ctx context.Context, id int) error {
	return s.changeState(ctx, id, "pause", "job is paused successfully")
}

// ResumeJob moves a paused job back into the running state
func (s *JobService) ResumeJob(ctx context.Context, id int) error {
	return s.changeState(ctx, id, "resume", "job is resumed successfully")
}

// StopJob moves a job into the stopped state and releases its ranges
func (s *JobService) StopJob(ctx context.Context, id int) error {
	return s.changeState(ctx, id, "stop", "job is stopped successfully")
}

// BulkDownloadAction pauses, resumes or stops every download job matching the
// operator action in one coordinator call. Sending hundreds of individual
// requests from the browser froze the console; doing it here keeps the UI
// responsive and also serializes the action with discovery in EnsureDownload.
func (s *JobService) BulkDownloadAction(ctx context.Context, action string) (int, error) {
	action = strings.ToLower(strings.TrimSpace(action))
	switch action {
	case "pause", "resume", "stop":
	default:
		return 0, utility.NewValidationError("action must be pause, resume or stop")
	}

	s.downloadMu.Lock()
	defer s.downloadMu.Unlock()

	jobs, err := s.storage.GetJobs(ctx)
	if err != nil {
		return 0, err
	}

	changed := make([]domain.Job, 0)
	for i := range jobs {
		job := jobs[i]
		if !job.IsDownload() {
			continue
		}

		switch action {
		case "pause":
			if job.Status != domain.JobStatusCreated &&
				job.Status != domain.JobStatusValidating &&
				job.Status != domain.JobStatusRunning {
				continue
			}
			job.Pause()
		case "resume":
			if job.Status != domain.JobStatusPaused {
				continue
			}
			job.Resume()
		case "stop":
			if job.Status != domain.JobStatusCreated &&
				job.Status != domain.JobStatusValidating &&
				job.Status != domain.JobStatusRunning &&
				job.Status != domain.JobStatusPausing &&
				job.Status != domain.JobStatusPaused {
				continue
			}
			job.Stop()
			for idx := range job.Ranges {
				job.Ranges[idx].Release()
			}
		}

		if action == "pause" || action == "stop" {
			for idx := range job.Config.Items {
				item := &job.Config.Items[idx]
				if item.Status == "done" || item.Status == "error" || item.Status == "missing" {
					continue
				}
				item.Status = "pending"
				item.Speed = 0
			}
		}

		if err := s.storage.SaveJob(ctx, &job); err != nil {
			return len(changed), err
		}
		if action == "stop" {
			for idx := range job.Ranges {
				if releaseErr := s.storage.SaveRange(ctx, &job.Ranges[idx]); releaseErr != nil {
					slog.Error("Failed to release job range", "jobID", job.ID, "rangeID", job.Ranges[idx].ID, "error", releaseErr)
				}
			}
		}
		changed = append(changed, job)
	}

	for _, job := range changed {
		s.publish("job.update", job)
	}
	if len(changed) > 0 {
		s.signal()
		s.signalDownloads()
	}
	s.recordEvent(ctx, 0, 0, 0, "download_"+action, "success", 200, fmt.Sprintf("download action %s applied to %d jobs", action, len(changed)))
	return len(changed), nil
}

// changeState changes state of a job, records event, and publishes state change message to the hub
func (s *JobService) changeState(ctx context.Context, id int, operation, message string) error {
	job, err := s.storage.GetJobByID(ctx, id)
	if err != nil {
		return err
	}

	workers := slices.Clone(job.Workers)

	switch operation {
	case "start":
		job.Start()
	case "pause":
		job.Pause()
	case "resume":
		job.Resume()
	case "stop":
		job.Stop()
		for idx := range job.Ranges {
			job.Ranges[idx].Release()
		}
	}

	// A paused or stopped download job may still carry items that a worker
	// leased a moment ago. Reset them and keep ServerID so the worker learns
	// about the cancellation on its next heartbeat and aborts the transfer.
	if err == nil && job.IsDownload() && (operation == "pause" || operation == "stop") {
		for idx := range job.Config.Items {
			item := &job.Config.Items[idx]
			if item.Status == "done" || item.Status == "error" || item.Status == "missing" {
				continue
			}
			item.Status = "pending"
			item.Speed = 0
		}
	}

	err = s.storage.SaveJob(ctx, &job)

	// A stopped job releases active leases but keeps checkpoints for history
	if err == nil && operation == "stop" {
		for idx := range job.Ranges {
			if releaseErr := s.storage.SaveRange(ctx, &job.Ranges[idx]); releaseErr != nil {
				slog.Error("Failed to release job range", "jobID", id, "rangeID", job.Ranges[idx].ID, "error", releaseErr)
			}
		}
	}

	if err == nil {
		slog.Info("Job state changed", "jobID", id, "operation", operation, "state", job.Status)
		s.signal()
		if job.IsDownload() {
			s.signalDownloads()
		}
	}

	// Log state change event
	result := "success"
	code := 200
	msg := message
	if err != nil {
		result = "fail"
		code = utility.StatusFromError(err)
		msg = err.Error()
	}
	s.record(ctx, id, job.Status, result, code, msg)

	if err != nil {
		return err
	}

	// Send job state update message
	if s.hub == nil {
		return err
	}

	// The browser updates task rows from job.update messages. Publish the full
	// job so a start/pause/stop is reflected immediately over SSE instead of
	// waiting for the next REST poll.
	s.publish("job.update", job)

	var topics []string
	topics = append(topics, "job-*", "worker-*")
	topics = append(topics, fmt.Sprintf("job-%d", id))
	topics = append(topics, fmt.Sprintf("job-update-%d", id), "job-update-*")
	for _, workerID := range workers {
		topics = append(topics, fmt.Sprintf("worker-%d", workerID))
	}
	s.hub.PublishAll(topics, sse.SSEMessage{Event: "job.state_change", Data: map[string]any{
		"job_id": id,
		"state":  job.Status,
	}})

	return nil
}

// publish publishes job event to the hub
func (s *JobService) publish(event string, job domain.Job) {
	if s.hub == nil {
		return
	}
	topic := fmt.Sprintf("job-%d", job.ID)
	s.hub.PublishAll([]string{topic, "job-*"}, sse.SSEMessage{Event: event, Data: job})
	// Notify subscribers of /stream/jobs/updates about the change
	s.hub.PublishAll(
		[]string{fmt.Sprintf("job-update-%d", job.ID), "job-update-*"},
		sse.SSEMessage{Event: event, Data: job},
	)
}

// record logs job event and publishes message to the hub
func (s *JobService) record(ctx context.Context, id int, operation string, result string, code int, message string) error {
	return s.recordEvent(ctx, id, 0, 0, operation, result, code, message)
}

// recordEvent stores an event with the worker and range it belongs to
func (s *JobService) recordEvent(ctx context.Context, jobID, workerID, rangeID int, operation, result string, code int, message string) error {
	event := domain.Event{
		Time:       time.Now(),
		Level:      domain.EventLevelInfo,
		Component:  "Job service",
		JobID:      jobID,
		WorkerID:   workerID,
		RangeID:    rangeID,
		ResourceID: 0,
		Operation:  operation,
		Result:     result,
		ErrorCode:  code,
		Message:    message,
	}

	err := s.storage.AddEvent(ctx, event)
	if err != nil {
		return err
	}

	if s.hub != nil {
		s.hub.PublishAll(
			[]string{"events-*", fmt.Sprintf("events-job-%d", jobID)},
			sse.SSEMessage{Event: "event", Data: event},
		)
	}
	return nil
}

// run waits for scheduling requests and assigns available ranges
func (s *JobService) run(ctx context.Context) {
	slog.Info("Job scheduler started")
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.scheduleCh:
			s.assignAvailableRanges(ctx)
		case <-ticker.C:
			s.assignAvailableRanges(ctx)
		case <-ctx.Done():
			return
		}
	}
}

// signal asks the scheduling loop to run without blocking the caller
func (s *JobService) signal() {
	select {
	case s.scheduleCh <- struct{}{}:
	default:
	}
}

// signalDownloads wakes workers waiting for pending download items
func (s *JobService) signalDownloads() {
	select {
	case s.downloadCh <- struct{}{}:
	default:
	}
}

// assignAvailableRanges leases free ranges to workers waiting for one
func (s *JobService) assignAvailableRanges(ctx context.Context) {
	if err := ctx.Err(); err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	jobs, err := s.storage.GetJobs(ctx)
	if err != nil {
		return
	}

	type candidate struct {
		id       int
		idx      int
		priority int
		finishIn time.Duration
	}
	candidates := make([]candidate, 0, len(jobs))
	for idx, job := range jobs {
		if job.Status == domain.JobStatusRunning && !job.Paused && job.Config.TimeLimitSeconds > 0 &&
			!job.StartedAt.IsZero() && time.Since(job.StartedAt) >= time.Duration(job.Config.TimeLimitSeconds)*time.Second {
			job.Stop()
			for i := range job.Ranges {
				job.Ranges[i].Release()
			}
			if err := s.storage.SaveJob(ctx, &job); err == nil {
				for i := range job.Ranges {
					_ = s.storage.SaveRange(ctx, &job.Ranges[i])
				}
				jobs[idx] = job
				s.publish("job.update", job)
				_ = s.recordEvent(ctx, job.ID, 0, 0, "time_limit", "success", 200, "job stopped by the time limit")
			}
			continue
		}
		if job.Status != domain.JobStatusRunning || job.Paused || job.IsDownload() {
			continue
		}

		remaining := 0
		frontier := job.Config.Range.From - 1
		open := job.Config.Range.To <= 0
		for _, r := range job.Ranges {
			if r.RangeEnd > frontier {
				frontier = r.RangeEnd
			}
			if r.Status == domain.JobStatusCompleted || r.Exhausted() {
				continue
			}
			remaining += r.RangeEnd - r.NextID + 1
		}
		if open {
			remaining += openRangeRemaining
		} else if frontier < job.Config.Range.To {
			remaining += job.Config.Range.To - frontier
		}
		if remaining <= 0 {
			continue
		}

		workers := len(job.Workers)
		if workers == 0 {
			workers = 1
		}
		var ttf time.Duration
		if open {
			ttf = time.Duration(1<<62 - 1)
		} else if m, err := s.storage.GetJobMetricsByID(ctx, job.ID); err == nil && m.IdentifiersPerSecond > 0 {
			perSec := m.IdentifiersPerSecond * float64(workers)
			ttf = time.Duration(float64(remaining) / perSec * float64(time.Second))
		} else {
			ttf = time.Duration(1<<62 - 1)
		}
		candidates = append(candidates, candidate{job.ID, idx, job.Config.Priority, ttf})
	}
	if len(candidates) == 0 || len(s.leasers) == 0 {
		return
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].priority != candidates[j].priority {
			return candidates[i].priority < candidates[j].priority
		}
		if candidates[i].finishIn != candidates[j].finishIn {
			return candidates[i].finishIn > candidates[j].finishIn
		}
		return candidates[i].id < candidates[j].id
	})

	workerIDs := make([]int, 0, len(s.leasers))
	for id := range s.leasers {
		workerIDs = append(workerIDs, id)
	}
	sort.Ints(workerIDs)

	const (
		loadThreshold = 0.85
		minFreeSpace  = 1 << 30
	)

	for _, workerID := range workerIDs {
		ch := s.leasers[workerID]

		if m, err := s.storage.GetWorkerMetricsByID(ctx, workerID); err == nil {
			// DownloadQueueSize belongs to download transfers and must not
			// block parse work. Load values are averaged telemetry, so they
			// only guard against a genuinely saturated worker.
			if m.CPULoad > loadThreshold || m.MemoryLoad > loadThreshold ||
				m.DiskLoad > loadThreshold || m.NetworkLoad > loadThreshold ||
				(m.FreeSpaceBytes > 0 && m.FreeSpaceBytes < minFreeSpace) {
				slog.Debug("Worker is too loaded to receive a range", "workerID", workerID,
					"cpu", m.CPULoad, "memory", m.MemoryLoad, "disk", m.DiskLoad,
					"network", m.NetworkLoad)
				continue
			}
		}

		for _, c := range candidates {
			if assigned := jobs[c.idx].Workers; len(assigned) > 0 && !slices.Contains(assigned, workerID) {
				continue
			}
			draft := jobs[c.idx].Clone()
			claimed, err := draft.ClaimNextRange(workerID, s.leaseTime)
			if err != nil {
				slog.Warn("Could not carve a range for a worker",
					"jobID", c.id, "workerID", workerID, "error", err)
				continue
			}

			// Persist the range separately, a new range gets its identifier here
			if err := s.storage.SaveRange(ctx, &claimed); err != nil {
				slog.Error("Could not persist a leased range",
					"jobID", c.id, "workerID", workerID, "error", err)
				continue
			}

			// Mirror the stored range back into the draft before saving the job
			for i := range draft.Ranges {
				if draft.Ranges[i].RangeStart == claimed.RangeStart && draft.Ranges[i].RangeEnd == claimed.RangeEnd {
					draft.Ranges[i] = claimed
					break
				}
			}

			if err := s.storage.SaveJob(ctx, &draft); err != nil {
				slog.Error("Could not save a job after leasing a range",
					"jobID", c.id, "workerID", workerID, "error", err)
				continue
			}

			select {
			case ch <- claimed:
				jobs[c.idx] = draft
				delete(s.leasers, workerID)
				_ = s.recordEvent(ctx, claimed.JobID, workerID, claimed.ID, "lease", "success", 200, "range leased to worker")
			default:
				claimed.Release()
				_ = s.storage.SaveRange(ctx, &claimed)
				jobs[c.idx] = draft
			}
			break
		}
	}

}

// ReceiveWorkerHeartbeat validates that the worker is still registered
func (s *JobService) ReceiveWorkerHeartbeat(ctx context.Context, workerID int) error {
	return s.storage.RenewLeases(ctx, workerID, s.leaseTime)
}

// AdvanceRange stores the worker checkpoint so a failed range resumes from it
func (s *JobService) AdvanceRange(ctx context.Context, workerID, rangeID, nextID int) error {
	r, err := s.storage.GetRangeByID(ctx, rangeID)
	if err != nil {
		if utility.StatusFromError(err) == 404 {
			return domain.ErrRangeReleased
		}
		return err
	}
	if r.LeasedBy != workerID {
		return domain.ErrRangeReleased
	}
	if r.Status == domain.JobStatusCompleted {
		return domain.ErrRangeReleased
	}
	if nextID > r.RangeEnd+1 {
		return utility.NewValidationError("checkpoint is outside the leased range")
	}
	stale := nextID <= r.NextID
	if !stale {
		r.NextID = nextID
		r.UpdatedAt = time.Now()
		if err := s.storage.SaveRange(ctx, &r); err != nil {
			return err
		}
	}
	job, err := s.storage.GetJobByID(ctx, r.JobID)
	if err != nil {
		return err
	}
	if job.Status != domain.JobStatusRunning || job.Paused {
		return domain.ErrRangeReleased
	}
	return nil
}

// Lease blocks until a range is assigned to the worker or the context ends
func (s *JobService) Lease(ctx context.Context, workerID int) (domain.Range, error) {
	s.mu.Lock()
	var ch chan domain.Range
	if chl, ok := s.leasers[workerID]; ok {
		ch = chl
	} else {
		ch = make(chan domain.Range, 1)
		s.leasers[workerID] = ch
	}
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		if current, ok := s.leasers[workerID]; ok && current == ch {
			delete(s.leasers, workerID)
		}
		s.mu.Unlock()
	}()

	s.signal()

	select {
	case r := <-ch:
		return r, nil
	case <-ctx.Done():
		return domain.Range{}, ctx.Err()
	}
}

// WorkLimits carries job-level HTTP limits to the agent
type WorkLimits struct {
	RequestTimeout           int `json:"request_timeout_seconds,omitempty"`
	MaxTries                 int `json:"max_tries,omitempty"`
	GlobalRateLimitRPS       int `json:"global_rate_limit_rps,omitempty"`
	StopOnConsecutiveMissing int `json:"stop_on_consecutive_missing,omitempty"`
}

// WorkAssignment is a single unit of work handed to a worker
type WorkAssignment struct {
	Kind   string          `json:"kind"`
	Range  *domain.Range   `json:"range,omitempty"`
	JobID  int             `json:"job_id,omitempty"`
	Item   *domain.JobItem `json:"item,omitempty"`
	Video  *domain.Video   `json:"video,omitempty"`
	Limits *WorkLimits     `json:"limits,omitempty"`
}

// jobLimits extracts limits that the agent has to apply for a job
func jobLimits(config domain.JobConfig) *WorkLimits {
	if config.RequestTimeout <= 0 && config.MaxTries <= 0 &&
		config.GlobalRateLimitRPS <= 0 && config.StopOnConsecutiveMissing <= 0 {
		return nil
	}
	return &WorkLimits{
		RequestTimeout:           config.RequestTimeout,
		MaxTries:                 config.MaxTries,
		GlobalRateLimitRPS:       config.GlobalRateLimitRPS,
		StopOnConsecutiveMissing: config.StopOnConsecutiveMissing,
	}
}

// NextWork returns a download item when one is queued, otherwise waits for a parse range
func (s *JobService) NextWork(ctx context.Context, workerID int) (WorkAssignment, error) {
	if work, ok, err := s.takeDownloadWork(ctx, workerID); err != nil || ok {
		return work, err
	}
	return s.nextRange(ctx, workerID)
}

// NextDownload waits for a pending download item without blocking parse range
// scheduling. Agents run their download dispatcher separately from the range
// worker so videos keep downloading while a search is in progress.
func (s *JobService) NextDownload(ctx context.Context, workerID int) (WorkAssignment, bool, error) {
	for {
		work, ok, err := s.takeDownloadWork(ctx, workerID)
		if err != nil || ok {
			return work, ok, err
		}
		select {
		case <-ctx.Done():
			return WorkAssignment{}, false, ctx.Err()
		case <-s.downloadCh:
		case <-time.After(time.Second):
		}
	}
}

// NextRange waits for and leases the next parse range
func (s *JobService) NextRange(ctx context.Context, workerID int) (WorkAssignment, error) {
	return s.nextRange(ctx, workerID)
}

func (s *JobService) nextRange(ctx context.Context, workerID int) (WorkAssignment, error) {
	r, err := s.Lease(ctx, workerID)
	if err != nil {
		return WorkAssignment{}, err
	}
	assignment := WorkAssignment{Kind: "range", Range: &r, JobID: r.JobID}
	if job, err := s.storage.GetJobByID(ctx, r.JobID); err == nil {
		assignment.Limits = jobLimits(job.Config)
	}
	return assignment, nil
}

// takeDownloadWork claims one pending download item for the worker
func (s *JobService) takeDownloadWork(ctx context.Context, workerID int) (WorkAssignment, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	jobs, err := s.storage.GetJobs(ctx)
	if err != nil {
		return WorkAssignment{}, false, err
	}
	sort.SliceStable(jobs, func(i, j int) bool {
		if jobs[i].Config.Priority != jobs[j].Config.Priority {
			return jobs[i].Config.Priority < jobs[j].Config.Priority
		}
		return jobs[i].ID < jobs[j].ID
	})

	for i := range jobs {
		job := jobs[i]
		if !job.IsDownload() || job.Status != domain.JobStatusRunning || job.Paused {
			continue
		}
		if len(job.Workers) > 0 && !slices.Contains(job.Workers, workerID) {
			continue
		}

		for idx := range job.Config.Items {
			item := &job.Config.Items[idx]
			// "downloading" means another (or this) worker already owns the
			// item. Returning it again would make the agent enqueue the same
			// video repeatedly and turn parallel downloads into a single-file
			// stream. Stale claims are cleared by ResetWorkerDownloads when an
			// agent starts.
			if item.Status == "done" || item.Status == "error" || item.Status == "missing" || item.Status == "downloading" {
				continue
			}
			if item.ServerID != 0 && item.ServerID != workerID {
				continue
			}

			video, err := s.storage.GetVideoByID(ctx, item.VideoID)
			if err != nil {
				continue
			}

			item.Status = "downloading"
			item.ServerID = workerID
			if err := s.storage.SaveJob(ctx, &job); err != nil {
				continue
			}

			itemCopy := *item
			return WorkAssignment{
				Kind:   "download",
				JobID:  job.ID,
				Item:   &itemCopy,
				Video:  &video,
				Limits: jobLimits(job.Config),
			}, true, nil
		}
	}

	return WorkAssignment{}, false, nil
}

// ResetWorkerDownloads releases download items that were claimed by a worker
// but never finished, for example after the agent crashed or was restarted.
// The agent calls this before it starts leasing work, so resumable partial
// files are picked up again instead of being stuck in "downloading".
func (s *JobService) ResetWorkerDownloads(ctx context.Context, workerID int) (int, error) {
	s.itemMu.Lock()
	defer s.itemMu.Unlock()

	jobs, err := s.storage.GetJobs(ctx)
	if err != nil {
		return 0, err
	}

	reset := 0
	for i := range jobs {
		job := jobs[i]
		if !job.IsDownload() || job.Status != domain.JobStatusRunning || job.Paused {
			continue
		}
		changed := false
		for idx := range job.Config.Items {
			item := &job.Config.Items[idx]
			if item.ServerID != workerID || item.Status != "downloading" {
				continue
			}
			item.Status = "pending"
			item.Speed = 0
			changed = true
			reset++
		}
		if !changed {
			continue
		}
		if err := s.storage.SaveJob(ctx, &job); err != nil {
			return reset, err
		}
		s.publish("job.update", job)
	}
	if reset > 0 {
		s.signalDownloads()
	}
	return reset, nil
}

// CancelledDownloadVideos lists videos whose download job was paused or
// stopped while this worker was still transferring them. Heartbeats carry the
// list back so the agent can abort ffmpeg instead of finishing a download the
// operator already paused.
func (s *JobService) CancelledDownloadVideos(ctx context.Context, workerID int) ([]int, error) {
	jobs, err := s.storage.GetJobs(ctx)
	if err != nil {
		return nil, err
	}

	ids := make([]int, 0)
	for _, job := range jobs {
		if !job.IsDownload() {
			continue
		}
		switch job.Status {
		case domain.JobStatusPaused, domain.JobStatusPausing,
			domain.JobStatusStopped, domain.JobStatusStopping,
			domain.JobStatusFailed:
		default:
			continue
		}
		for _, item := range job.Config.Items {
			if item.ServerID != workerID {
				continue
			}
			if item.Status == "downloading" || item.Status == "pending" {
				ids = append(ids, item.VideoID)
			}
		}
	}
	return ids, nil
}

// RecordFound increments the number of videos discovered by a parse job.
// Discovery calls arrive concurrently from worker threads, so serialize the
// read-modify-write cycle instead of losing increments.
func (s *JobService) RecordFound(ctx context.Context, jobID int) error {
	s.foundMu.Lock()
	defer s.foundMu.Unlock()

	job, err := s.storage.GetJobByID(ctx, jobID)
	if err != nil {
		return err
	}
	job.Found++
	if err := s.storage.SaveJob(ctx, &job); err != nil {
		return err
	}
	s.publish("job.update", job)
	return nil
}

// findDownloadJobForVideo locates the download job that currently owns a video item
// Videos keep the identifier of the parse job that discovered them, so the owning
// download job has to be found by scanning its item list
func (s *JobService) findDownloadJobForVideo(ctx context.Context, videoID int) (domain.Job, bool, error) {
	jobs, err := s.storage.GetJobs(ctx)
	if err != nil {
		return domain.Job{}, false, err
	}

	sort.SliceStable(jobs, func(i, j int) bool { return jobs[i].ID > jobs[j].ID })
	for _, job := range jobs {
		if !job.IsDownload() {
			continue
		}
		for _, item := range job.Config.Items {
			if item.VideoID == videoID && item.Status != "done" && item.Status != "error" && item.Status != "missing" {
				return job, true, nil
			}
		}
	}
	return domain.Job{}, false, nil
}

// downloadJobFinished reports whether every download item reached a terminal state
func downloadJobFinished(job domain.Job) bool {
	if len(job.Config.Items) == 0 {
		return false
	}
	for _, item := range job.Config.Items {
		if item.Status != "done" && item.Status != "error" && item.Status != "missing" {
			return false
		}
	}
	return true
}

// CompleteDownloadItem marks a download item as finished and completes the job if all items are done
func (s *JobService) CompleteDownloadItem(ctx context.Context, workerID, videoID, size int) error {
	s.itemMu.Lock()
	defer s.itemMu.Unlock()

	job, found, err := s.findDownloadJobForVideo(ctx, videoID)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}

	for idx := range job.Config.Items {
		item := &job.Config.Items[idx]
		if item.VideoID != videoID {
			continue
		}
		item.Status = "done"
		item.Bytes = size
		item.ServerID = workerID
	}

	if downloadJobFinished(job) {
		job.Status = domain.JobStatusCompleted
		job.Paused = true
		job.FinishedAt = time.Now()
	}

	if err := s.storage.SaveJob(ctx, &job); err != nil {
		return err
	}
	s.publish("job.update", job)
	return nil
}

// ReportDownloadProgress updates the byte counter of an active download item.
// The agent calls this while ffmpeg writes the media file, so the console can
// show real transferred bytes instead of a frozen 0%.
func (s *JobService) ReportDownloadProgress(ctx context.Context, workerID, videoID, bytesDone, speed int) error {
	if bytesDone < 0 {
		bytesDone = 0
	}
	if speed < 0 {
		speed = 0
	}
	s.itemMu.Lock()
	defer s.itemMu.Unlock()

	job, found, err := s.findDownloadJobForVideo(ctx, videoID)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	// Late progress from a transferred that is being cancelled must not put a
	// paused or stopped job's item back into the "downloading" state.
	if job.Status != domain.JobStatusRunning || job.Paused {
		return nil
	}
	changed := false
	for idx := range job.Config.Items {
		item := &job.Config.Items[idx]
		if item.VideoID != videoID {
			continue
		}
		if item.Status == "done" || item.Status == "error" || item.Status == "missing" {
			continue
		}
		if item.Status != "downloading" || item.Bytes != bytesDone || item.Speed != speed {
			item.Status = "downloading"
			item.ServerID = workerID
			item.Bytes = bytesDone
			item.Speed = speed
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if job.Status == domain.JobStatusCreated {
		job.Start()
	}
	if err := s.storage.SaveJob(ctx, &job); err != nil {
		return err
	}
	s.publish("job.update", job)
	return nil
}

// FailDownloadItem marks a download item as failed
func (s *JobService) FailDownloadItem(ctx context.Context, workerID, videoID int, message string) error {
	return s.settleDownloadItem(ctx, workerID, videoID, "error", domain.EventLevelWarning, "failed", message)
}

// SkipDownloadItem marks a download item as missing at the source. The media is
// simply absent upstream, which is an expected outcome and never an alert.
func (s *JobService) SkipDownloadItem(ctx context.Context, workerID, videoID int, message string) error {
	return s.settleDownloadItem(ctx, workerID, videoID, "missing", domain.EventLevelInfo, "missing", message)
}

func (s *JobService) settleDownloadItem(
	ctx context.Context, workerID, videoID int, status, level, result, message string,
) error {
	s.itemMu.Lock()
	defer s.itemMu.Unlock()

	job, found, err := s.findDownloadJobForVideo(ctx, videoID)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}

	for idx := range job.Config.Items {
		item := &job.Config.Items[idx]
		if item.VideoID != videoID {
			continue
		}
		item.Status = status
		item.ServerID = workerID
	}
	if downloadJobFinished(job) {
		job.Status = domain.JobStatusCompleted
		job.Paused = true
		job.FinishedAt = time.Now()
	}
	if err := s.storage.SaveJob(ctx, &job); err != nil {
		return err
	}
	s.publish("job.update", job)

	return s.storage.AddEvent(ctx, domain.Event{
		Time:       time.Now(),
		Level:      level,
		Component:  "worker",
		JobID:      job.ID,
		WorkerID:   workerID,
		ResourceID: videoID,
		Operation:  "download",
		Result:     result,
		Message:    message,
	})
}

// WorkerCompleted marks a range as fully processed by its worker
func (s *JobService) WorkerCompleted(ctx context.Context, workerID, rangeID int) error {
	r, err := s.storage.GetRangeByID(ctx, rangeID)
	if err != nil {
		return err
	}
	if r.LeasedBy != 0 && r.LeasedBy != workerID {
		return utility.NewForbiddenError("range is leased by another worker")
	}

	r.Complete()

	if err := s.storage.SaveRange(ctx, &r); err != nil {
		return err
	}
	_ = s.recordEvent(ctx, r.JobID, workerID, rangeID, "complete", "success", 200, "range completed")

	s.completeJobIfDone(ctx, r.JobID)
	s.signal()
	return nil
}

// completeJobIfDone marks a finite job as completed once every identifier is covered
func (s *JobService) completeJobIfDone(ctx context.Context, jobID int) {
	job, err := s.storage.GetJobByID(ctx, jobID)
	if err != nil || job.IsDownload() || job.Config.Range.To <= 0 {
		return
	}
	if job.Status == domain.JobStatusCompleted {
		return
	}

	frontier := job.Config.Range.From - 1
	for _, r := range job.Ranges {
		if r.RangeEnd > frontier {
			frontier = r.RangeEnd
		}
		if r.Status != domain.JobStatusCompleted && !r.Exhausted() {
			return
		}
	}
	if frontier < job.Config.Range.To {
		return
	}

	job.Status = domain.JobStatusCompleted
	job.Paused = true
	job.FinishedAt = time.Now()
	if err := s.storage.SaveJob(ctx, &job); err == nil {
		s.publish("job.update", job)
	}
}

// FailedLink records a warning event about a link the worker failed to process
func (s *JobService) FailedLink(ctx context.Context, workerID int, url, msg string) error {
	if _, err := s.storage.GetWorkerByID(ctx, workerID); err != nil {
		return err
	}

	return s.storage.AddEvent(ctx, domain.Event{
		Time:      time.Now(),
		Level:     domain.EventLevelWarning,
		Component: "scheduler",
		WorkerID:  workerID,
		Operation: "download",
		Result:    "failed",
		Message:   fmt.Sprintf("failed to process %s: %s", url, msg),
	})
}
