package services

import (
	"context"
	st "coordinator/internal/storage"
	"net/url"
	"testing"
)

func TestS3PresignKeepsConfiguredHost(t *testing.T) {
	storage, err := NewS3Storage("https://gateway/s3", "access", "secret", "garage", "videos")
	if err != nil {
		t.Fatalf("NewS3Storage: %v", err)
	}

	link, err := storage.DownloadLink("videos", "365")
	if err != nil {
		t.Fatalf("DownloadLink: %v", err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatalf("parse link: %v", err)
	}
	if parsed.Host != "gateway" {
		t.Fatalf("link host = %q, want gateway", parsed.Host)
	}
	if parsed.Path != "/s3/videos/365" {
		t.Fatalf("link path = %q, want /s3/videos/365", parsed.Path)
	}
	if parsed.Query().Get("X-Amz-Signature") == "" {
		t.Fatal("link has no signature")
	}
}

func TestRegisterDiscoveredDeduplicatesSourceURL(t *testing.T) {
	store, err := st.NewStorage()
	if err != nil {
		t.Fatalf("NewStorage: %v", err)
	}
	service, err := NewVideoService(context.Background(), nil, store,
		"https://gateway/s3", "https://gateway/s3", "garage", "videos", "access", "secret")
	if err != nil {
		t.Fatalf("NewVideoService: %v", err)
	}

	const source = "https://kinescope.io/200800100"
	first, created, err := service.RegisterDiscovered(context.Background(), 1, "intro", source, "https://cdn/media.m3u8")
	if err != nil {
		t.Fatalf("first RegisterDiscovered: %v", err)
	}
	if !created {
		t.Fatal("first discovery was not created")
	}

	// A second parse job overlapping the first range must reuse the video.
	second, created, err := service.RegisterDiscovered(context.Background(), 2, "intro", source, "https://cdn/media.m3u8")
	if err != nil {
		t.Fatalf("second RegisterDiscovered: %v", err)
	}
	if created {
		t.Fatal("duplicate source url was created as a new video")
	}
	if second.ID != first.ID {
		t.Fatalf("deduplicated video id = %d, want %d", second.ID, first.ID)
	}

	videos, err := store.GetVideos(context.Background(), 10, 0)
	if err != nil {
		t.Fatalf("GetVideos: %v", err)
	}
	if len(videos) != 1 {
		t.Fatalf("stored videos = %d, want 1", len(videos))
	}

	// Deleting the owning job detaches the video. A new job that discovers the
	// same source reattaches and counts it instead of creating another row.
	if err := store.DetachVideosFromJob(context.Background(), 1); err != nil {
		t.Fatalf("DetachVideosFromJob: %v", err)
	}
	again, created, err := service.RegisterDiscovered(context.Background(), 3, "intro", source, "https://cdn/media.m3u8")
	if err != nil {
		t.Fatalf("third RegisterDiscovered: %v", err)
	}
	if !created {
		t.Fatal("reattached video was not reported as a new find for the job")
	}
	if again.ID != first.ID || again.JobID != 3 {
		t.Fatalf("reattached video = id %d job %d, want id %d job 3", again.ID, again.JobID, first.ID)
	}
}
