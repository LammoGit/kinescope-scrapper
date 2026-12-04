package services

import (
	"context"
	"coordinator/internal/domain"
	st "coordinator/internal/storage"
	"coordinator/internal/utility"
	"coordinator/pkg/sse"
)

// Errors
var (
	ErrViewStorageUnavailable = utility.NewInternalError("view storage is not configured")
)

// ViewService exposes saved video table views
type ViewService struct {
	storage st.Storage
}

// NewViewService creates a new ViewService
func NewViewService(_ context.Context, _ *sse.Hub, storage st.Storage) (*ViewService, error) {
	if storage == nil {
		return nil, ErrViewStorageUnavailable
	}
	return &ViewService{storage: storage}, nil
}

// GetViews returns every saved view
func (s *ViewService) GetViews(ctx context.Context) ([]domain.SavedView, error) {
	return s.storage.GetViews(ctx)
}

// CreateView stores a new saved view
func (s *ViewService) CreateView(ctx context.Context, view domain.SavedView) (domain.SavedView, error) {
	if err := s.storage.SaveView(ctx, &view); err != nil {
		return domain.SavedView{}, err
	}
	return view, nil
}

// DeleteView removes a saved view
func (s *ViewService) DeleteView(ctx context.Context, id int) error {
	return s.storage.DeleteViewByID(ctx, id)
}
