package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"hw5/internal/model"
)

var (
	ErrInvalidOrder            = errors.New("invalid order")
	ErrInvalidStatusTransition = errors.New("status transition is not allowed")
)

type Service struct {
	repository Repository
	now        func() time.Time
}

func New(repository Repository) *Service {
	return &Service{
		repository: repository,
		now:        time.Now,
	}
}

func (s *Service) Create(ctx context.Context, order *model.Order) (*model.Order, error) {
	if err := validateOrder(order); err != nil {
		return nil, err
	}

	totalPrice, err := calculateTotal(order.Items)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()
	orderToCreate := *order
	orderToCreate.ID = 0
	orderToCreate.Status = model.StatusNew
	orderToCreate.TotalPrice = totalPrice
	orderToCreate.CreatedAt = now
	orderToCreate.History = []model.StatusChange{{Status: model.StatusNew, ChangedAt: now}}

	created, err := s.repository.Create(ctx, &orderToCreate)
	if err != nil {
		return nil, fmt.Errorf("create order: %w", err)
	}
	return created, nil
}

func (s *Service) GetByID(ctx context.Context, id int) (*model.Order, error) {
	if err := validateID(id); err != nil {
		return nil, err
	}

	order, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get order %d: %w", id, err)
	}
	return order, nil
}

func (s *Service) List(ctx context.Context) ([]*model.Order, error) {
	orders, err := s.repository.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list orders: %w", err)
	}
	return orders, nil
}

func (s *Service) UpdateStatus(ctx context.Context, id int, status model.Status) (*model.Order, error) {
	if err := validateID(id); err != nil {
		return nil, err
	}
	if !model.IsValidStatus(status) {
		return nil, fmt.Errorf("%w: unknown status %q", ErrInvalidOrder, status)
	}

	updated, err := s.repository.ChangeStatus(ctx, id, func(current model.Status) (model.StatusChange, error) {
		if !canTransition(current, status) {
			return model.StatusChange{}, fmt.Errorf("%w: %s -> %s", ErrInvalidStatusTransition, current, status)
		}
		return model.StatusChange{Status: status, ChangedAt: s.now().UTC()}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("update order %d status: %w", id, err)
	}
	return updated, nil
}

func (s *Service) History(ctx context.Context, id int) ([]model.StatusChange, error) {
	order, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return append([]model.StatusChange(nil), order.History...), nil
}

func validateOrder(order *model.Order) error {
	if order == nil {
		return fmt.Errorf("%w: order is nil", ErrInvalidOrder)
	}
	if len(order.Items) == 0 {
		return fmt.Errorf("%w: items are empty", ErrInvalidOrder)
	}
	for i, item := range order.Items {
		if strings.TrimSpace(item.Name) == "" {
			return fmt.Errorf("%w: item %d name is empty", ErrInvalidOrder, i)
		}
		if item.Quantity <= 0 {
			return fmt.Errorf("%w: item %d quantity must be positive", ErrInvalidOrder, i)
		}
		if item.Price <= 0 {
			return fmt.Errorf("%w: item %d price must be positive", ErrInvalidOrder, i)
		}
	}
	return nil
}

func calculateTotal(items []model.Item) (int64, error) {
	var total int64
	for i, item := range items {
		if item.Price > math.MaxInt64/item.Quantity || total > math.MaxInt64-item.Price*item.Quantity {
			return 0, fmt.Errorf("%w: item %d makes total price overflow", ErrInvalidOrder, i)
		}
		total += item.Price * item.Quantity
	}
	return total, nil
}

func canTransition(from, to model.Status) bool {
	switch from {
	case model.StatusNew:
		return to == model.StatusProcessing || to == model.StatusCancelled
	case model.StatusProcessing:
		return to == model.StatusCompleted || to == model.StatusCancelled
	default:
		return false
	}
}

func validateID(id int) error {
	if id <= 0 {
		return fmt.Errorf("%w: id must be positive", ErrInvalidOrder)
	}
	return nil
}
