package services

import (
	"context"
	"coordinator/internal/domain"
	st "coordinator/internal/storage"
	"errors"
	"testing"
	"time"
)

func testWorker(t *testing.T, storage st.Storage, name string) domain.Worker {
	t.Helper()
	worker := domain.Worker{
		Config: domain.WorkerConfig{
			Name:           name,
			Host:           name + ".local",
			SSHPort:        22,
			SSHUser:        "agent",
			SSHKey:         "/keys/" + name,
			Threads:        2,
			StoragePath:    "/data/videos",
			MinFreeSpaceGB: 1,
		},
		Status: domain.WorkerStatusIdle,
	}
	if err := storage.SaveWorker(context.Background(), &worker); err != nil {
		t.Fatalf("save worker: %v", err)
	}
	return worker
}

func newTestJobService(t *testing.T) (*JobService, st.Storage, context.CancelFunc) {
	t.Helper()
	storage, err := st.NewStorage()
	if err != nil {
		t.Fatalf("create storage: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	service, err := NewJobService(ctx, nil, storage)
	if err != nil {
		cancel()
		t.Fatalf("create job service: %v", err)
	}
	service.leaseTime = 100 * time.Millisecond
	return service, storage, cancel
}

func startParseJob(t *testing.T, service *JobService, config domain.JobConfig) domain.Job {
	t.Helper()
	config.Type = domain.JobTypeParse
	job, err := service.CreateJob(context.Background(), config)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	if err := service.StartJob(context.Background(), job.ID); err != nil {
		t.Fatalf("start job: %v", err)
	}
	return job
}

func TestParseJobHonorsSelectedWorkerAndBlockSize(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	first := testWorker(t, storage, "worker-a")
	second := testWorker(t, storage, "worker-b")
	job := startParseJob(t, service, domain.JobConfig{
		Name:      "selected",
		Range:     domain.JobRange{From: 100, To: 139},
		Strategy:  "2",
		BlockSize: 10,
	})

	if len(job.Workers) != 1 || job.Workers[0] != second.ID {
		t.Fatalf("expected workers %d, got %v", second.ID, job.Workers)
	}

	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	work, err := service.NextWork(ctx, second.ID)
	if err != nil {
		t.Fatalf("selected worker did not get a range: %v", err)
	}
	if work.Range == nil || work.Range.RangeEnd-work.Range.RangeStart+1 != 10 {
		t.Fatalf("expected a block of 10 identifiers, got %+v", work.Range)
	}

	short, stopShort := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer stopShort()
	if _, err := service.NextWork(short, first.ID); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("foreign worker must not lease the job, got %v", err)
	}
}

func TestExpiredLeaseIsRedistributed(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	first := testWorker(t, storage, "worker-a")
	second := testWorker(t, storage, "worker-b")
	startParseJob(t, service, domain.JobConfig{
		Name:      "failover",
		Range:     domain.JobRange{From: 500, To: 519},
		Strategy:  "all",
		BlockSize: 10,
	})

	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	lease, err := service.NextWork(ctx, first.ID)
	stop()
	if err != nil {
		t.Fatalf("first worker lease: %v", err)
	}
	if lease.Range == nil {
		t.Fatal("first worker did not receive a range")
	}
	rangeID := lease.Range.ID

	time.Sleep(180 * time.Millisecond)

	ctx, stop = context.WithTimeout(context.Background(), 2*time.Second)
	work, err := service.NextWork(ctx, second.ID)
	stop()
	if err != nil {
		t.Fatalf("second worker lease: %v", err)
	}
	if work.Range == nil || work.Range.ID != rangeID || work.Range.LeasedBy != second.ID {
		t.Fatalf("expected range %d to be redistributed to %d, got %+v", rangeID, second.ID, work.Range)
	}
}

func TestStopKeepsRangeCheckpoint(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	worker := testWorker(t, storage, "worker-a")
	job := startParseJob(t, service, domain.JobConfig{
		Name:      "checkpoint",
		Range:     domain.JobRange{From: 900, To: 929},
		Strategy:  "all",
		BlockSize: 10,
	})

	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	lease, err := service.NextWork(ctx, worker.ID)
	stop()
	if err != nil || lease.Range == nil {
		t.Fatalf("lease range: %v", err)
	}
	if err := service.AdvanceRange(context.Background(), worker.ID, lease.Range.ID, 905); err != nil {
		t.Fatalf("advance range: %v", err)
	}
	if err := service.StopJob(context.Background(), job.ID); err != nil {
		t.Fatalf("stop job: %v", err)
	}

	stored, err := service.GetJobByID(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("load job: %v", err)
	}
	if stored.Status != domain.JobStatusStopped {
		t.Fatalf("expected stopped job, got %s", stored.Status)
	}
	if len(stored.Ranges) != 1 {
		t.Fatalf("expected the checkpoint range to survive stop, got %d ranges", len(stored.Ranges))
	}
	if stored.Ranges[0].NextID != 905 || stored.Ranges[0].LeasedBy != 0 {
		t.Fatalf("expected released checkpoint at 905, got %+v", stored.Ranges[0])
	}
}

func TestTimeLimitStopsJob(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	created := startParseJob(t, service, domain.JobConfig{
		Name:             "time-limit",
		Range:            domain.JobRange{From: 1300, To: 1399},
		Strategy:         "all",
		BlockSize:        10,
		TimeLimitSeconds: 1,
	})
	job, err := service.GetJobByID(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("load job: %v", err)
	}
	job.StartedAt = time.Now().Add(-2 * time.Second)
	if err := storage.SaveJob(context.Background(), &job); err != nil {
		t.Fatalf("save job: %v", err)
	}
	service.signal()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		stored, err := service.GetJobByID(context.Background(), job.ID)
		if err != nil {
			t.Fatalf("load job: %v", err)
		}
		if stored.Status == domain.JobStatusStopped {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("job was not stopped by its time limit")
}
