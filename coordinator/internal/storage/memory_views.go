//go:build !postgres

package storage

import (
	"context"
	"coordinator/internal/domain"
	"sync"
)

// Won't compile if *SavedViewRepository doesn't implement ISavedViewRepository.
var _ domain.ISavedViewRepository = &SavedViewRepository{}

// SavedViewRepository is an in-memory saved view store
type SavedViewRepository struct {
	views  map[int]domain.SavedView
	nextID int
	mu     sync.RWMutex
}

// NewSavedViewRepository creates a new SavedViewRepository
func NewSavedViewRepository() *SavedViewRepository {
	return &SavedViewRepository{
		views:  make(map[int]domain.SavedView),
		nextID: 1,
	}
}

// SaveView adds a new view if id is 0 and updates otherwise
func (r *SavedViewRepository) SaveView(ctx context.Context, view *domain.SavedView) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if view.ID == 0 {
		view.ID = r.nextID
		r.nextID++
	} else if _, ok := r.views[view.ID]; !ok {
		return ErrViewNotFoundByID
	}

	r.views[view.ID] = view.Clone()
	return nil
}

// GetViews returns every saved view ordered by identifier
func (r *SavedViewRepository) GetViews(ctx context.Context) ([]domain.SavedView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	res := make([]domain.SavedView, 0, len(r.views))
	for id := 1; id < r.nextID; id++ {
		if view, ok := r.views[id]; ok {
			res = append(res, view)
		}
	}
	return res, nil
}

// GetViewByID returns a saved view by its identifier
func (r *SavedViewRepository) GetViewByID(ctx context.Context, id int) (domain.SavedView, error) {
	if err := ctx.Err(); err != nil {
		return domain.SavedView{}, err
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	view, ok := r.views[id]
	if !ok {
		return view, ErrViewNotFoundByID
	}
	return view, nil
}

// DeleteViewByID removes a saved view
func (r *SavedViewRepository) DeleteViewByID(ctx context.Context, id int) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.views[id]; !ok {
		return ErrViewNotFoundByID
	}
	delete(r.views, id)
	return nil
}
