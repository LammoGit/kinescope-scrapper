package services

import (
	"context"
	"coordinator/internal/domain"
	st "coordinator/internal/storage"
	"coordinator/internal/utility"
	"coordinator/pkg/sse"
	"crypto/ed25519"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// Errors
var (
	ErrWorkerStorageUnavailable = utility.NewInternalError("worker storage is not configured")
	ErrWorkerKeyIsEmpty         = utility.NewInternalError("worker doesn't have a signature key")
)

const workerHeartbeatTTL = 30 * time.Second

// WorkerService exposes registered workers
type WorkerService struct {
	storage   st.Storage
	hub       *sse.Hub
	mu        sync.Mutex
	lastSeen  map[int]time.Time
	startedAt time.Time
}

// NewWorkerService creates a new WorkerService
func NewWorkerService(ctx context.Context, hub *sse.Hub, storage st.Storage) (*WorkerService, error) {
	if storage == nil {
		return nil, ErrWorkerStorageUnavailable
	}
	service := &WorkerService{
		storage:   storage,
		hub:       hub,
		lastSeen:  make(map[int]time.Time),
		startedAt: time.Now(),
	}
	go service.watchWorkerHeartbeats(ctx)
	return service, nil
}

func (s *WorkerService) watchWorkerHeartbeats(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.markStaleWorkersOff(ctx)
		}
	}
}

func (s *WorkerService) markStaleWorkersOff(ctx context.Context) {
	workers, err := s.storage.GetWorkers(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	for _, worker := range workers {
		if worker.Status == domain.WorkerStatusOff || worker.Status == domain.WorkerStatusUpgrading {
			continue
		}
		s.mu.Lock()
		seen, ok := s.lastSeen[worker.ID]
		s.mu.Unlock()
		if !ok && now.Sub(s.startedAt) < workerHeartbeatTTL {
			continue
		}
		if ok && now.Sub(seen) <= workerHeartbeatTTL {
			continue
		}
		markCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := s.SetWorkerStatus(markCtx, worker.ID, domain.WorkerStatusOff)
		cancel()
		if err != nil {
			slog.Warn("Failed to mark stale worker offline", "workerID", worker.ID, "error", err)
			continue
		}
		slog.Warn("Worker heartbeat timed out", "workerID", worker.ID)
	}
}

// CreateWorker registers a new worker and returns it
func (s *WorkerService) CreateWorker(ctx context.Context, config domain.WorkerConfig, pubKey ed25519.PublicKey) (domain.Worker, error) {
	if err := ctx.Err(); err != nil {
		return domain.Worker{}, err
	}

	worker := domain.Worker{
		ID:        0,
		Config:    config,
		Status:    domain.WorkerStatusOff,
		PublicKey: pubKey,
	}

	err := s.storage.SaveWorker(ctx, &worker)
	if err != nil {
		return worker, err
	}

	slog.Info("Worker registered", "workerID", worker.ID, "name", worker.Config.Name)
	s.publish(worker)
	return worker, nil
}

// TouchWorker marks a worker as online after a successful heartbeat
func (s *WorkerService) TouchWorker(ctx context.Context, id int) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	worker, err := s.storage.GetWorkerByID(ctx, id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.lastSeen[id] = time.Now()
	s.mu.Unlock()
	if worker.Status != domain.WorkerStatusOff {
		return nil
	}

	if err := s.storage.UpdateWorkerStatus(ctx, id, domain.WorkerStatusIdle); err != nil {
		return err
	}
	worker.Status = domain.WorkerStatusIdle
	slog.Info("Worker is online", "workerID", id)
	s.publish(worker)
	return nil
}

// SetWorkerVersion stores the agent version reported in a heartbeat
func (s *WorkerService) SetWorkerVersion(ctx context.Context, id int, version string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	version = strings.TrimSpace(version)
	if version == "" {
		return nil
	}
	worker, err := s.storage.GetWorkerByID(ctx, id)
	if err != nil {
		return err
	}
	if worker.Version == version {
		return nil
	}
	worker.Version = version
	if err := s.storage.SaveWorker(ctx, &worker); err != nil {
		return err
	}
	slog.Info("Worker version updated", "workerID", id, "version", version)
	s.publish(worker)
	return nil
}

// GetWorkerSignatureKeyByID returns the ed25519 key used to verify a worker's request signatures
func (s *WorkerService) GetWorkerSignatureKeyByID(ctx context.Context, id int) (ed25519.PublicKey, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	worker, err := s.storage.GetWorkerByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(worker.PublicKey) == 0 {
		return nil, ErrWorkerKeyIsEmpty
	}
	return worker.PublicKey, nil
}

// GetWorkers returns every registered worker
func (s *WorkerService) GetWorkers(ctx context.Context) ([]domain.Worker, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.storage.GetWorkers(ctx)
}

// GetWorkerByID returns a worker with the given id
func (s *WorkerService) GetWorkerByID(ctx context.Context, id int) (domain.Worker, error) {
	if err := ctx.Err(); err != nil {
		return domain.Worker{}, err
	}

	worker, err := s.storage.GetWorkerByID(ctx, id)
	if err != nil {
		return worker, err
	}
	return worker, nil
}

// ReplaceWorkerByID replaces current worker data with new one
func (s *WorkerService) ReplaceWorkerByID(ctx context.Context, worker domain.Worker) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	err := s.storage.SaveWorker(ctx, &worker)
	if err != nil {
		return err
	}
	s.publish(worker)

	return nil
}

// SetWorkerStatus updates the status of a worker and publishes the change
func (s *WorkerService) SetWorkerStatus(ctx context.Context, id int, status string) (domain.Worker, error) {
	if err := ctx.Err(); err != nil {
		return domain.Worker{}, err
	}

	worker, err := s.storage.GetWorkerByID(ctx, id)
	if err != nil {
		return worker, err
	}
	if err := s.storage.UpdateWorkerStatus(ctx, id, status); err != nil {
		return worker, err
	}
	worker.Status = status

	slog.Info("Worker status changed", "workerID", id, "status", status)
	s.publish(worker)
	return worker, nil
}

// DeleteWorkerByID removes a worker
func (s *WorkerService) DeleteWorkerByID(ctx context.Context, id int) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	err := s.storage.DeleteWorkerByID(ctx, id)
	if err != nil {
		return err
	}

	slog.Info("Worker deleted", "workerID", id)

	if s.hub != nil {
		msg := sse.SSEMessage{
			Event: "worker.delete",
			Data:  map[string]int{"id": id},
		}
		topic := fmt.Sprintf("worker-%d", id)
		s.hub.PublishAll([]string{topic, "worker-*"}, msg)
		// Notify subscribers of /stream/workers/updates about the removal
		s.hub.PublishAll(
			[]string{fmt.Sprintf("worker-update-%d", id), "worker-update-*"},
			msg,
		)
	}
	return nil
}

// publish publish worker update
func (s *WorkerService) publish(worker domain.Worker) {
	if s.hub == nil {
		return
	}
	msg := sse.SSEMessage{Event: "worker.update", Data: worker}
	topic := fmt.Sprintf("worker-%d", worker.ID)
	s.hub.PublishAll([]string{topic, "worker-*"}, msg)
	// Notify subscribers of /stream/workers/updates about the change
	s.hub.PublishAll(
		[]string{fmt.Sprintf("worker-update-%d", worker.ID), "worker-update-*"},
		msg,
	)
}
