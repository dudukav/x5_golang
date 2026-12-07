package transport

import (
	"context"

	"hw5/internal/model"
)

type OrderService interface {
	Create(ctx context.Context, order *model.Order) (*model.Order, error)
	GetByID(ctx context.Context, id int) (*model.Order, error)
	List(ctx context.Context) ([]*model.Order, error)
	UpdateStatus(ctx context.Context, id int, status model.Status) (*model.Order, error)
	History(ctx context.Context, id int) ([]model.StatusChange, error)
}
