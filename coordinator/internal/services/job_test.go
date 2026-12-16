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

func TestEnsureDownloadIsIdempotent(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	testWorker(t, storage, "downloader")
	video := domain.Video{
		Metadata: domain.VideoMetadata{
			Title:       "discovered",
			SourceURL:   "https://kinescope.io/200501",
			DownloadURL: "https://cdn.example/200501.m3u8",
			FoundAt:     time.Now(),
			MimeType:    "application/vnd.apple.mpegurl",
			Status:      "found",
		},
	}
	if err := storage.AddVideo(context.Background(), &video); err != nil {
		t.Fatalf("add video: %v", err)
	}

	queued, err := service.EnsureDownload(context.Background(), video)
	if err != nil {
		t.Fatalf("ensure download: %v", err)
	}
	if !queued {
		t.Fatal("expected the first discovery to queue a download")
	}

	queued, err = service.EnsureDownload(context.Background(), video)
	if err != nil {
		t.Fatalf("ensure download again: %v", err)
	}
	if queued {
		t.Fatal("an active download job must not be duplicated")
	}

	jobs, err := service.storage.GetJobs(context.Background())
	if err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	count := 0
	for _, job := range jobs {
		if job.IsDownload() {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected exactly one download job, got %d", count)
	}
}

func TestEnsureDownloadStaysPausedForNewVideos(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	worker := testWorker(t, storage, "paused-downloader")
	addVideo := func(source string) domain.Video {
		t.Helper()
		video := domain.Video{
			Metadata: domain.VideoMetadata{
				Title:       source,
				SourceURL:   "https://kinescope.io/" + source,
				DownloadURL: "https://cdn.example/" + source + ".m3u8",
				FoundAt:     time.Now(),
				MimeType:    "application/vnd.apple.mpegurl",
				Status:      "found",
			},
		}
		if err := storage.AddVideo(context.Background(), &video); err != nil {
			t.Fatalf("add video: %v", err)
		}
		return video
	}

	first := addVideo("200601")
	if queued, err := service.EnsureDownload(context.Background(), first); err != nil || !queued {
		t.Fatalf("queue first video: queued=%v err=%v", queued, err)
	}
	jobs, err := service.GetJobs(context.Background())
	if err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("expected one download job, got %d", len(jobs))
	}
	firstJobID := jobs[0].ID
	if err := service.PauseJob(context.Background(), firstJobID); err != nil {
		t.Fatalf("pause download: %v", err)
	}

	second := addVideo("200602")
	queued, err := service.EnsureDownload(context.Background(), second)
	if err != nil {
		t.Fatalf("ensure second download: %v", err)
	}
	if !queued {
		t.Fatal("expected the newly discovered video to queue while downloads are paused")
	}

	jobs, err = service.GetJobs(context.Background())
	if err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	var secondJob domain.Job
	for _, job := range jobs {
		if job.IsDownload() && len(job.Config.Items) == 1 && job.Config.Items[0].VideoID == second.ID {
			secondJob = job
		}
	}
	if secondJob.ID == 0 {
		t.Fatal("expected a download job for the newly discovered video")
	}
	if secondJob.Status != domain.JobStatusPaused || !secondJob.Paused {
		t.Fatalf("expected new download job to stay paused, got status=%s paused=%v", secondJob.Status, secondJob.Paused)
	}

	// Rediscovering the same video must not duplicate its paused job.
	queued, err = service.EnsureDownload(context.Background(), second)
	if err != nil {
		t.Fatalf("ensure duplicate download: %v", err)
	}
	if queued {
		t.Fatal("a paused job must keep owning the video and prevent duplicates")
	}

	ctx, stop := context.WithTimeout(context.Background(), 150*time.Millisecond)
	work, err := service.NextWork(ctx, worker.ID)
	stop()
	if err == nil {
		t.Fatalf("paused download job must not lease work, got %+v", work)
	}

	if err := service.ResumeJob(context.Background(), secondJob.ID); err != nil {
		t.Fatalf("resume download: %v", err)
	}
	ctx, stop = context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	work, err = service.NextWork(ctx, worker.ID)
	if err != nil {
		t.Fatalf("next work after resume: %v", err)
	}
	if work.Kind != "download" || work.Video == nil || work.Video.ID != second.ID {
		t.Fatalf("expected resumed video as work, got %+v", work)
	}
}

