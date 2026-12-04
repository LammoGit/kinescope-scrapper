//go:build postgres

package storage

import (
	"context"
	"encoding/json"
	"time"

	"coordinator/internal/domain"
)

const viewColumns = `id, name, filters, created_at`

func scanView(s rowScanner) (domain.SavedView, error) {
	var (
		view       domain.SavedView
		filtersRaw []byte
		createdAt  time.Time
	)

	err := s.Scan(&view.ID, &view.Name, &filtersRaw, &createdAt)
	if err != nil {
		return domain.SavedView{}, err
	}
	if len(filtersRaw) > 0 {
		if err := json.Unmarshal(filtersRaw, &view.Filters); err != nil {
			return domain.SavedView{}, err
		}
	}
	view.CreatedAt = createdAt
	return view, nil
}

func (p *Postgres) SaveView(ctx context.Context, view *domain.SavedView) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	filters, err := jsonBytes(view.Filters)
	if err != nil {
		return err
	}

	if view.ID == 0 {
		var id int
		err := p.db.QueryRowContext(ctx, `
			INSERT INTO saved_views (name, filters) VALUES ($1, $2::jsonb)
			RETURNING id, created_at`,
			view.Name, filters,
		).Scan(&id, &view.CreatedAt)
		if err != nil {
			return err
		}
		view.ID = id
		return nil
	}

	result, err := p.db.ExecContext(ctx, `
		UPDATE saved_views SET name = $2, filters = $3::jsonb WHERE id = $1`,
		view.ID, view.Name, filters,
	)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrViewNotFoundByID
	}
	return nil
}

func (p *Postgres) GetViews(ctx context.Context) ([]domain.SavedView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	rows, err := p.db.QueryContext(ctx, `SELECT `+viewColumns+` FROM saved_views ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	views := []domain.SavedView{}
	for rows.Next() {
		view, err := scanView(rows)
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	return views, rows.Err()
}

func (p *Postgres) GetViewByID(ctx context.Context, id int) (domain.SavedView, error) {
	if err := ctx.Err(); err != nil {
		return domain.SavedView{}, err
	}

	view, err := scanView(p.db.QueryRowContext(ctx,
		`SELECT `+viewColumns+` FROM saved_views WHERE id = $1`, id))
	return view, withNotFound(err, ErrViewNotFoundByID)
}

func (p *Postgres) DeleteViewByID(ctx context.Context, id int) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	result, err := p.db.ExecContext(ctx, `DELETE FROM saved_views WHERE id = $1`, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrViewNotFoundByID
	}
	return nil
}
