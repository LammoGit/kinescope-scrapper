package domain

import (
	"context"
	"time"
)

// ISavedViewRepository stores saved video table views
type ISavedViewRepository interface {
	SaveView(ctx context.Context, view *SavedView) error
	GetViews(ctx context.Context) ([]SavedView, error)
	GetViewByID(ctx context.Context, id int) (SavedView, error)
	DeleteViewByID(ctx context.Context, id int) error
}

// ViewFilters is the set of filters a saved view restores
type ViewFilters struct {
	Query  string `json:"q" form:"q" binding:"omitempty"`
	Status string `json:"status" form:"status" binding:"omitempty"`
	Server string `json:"server" form:"server" binding:"omitempty"`
	Sort   string `json:"sort" form:"sort" binding:"omitempty"`
}

// SavedView is a named set of video table filters
type SavedView struct {
	ID        int         `json:"id" form:"id" binding:"omitempty,min=1"`
	Name      string      `json:"name" form:"name" binding:"required,min=1,max=80"`
	Filters   ViewFilters `json:"filters" form:"filters" binding:"required"`
	CreatedAt time.Time   `json:"created_at" form:"created_at" binding:"omitempty"`
}

// Clone creates a deep-copy of the calling SavedView
func (v SavedView) Clone() SavedView {
	return v
}
