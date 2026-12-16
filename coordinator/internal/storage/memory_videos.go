//go:build !postgres

package storage

import (
	"context"
	"coordinator/internal/domain"
	"strings"
	"sync"
)

// Won't compile if *VideoRepository doesn't implement IVideoRepository
var _ domain.IVideoRepository = &VideoRepository{}

// VideoRepository is an in-memory video store
type VideoRepository struct {
	videos map[int]domain.Video
	nextID int
	mu     sync.RWMutex
}

// NewVideoRepository creates a new VideoRepository
func NewVideoRepository() *VideoRepository {
	return &VideoRepository{
		videos: make(map[int]domain.Video),
		nextID: 1,
	}
}

// AddVideo stores a video
func (vr *VideoRepository) AddVideo(ctx context.Context, video *domain.Video) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	vr.mu.Lock()
	defer vr.mu.Unlock()

	video.ID = vr.nextID
	vr.nextID++
	vr.videos[video.ID] = video.Clone()
	return nil
}

// UpdateVideo replaces an existing video
func (vr *VideoRepository) UpdateVideo(ctx context.Context, video *domain.Video) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	vr.mu.Lock()
	defer vr.mu.Unlock()

	if _, ok := vr.videos[video.ID]; !ok {
		return ErrVideoNotFoundByID
	}
	vr.videos[video.ID] = video.Clone()
	return nil
}

// GetVideos returns stored videos
func (vr *VideoRepository) GetVideos(ctx context.Context, limit, offset int) ([]domain.Video, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	vr.mu.RLock()
	defer vr.mu.RUnlock()

	if limit <= 0 || offset < 0 || offset >= len(vr.videos) {
		return []domain.Video{}, nil
	}

	res := make([]domain.Video, 0, min(limit, len(vr.videos)-offset))

	for i := 0; i < vr.nextID; i++ {
		video, ok := vr.videos[i]
		if !ok {
			continue
		}

		if offset > 0 {
			offset--
			continue
		}

		res = append(res, video)
		limit -= 1
		if limit <= 0 {
			break
		}
	}
	return res, nil
}

// GetVideoByID returns a video by its identifier
func (vr *VideoRepository) GetVideoByID(ctx context.Context, id int) (domain.Video, error) {
	if err := ctx.Err(); err != nil {
		return domain.Video{}, err
	}

	vr.mu.RLock()
	defer vr.mu.RUnlock()

	video, ok := vr.videos[id]
	if !ok {
		return video, ErrVideoNotFoundByID
	}
	return video, nil
}

// GetVideosByJobID returns every video belonging to a job
func (vr *VideoRepository) GetVideosByJobID(ctx context.Context, jobID int) ([]domain.Video, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	vr.mu.RLock()
	defer vr.mu.RUnlock()

	var res []domain.Video
	for _, video := range vr.videos {
		if video.JobID == jobID {
			res = append(res, video)
		}
	}
	return res, nil
}

// GetVideoBySourceURL returns the oldest video recorded for a source page.
func (vr *VideoRepository) GetVideoBySourceURL(ctx context.Context, sourceURL string) (domain.Video, error) {
	if err := ctx.Err(); err != nil {
		return domain.Video{}, err
	}

	vr.mu.RLock()
	defer vr.mu.RUnlock()

	var found domain.Video
	ok := false
	for _, video := range vr.videos {
		if video.Metadata.SourceURL != sourceURL {
			continue
		}
		if !ok || video.ID < found.ID {
			found = video
			ok = true
		}
	}
	if !ok {
		return domain.Video{}, ErrVideoNotFoundByID
	}
	return found, nil
}

// DetachVideosFromJob keeps downloaded media after its job is removed.
func (vr *VideoRepository) DetachVideosFromJob(ctx context.Context, jobID int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if jobID <= 0 {
		return nil
	}

	vr.mu.Lock()
	defer vr.mu.Unlock()

	for id, video := range vr.videos {
		if video.JobID != jobID {
			continue
		}
		video.JobID = 0
		vr.videos[id] = video
	}
	return nil
}

// DeleteVideoByID removes a video by its identifier
func (vr *VideoRepository) DeleteVideoByID(ctx context.Context, id int) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	vr.mu.Lock()
	defer vr.mu.Unlock()

	if _, ok := vr.videos[id]; !ok {
		return ErrVideoNotFoundByID
	}
	delete(vr.videos, id)
	return nil
}

// DeleteVideosByIDs removes every video with one of the given identifiers
func (vr *VideoRepository) DeleteVideosByIDs(ctx context.Context, ids []int) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	vr.mu.Lock()
	defer vr.mu.Unlock()

	for _, id := range ids {
		delete(vr.videos, id)
	}
	return nil
}

// GetVideosByQuery returns videos by user query with given limit and offset
func (vr *VideoRepository) GetVideosByQuery(ctx context.Context, query string, limit, offset int) ([]domain.Video, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var res []domain.Video
	for _, v := range vr.videos {
		if strings.Contains(v.Metadata.Title, query) {
			if offset > 0 {
				offset -= 1
				continue
			}

			res = append(res, v)

			limit -= 1
			if limit <= 0 {
				break
			}
		}
	}
	return res, nil
}
