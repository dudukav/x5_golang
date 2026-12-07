package memory

import (
	"context"
	"sort"
	"sync"

	"hw5/internal/model"
)

type Repository struct {
	mu     sync.RWMutex
	orders map[int]*model.Order
	nextID int
}

func New() *Repository {
	return &Repository{
		orders: make(map[int]*model.Order),
		nextID: 1,
	}
}

func (r *Repository) Create(ctx context.Context, order *model.Order) (*model.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	stored := cloneOrder(order)
	stored.ID = r.nextID
	r.nextID++
	r.orders[stored.ID] = stored
	return cloneOrder(stored), nil
}

func (r *Repository) GetByID(ctx context.Context, id int) (*model.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	order, ok := r.orders[id]
	if !ok {
		return nil, model.ErrNotFound
	}

	return cloneOrder(order), nil
}

func (r *Repository) List(ctx context.Context) ([]*model.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	orders := make([]*model.Order, 0, len(r.orders))
	for _, order := range r.orders {
		orders = append(orders, cloneOrder(order))
	}
	sort.Slice(orders, func(i, j int) bool { return orders[i].ID < orders[j].ID })
	return orders, nil
}

func (r *Repository) ChangeStatus(ctx context.Context, id int, next func(model.Status) (model.StatusChange, error)) (*model.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	order, ok := r.orders[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	change, err := next(order.Status)
	if err != nil {
		return nil, err
	}
	order.Status = change.Status
	order.History = append(order.History, change)
	return cloneOrder(order), nil
}

func cloneOrder(order *model.Order) *model.Order {
	cloned := *order
	cloned.Items = append([]model.Item(nil), order.Items...)
	cloned.History = append([]model.StatusChange(nil), order.History...)
	return &cloned
}