func TestNextDownloadWorksWhileParseRangeIsLeased(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	worker := testWorker(t, storage, "parallel-downloader")
	startParseJob(t, service, domain.JobConfig{
		Name:      "active-parse",
		Range:     domain.JobRange{From: 4000, To: 4099},
		Strategy:  "all",
		BlockSize: 10,
	})

	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	lease, err := service.NextWork(ctx, worker.ID)
	stop()
	if err != nil || lease.Range == nil {
		t.Fatalf("lease parse range: %v work=%+v", err, lease)
	}

	video := domain.Video{
		Metadata: domain.VideoMetadata{
			Title:       "during-search",
			SourceURL:   "https://kinescope.io/400001",
			DownloadURL: "https://cdn.example/400001.m3u8",
			FoundAt:     time.Now(),
			MimeType:    "application/vnd.apple.mpegurl",
			Status:      "found",
		},
	}
	if err := storage.AddVideo(context.Background(), &video); err != nil {
		t.Fatalf("add video: %v", err)
	}

	downloadCtx, cancelDownload := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelDownload()
	type outcome struct {
		work WorkAssignment
		ok   bool
		err  error
	}
	got := make(chan outcome, 1)
	go func() {
		work, ok, err := service.NextDownload(downloadCtx, worker.ID)
		got <- outcome{work, ok, err}
	}()
	time.Sleep(50 * time.Millisecond)
	if _, err := service.EnsureDownload(context.Background(), video); err != nil {
		t.Fatalf("ensure download during parse: %v", err)
	}

	select {
	case res := <-got:
		if res.err != nil || !res.ok {
			t.Fatalf("next download during parse: ok=%v err=%v", res.ok, res.err)
		}
		if res.work.Kind != "download" || res.work.Video == nil || res.work.Video.ID != video.ID {
			t.Fatalf("unexpected work while parse range leased: %+v", res.work)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("download work was not handed out while parse range was active")
	}
}

func TestBulkDownloadActionsPauseResumeStop(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	first := service.startDownloadForTest(t, storage, "bulk-a", "300001")
	second := service.startDownloadForTest(t, storage, "bulk-b", "300002")

	count, err := service.BulkDownloadAction(context.Background(), "pause")
	if err != nil {
		t.Fatalf("bulk pause: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 paused jobs, got %d", count)
	}
	for _, id := range []int{first, second} {
		job, err := service.GetJobByID(context.Background(), id)
		if err != nil {
			t.Fatalf("load job %d: %v", id, err)
		}
		if job.Status != domain.JobStatusPaused || !job.Paused {
			t.Fatalf("job %d should be paused, got status=%s paused=%v", id, job.Status, job.Paused)
		}
	}
	count, err = service.BulkDownloadAction(context.Background(), "resume")
	if err != nil {
		t.Fatalf("bulk resume: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 resumed jobs, got %d", count)
	}
	count, err = service.BulkDownloadAction(context.Background(), "stop")
	if err != nil {
		t.Fatalf("bulk stop: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 stopped jobs, got %d", count)
	}
	if _, err := service.BulkDownloadAction(context.Background(), "invalid"); err == nil {
		t.Fatal("expected invalid bulk action to fail")
	}
}

func (s *JobService) startDownloadForTest(t *testing.T, storage st.Storage, source, title string) int {
	t.Helper()
	video := domain.Video{
		Metadata: domain.VideoMetadata{
			Title:       title,
			SourceURL:   "https://kinescope.io/" + source,
			DownloadURL: "https://cdn.example/" + source + ".m3u8",
			FoundAt:     time.Now(),
			MimeType:    "application/vnd.apple.mpegurl",
			Status:      "found",
		},
	}
	if err := storage.AddVideo(context.Background(), &video); err != nil {
		t.Fatalf("add video: %v", err)
	}
	if _, err := s.EnsureDownload(context.Background(), video); err != nil {
		t.Fatalf("ensure download: %v", err)
	}
	jobs, err := s.GetJobs(context.Background())
	if err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	for _, job := range jobs {
		if job.IsDownload() && len(job.Config.Items) == 1 && job.Config.Items[0].VideoID == video.ID {
			return job.ID
		}
	}
	t.Fatalf("download job for video %d not found", video.ID)
	return 0
}

func TestRemoveVideoItemsPrunesDeletedVideos(t *testing.T) {
	service, _, cancel := newTestJobService(t)
	defer cancel()

	job, err := service.CreateJob(context.Background(), domain.JobConfig{
		Name: "downloads",
		Type: domain.JobTypeDownload,
		Items: []domain.JobItem{
			{VideoID: 101, Status: "done"},
			{VideoID: 202, Status: "pending"},
		},
	})
	if err != nil {
		t.Fatalf("create job: %v", err)
	}

	if err := service.RemoveVideoItems(context.Background(), []int{101}); err != nil {
		t.Fatalf("remove video: %v", err)
	}
	updated, err := service.GetJobByID(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	if len(updated.Config.Items) != 1 || updated.Config.Items[0].VideoID != 202 {
		t.Fatalf("items after prune = %+v, want only video 202", updated.Config.Items)
	}

	if err := service.RemoveVideoItems(context.Background(), []int{202}); err != nil {
		t.Fatalf("remove last video: %v", err)
	}
	if _, err := service.GetJobByID(context.Background(), job.ID); err == nil {
		t.Fatal("download job without items was not deleted")
	}
}

func TestDeleteJobKeepsDownloadedVideos(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	job, err := service.CreateJob(context.Background(), domain.JobConfig{
		Name:  "parse",
		Type:  domain.JobTypeParse,
		Range: domain.JobRange{From: 1, To: 10},
	})
	if err != nil {
		t.Fatalf("create job: %v", err)
	}

	video := domain.Video{
		JobID: job.ID,
		Metadata: domain.VideoMetadata{
			Title:       "kept",
			SourceURL:   "https://kinescope.io/300001",
			DownloadURL: "https://cdn.example/300001.m3u8",
			FoundAt:     time.Now(),
			MimeType:    "video/mp4",
			Status:      "done",
		},
		StorageMetadata: domain.VideoStorageMetadata{BucketName: "videos", ObjectKey: "300001"},
	}
	if err := storage.AddVideo(context.Background(), &video); err != nil {
		t.Fatalf("add video: %v", err)
	}

	if err := service.DeleteJob(context.Background(), job.ID); err != nil {
		t.Fatalf("delete job: %v", err)
	}
	if _, err := service.GetJobByID(context.Background(), job.ID); err == nil {
		t.Fatal("job still exists after delete")
	}

	kept, err := storage.GetVideoByID(context.Background(), video.ID)
	if err != nil {
		t.Fatalf("video was removed with its job: %v", err)
	}
	if kept.JobID != 0 {
		t.Fatalf("video job id = %d, want 0 (detached)", kept.JobID)
	}
	if kept.StorageMetadata.ObjectKey != "300001" {
		t.Fatalf("video storage key changed: %+v", kept.StorageMetadata)
	}
}

func TestEnsureDownloadSkipsStoredVideo(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	video := domain.Video{
		Metadata: domain.VideoMetadata{
			Title:       "stored",
			SourceURL:   "https://kinescope.io/200502",
			DownloadURL: "https://cdn.example/200502.m3u8",
			FoundAt:     time.Now(),
			MimeType:    "video/mp4",
			Status:      "done",
		},
		StorageMetadata: domain.VideoStorageMetadata{BucketName: "videos", ObjectKey: "200502"},
	}
	if err := storage.AddVideo(context.Background(), &video); err != nil {
		t.Fatalf("add video: %v", err)
	}

	queued, err := service.EnsureDownload(context.Background(), video)
	if err != nil {
		t.Fatalf("ensure download: %v", err)
	}
	if queued {
		t.Fatal("a stored video must not be queued again")
	}
}

func TestEnsureDownloadSkipsMissingVideo(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	video := domain.Video{
		Metadata: domain.VideoMetadata{
			Title:       "gone",
			SourceURL:   "https://kinescope.io/200504",
			DownloadURL: "https://cdn.example/200504.m3u8",
			FoundAt:     time.Now(),
			MimeType:    "video/mp4",
			Status:      "missing",
		},
	}
	if err := storage.AddVideo(context.Background(), &video); err != nil {
		t.Fatalf("add video: %v", err)
	}

	queued, err := service.EnsureDownload(context.Background(), video)
	if err != nil {
		t.Fatalf("ensure download: %v", err)
	}
	if queued {
		t.Fatal("a video known to be missing must not be queued again")
	}
}

func TestAllStrategyIncludesWorkerRegisteredLater(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	job := startParseJob(t, service, domain.JobConfig{
		Name:      "late-worker",
		Range:     domain.JobRange{From: 2000, To: 2099},
		Strategy:  "all",
		BlockSize: 10,
	})
	if len(job.Workers) != 0 {
		t.Fatalf("all-worker job must not pin a snapshot of workers, got %v", job.Workers)
	}

	// Register a worker only after the job already exists.
	late := testWorker(t, storage, "worker-late")

	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	work, err := service.NextWork(ctx, late.ID)
	if err != nil {
		t.Fatalf("late worker did not receive work: %v", err)
	}
	if work.Range == nil || work.JobID != job.ID {
		t.Fatalf("expected a range from job %d, got %+v", job.ID, work)
	}

	stored, err := service.GetJobByID(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("load job: %v", err)
	}
	if len(stored.Ranges) != 1 || stored.Ranges[0].LeasedBy != late.ID {
		t.Fatalf("expected the range to be leased by the late worker, got %+v", stored.Ranges)
	}
}

func TestEnqueueDownloadStartsImmediately(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	worker := testWorker(t, storage, "downloader")
	video := domain.Video{
		Metadata: domain.VideoMetadata{
			Title:       "discovered",
			SourceURL:   "https://kinescope.io/200500",
			DownloadURL: "https://cdn.example/200500.m3u8",
			FoundAt:     time.Now(),
			MimeType:    "application/vnd.apple.mpegurl",
			Status:      "found",
		},
	}
	if err := storage.AddVideo(context.Background(), &video); err != nil {
		t.Fatalf("add video: %v", err)
	}

	job, err := service.EnqueueDownload(context.Background(), video.ID, "")
	if err != nil {
		t.Fatalf("enqueue download: %v", err)
	}
	if job.Status != domain.JobStatusRunning {
		t.Fatalf("expected an immediately running download job, got %s", job.Status)
	}
	if !job.IsDownload() || len(job.Config.Items) != 1 || job.Config.Items[0].VideoID != video.ID {
		t.Fatalf("unexpected download job: %+v", job)
	}

	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	work, err := service.NextWork(ctx, worker.ID)
	if err != nil {
		t.Fatalf("next work: %v", err)
	}
	if work.Kind != "download" || work.Video == nil || work.Video.ID != video.ID {
		t.Fatalf("expected the discovered video as work, got %+v", work)
	}
}

func TestReportDownloadProgressUpdatesClaimedItem(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	worker := testWorker(t, storage, "progress")
	video := domain.Video{
		Metadata: domain.VideoMetadata{
			Title:       "growing",
			SourceURL:   "https://kinescope.io/200504",
			DownloadURL: "https://cdn.example/200504.m3u8",
			FoundAt:     time.Now(),
			MimeType:    "application/vnd.apple.mpegurl",
			Status:      "found",
		},
	}
	if err := storage.AddVideo(context.Background(), &video); err != nil {
		t.Fatalf("add video: %v", err)
	}
	job, err := service.EnqueueDownload(context.Background(), video.ID, "")
	if err != nil {
		t.Fatalf("enqueue download: %v", err)
	}

	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	if _, err := service.NextWork(ctx, worker.ID); err != nil {
		t.Fatalf("claim work: %v", err)
	}
	if err := service.ReportDownloadProgress(context.Background(), worker.ID, video.ID, 4096, 1024); err != nil {
		t.Fatalf("report progress: %v", err)
	}

	stored, err := service.GetJobByID(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("load job: %v", err)
	}
	item := stored.Config.Items[0]
	if item.Status != "downloading" || item.Bytes != 4096 || item.Speed != 1024 || item.ServerID != worker.ID {
		t.Fatalf("unexpected progress item: %+v", item)
	}
}

func TestCreateJobStartsImmediately(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	testWorker(t, storage, "worker-start")
	job, err := service.CreateJob(context.Background(), domain.JobConfig{
		Name:     "immediate",
		Type:     domain.JobTypeParse,
		Range:    domain.JobRange{From: 1, To: 10},
		Strategy: "all",
	})
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	if job.Status != domain.JobStatusRunning {
		t.Fatalf("a created job must start right away, got %s", job.Status)
	}
	if job.StartedAt.IsZero() {
		t.Fatal("expected started_at to be set on creation")
	}
}

func TestSkipDownloadItemMarksMissingWithoutWarning(t *testing.T) {
	service, storage, cancel := newTestJobService(t)
	defer cancel()

	worker := testWorker(t, storage, "skipper")
	video := domain.Video{
		Metadata: domain.VideoMetadata{
			Title:       "gone",
			SourceURL:   "https://kinescope.io/200503",
			DownloadURL: "https://cdn.example/200503.m3u8",
			FoundAt:     time.Now(),
			MimeType:    "application/vnd.apple.mpegurl",
			Status:      "found",
		},
	}
	if err := storage.AddVideo(context.Background(), &video); err != nil {
		t.Fatalf("add video: %v", err)
	}
	job, err := service.EnqueueDownload(context.Background(), video.ID, "")
	if err != nil {
		t.Fatalf("enqueue download: %v", err)
	}

	if err := service.SkipDownloadItem(context.Background(), worker.ID, video.ID, "HTTP 404"); err != nil {
		t.Fatalf("skip download item: %v", err)
	}
	stored, err := service.GetJobByID(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("load job: %v", err)
	}
	if stored.Config.Items[0].Status != "missing" {
		t.Fatalf("expected a missing item, got %q", stored.Config.Items[0].Status)
	}
	if stored.Status != domain.JobStatusCompleted {
		t.Fatalf("expected the job to complete, got %s", stored.Status)
	}
	events, err := storage.GetEvents(context.Background())
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	missing := false
	for _, event := range events {
		if event.Result == "missing" {
			missing = true
			if event.Level != domain.EventLevelInfo {
				t.Fatalf("missing media must not be a warning, got %+v", event)
			}
		}
	}
	if !missing {
		t.Fatal("expected a missing event")
	}
}
