//go:build postgres

package storage

import (
	"context"

	"coordinator/internal/domain"
)

const videoColumns = `
	id, job_id, title, source_url, download_url, found_at, downloaded_at,
	file_size, mime_type, status, bucket_name, object_key, checksum,
	server_name, local_path, thumbnail_object_key`

func scanVideo(s rowScanner) (domain.Video, error) {
	var v domain.Video
	err := s.Scan(
		&v.ID, &v.JobID, &v.Metadata.Title, &v.Metadata.SourceURL,
		&v.Metadata.DownloadURL, &v.Metadata.FoundAt, &v.Metadata.DownloadedAt,
		&v.Metadata.FileSize, &v.Metadata.MimeType, &v.Metadata.Status,
		&v.StorageMetadata.BucketName, &v.StorageMetadata.ObjectKey,
		&v.StorageMetadata.Checksum, &v.StorageMetadata.ServerName,
		&v.StorageMetadata.LocalPath, &v.StorageMetadata.ThumbnailKey,
	)
	return v, err
}

func (p *Postgres) AddVideo(ctx context.Context, video *domain.Video) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	err := p.db.QueryRowContext(ctx, `
		INSERT INTO videos (
			job_id, title, source_url, download_url, found_at, downloaded_at,
			file_size, mime_type, status, bucket_name, object_key, checksum,
			server_name, local_path, thumbnail_object_key
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		RETURNING id`,
		video.JobID, video.Metadata.Title, video.Metadata.SourceURL,
		video.Metadata.DownloadURL, video.Metadata.FoundAt, video.Metadata.DownloadedAt,
		video.Metadata.FileSize, video.Metadata.MimeType, video.Metadata.Status,
		video.StorageMetadata.BucketName, video.StorageMetadata.ObjectKey,
		video.StorageMetadata.Checksum, video.StorageMetadata.ServerName,
		video.StorageMetadata.LocalPath, video.StorageMetadata.ThumbnailKey,
	).Scan(&video.ID)
	return err
}

// UpdateVideo replaces an existing video
func (p *Postgres) UpdateVideo(ctx context.Context, video *domain.Video) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	result, err := p.db.ExecContext(ctx, `
		UPDATE videos SET
			job_id = $2, title = $3, source_url = $4, download_url = $5,
			found_at = $6, downloaded_at = $7, file_size = $8, mime_type = $9,
			status = $10, bucket_name = $11, object_key = $12, checksum = $13,
			server_name = $14, local_path = $15, thumbnail_object_key = $16
		WHERE id = $1`,
		video.ID, video.JobID, video.Metadata.Title, video.Metadata.SourceURL,
		video.Metadata.DownloadURL, video.Metadata.FoundAt, video.Metadata.DownloadedAt,
		video.Metadata.FileSize, video.Metadata.MimeType, video.Metadata.Status,
		video.StorageMetadata.BucketName, video.StorageMetadata.ObjectKey,
		video.StorageMetadata.Checksum, video.StorageMetadata.ServerName,
		video.StorageMetadata.LocalPath, video.StorageMetadata.ThumbnailKey,
	)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrVideoNotFoundByID
	}
	return nil
}

func (p *Postgres) GetVideos(ctx context.Context, limit, offset int) ([]domain.Video, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 || offset < 0 {
		return []domain.Video{}, nil
	}

	return p.queryVideos(ctx,
		`SELECT `+videoColumns+` FROM videos ORDER BY id LIMIT $1 OFFSET $2`,
		limit, offset,
	)
}

func (p *Postgres) GetVideoByID(ctx context.Context, id int) (domain.Video, error) {
	if err := ctx.Err(); err != nil {
		return domain.Video{}, err
	}

	video, err := scanVideo(p.db.QueryRowContext(ctx, `SELECT `+videoColumns+` FROM videos WHERE id = $1`, id))
	return video, withNotFound(err, ErrVideoNotFoundByID)
}

func (p *Postgres) GetVideosByJobID(ctx context.Context, jobID int) ([]domain.Video, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return p.queryVideos(ctx,
		`SELECT `+videoColumns+` FROM videos WHERE job_id = $1 ORDER BY id`,
		jobID,
	)
}

// GetVideoBySourceURL returns the oldest video recorded for a source page.
// Discovery uses it to avoid creating a second row for an identifier that was
// already scraped by another job.
func (p *Postgres) GetVideoBySourceURL(ctx context.Context, sourceURL string) (domain.Video, error) {
	if err := ctx.Err(); err != nil {
		return domain.Video{}, err
	}

	video, err := scanVideo(p.db.QueryRowContext(ctx,
		`SELECT `+videoColumns+` FROM videos WHERE source_url = $1 ORDER BY id LIMIT 1`,
		sourceURL,
	))
	return video, withNotFound(err, ErrVideoNotFoundByID)
}

// DetachVideosFromJob keeps downloaded media after its job is removed. The
// rows stay in the global video library under the "no job" marker (0).
func (p *Postgres) DetachVideosFromJob(ctx context.Context, jobID int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if jobID <= 0 {
		return nil
	}

	_, err := p.db.ExecContext(ctx, `UPDATE videos SET job_id = 0 WHERE job_id = $1`, jobID)
	return err
}

func (p *Postgres) DeleteVideoByID(ctx context.Context, id int) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	result, err := p.db.ExecContext(ctx, `DELETE FROM videos WHERE id = $1`, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrVideoNotFoundByID
	}
	return nil
}

func (p *Postgres) DeleteVideosByIDs(ctx context.Context, ids []int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}

	values := make([]int64, 0, len(ids))
	for _, id := range ids {
		values = append(values, int64(id))
	}

	_, err := p.db.ExecContext(ctx, `DELETE FROM videos WHERE id = ANY($1::bigint[])`, values)
	return err
}

func (p *Postgres) GetVideosByQuery(ctx context.Context, query string, limit, offset int) ([]domain.Video, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 || offset < 0 {
		return []domain.Video{}, nil
	}

	return p.queryVideos(ctx, `
		SELECT `+videoColumns+`
		FROM videos
		WHERE strpos(title, $1) > 0
		ORDER BY id
		LIMIT $2 OFFSET $3`,
		query, limit, offset,
	)
}

func (p *Postgres) queryVideos(ctx context.Context, query string, args ...any) ([]domain.Video, error) {
	rows, err := p.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	videos := []domain.Video{}
	for rows.Next() {
		video, err := scanVideo(rows)
		if err != nil {
			return nil, err
		}
		videos = append(videos, video)
	}
	return videos, rows.Err()
}
