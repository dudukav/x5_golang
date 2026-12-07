package service

import (
	"context"

	"hw5/internal/model"
)

type Repository interface {
	Create(ctx context.Context, order *model.Order) (*model.Order, error)
	GetByID(ctx context.Context, id int) (*model.Order, error)
	List(ctx context.Context) ([]*model.Order, error)
	ChangeStatus(ctx context.Context, id int, next func(model.Status) (model.StatusChange, error)) (*model.Order, error)
}
