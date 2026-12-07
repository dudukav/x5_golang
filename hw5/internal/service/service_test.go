package service

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"hw5/internal/model"
)

var errRepository = errors.New("repository error")

type repositoryStub struct {
	order        *model.Order
	orders       []*model.Order
	createdOrder *model.Order
	updatedOrder *model.Order
	createErr    error
	getByIDErr   error
	listErr      error
	updateErr    error
}

func (r *repositoryStub) Create(_ context.Context, order *model.Order) (*model.Order, error) {
	r.createdOrder = order
	created := *order
	created.ID = 1
	return &created, r.createErr
}

func (r *repositoryStub) GetByID(_ context.Context, id int) (*model.Order, error) {
	if r.order == nil {
		return &model.Order{ID: id}, r.getByIDErr
	}
	return r.order, r.getByIDErr
}

func (r *repositoryStub) List(context.Context) ([]*model.Order, error) {
	return r.orders, r.listErr
}

func (r *repositoryStub) ChangeStatus(_ context.Context, id int, next func(model.Status) (model.StatusChange, error)) (*model.Order, error) {
	order, err := r.GetByID(context.Background(), id)
	if err != nil {
		return nil, err
	}
	change, err := next(order.Status)
	if err != nil {
		return nil, err
	}
	updated := *order
	updated.Status = change.Status
	updated.History = append(append([]model.StatusChange(nil), order.History...), change)
	r.updatedOrder = &updated
	return &updated, r.updateErr
}

func TestCreateAssignsFieldsAndCalculatesTotal(t *testing.T) {
	repository := &repositoryStub{}
	orders := New(repository)
	now := time.Date(2026, time.November, 27, 12, 0, 0, 0, time.FixedZone("test", 3*60*60))
	orders.now = func() time.Time { return now }
	input := validOrder()

	created, err := orders.Create(t.Context(), input)

	require.NoError(t, err)
	assert.Equal(t, 1, created.ID)
	assert.Equal(t, model.StatusNew, created.Status)
	assert.Equal(t, int64(800), created.TotalPrice)
	assert.Equal(t, now.UTC(), created.CreatedAt)
	require.Len(t, created.History, 1)
	assert.Equal(t, model.StatusNew, created.History[0].Status)
	assert.Equal(t, now.UTC(), created.History[0].ChangedAt)
	assert.Zero(t, input.ID, "Create must not mutate its input")
}

func TestCreateValidation(t *testing.T) {
	tests := []struct {
		name  string
		order *model.Order
	}{
		{name: "nil order"},
		{name: "empty items", order: &model.Order{}},
		{name: "empty item name", order: orderWithItem(model.Item{Quantity: 1, Price: 10})},
		{name: "zero quantity", order: orderWithItem(model.Item{Name: "item", Price: 10})},
		{name: "negative quantity", order: orderWithItem(model.Item{Name: "item", Quantity: -1, Price: 10})},
		{name: "zero price", order: orderWithItem(model.Item{Name: "item", Quantity: 1})},
		{name: "negative price", order: orderWithItem(model.Item{Name: "item", Quantity: 1, Price: -10})},
		{name: "total overflow", order: orderWithItem(model.Item{Name: "item", Quantity: 2, Price: math.MaxInt64})},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repository := &repositoryStub{}
			_, err := New(repository).Create(t.Context(), test.order)
			require.ErrorIs(t, err, ErrInvalidOrder)
			assert.Nil(t, repository.createdOrder)
		})
	}
}

func TestStatusTransitions(t *testing.T) {
	tests := []struct {
		name string
		from model.Status
		to   model.Status
	}{
		{name: "new to processing", from: model.StatusNew, to: model.StatusProcessing},
		{name: "new to cancelled", from: model.StatusNew, to: model.StatusCancelled},
		{name: "processing to completed", from: model.StatusProcessing, to: model.StatusCompleted},
		{name: "processing to cancelled", from: model.StatusProcessing, to: model.StatusCancelled},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previous := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
			now := previous.Add(time.Hour)
			repository := &repositoryStub{order: &model.Order{
				ID:      1,
				Status:  test.from,
				History: []model.StatusChange{{Status: test.from, ChangedAt: previous}},
			}}
			orders := New(repository)
			orders.now = func() time.Time { return now }

			updated, err := orders.UpdateStatus(t.Context(), 1, test.to)

			require.NoError(t, err)
			assert.Equal(t, test.to, updated.Status)
			require.Len(t, updated.History, 2)
			assert.Equal(t, test.to, updated.History[1].Status)
			assert.True(t, updated.History[0].ChangedAt.Before(updated.History[1].ChangedAt))
		})
	}
}

func TestInvalidStatusTransitions(t *testing.T) {
	tests := []struct {
		name string
		from model.Status
		to   model.Status
	}{
		{name: "new to completed", from: model.StatusNew, to: model.StatusCompleted},
		{name: "completed is final", from: model.StatusCompleted, to: model.StatusCancelled},
		{name: "cancelled is final", from: model.StatusCancelled, to: model.StatusProcessing},
		{name: "same status", from: model.StatusProcessing, to: model.StatusProcessing},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repository := &repositoryStub{order: &model.Order{ID: 1, Status: test.from}}
			_, err := New(repository).UpdateStatus(t.Context(), 1, test.to)
			require.ErrorIs(t, err, ErrInvalidStatusTransition)
			assert.Nil(t, repository.updatedOrder)
		})
	}
}

func TestReadListAndHistory(t *testing.T) {
	history := []model.StatusChange{{Status: model.StatusNew, ChangedAt: time.Now()}}
	repository := &repositoryStub{
		order:  &model.Order{ID: 4, History: history},
		orders: []*model.Order{{ID: 1}, {ID: 2}},
	}
	orders := New(repository)

	got, err := orders.GetByID(t.Context(), 4)
	require.NoError(t, err)
	assert.Equal(t, 4, got.ID)
	list, err := orders.List(t.Context())
	require.NoError(t, err)
	assert.Len(t, list, 2)
	gotHistory, err := orders.History(t.Context(), 4)
	require.NoError(t, err)
	assert.Equal(t, history, gotHistory)
}

func TestServiceWrapsRepositoryErrors(t *testing.T) {
	repository := &repositoryStub{
		order:      validOrder(),
		createErr:  errRepository,
		getByIDErr: errRepository,
		listErr:    errRepository,
		updateErr:  errRepository,
	}
	orders := New(repository)

	operations := []struct {
		name string
		run  func() error
	}{
		{name: "create", run: func() error { _, err := orders.Create(t.Context(), validOrder()); return err }},
		{name: "get by id", run: func() error { _, err := orders.GetByID(t.Context(), 1); return err }},
		{name: "list", run: func() error { _, err := orders.List(t.Context()); return err }},
		{name: "update status", run: func() error { _, err := orders.UpdateStatus(t.Context(), 1, model.StatusProcessing); return err }},
	}

	for _, operation := range operations {
		t.Run(operation.name, func(t *testing.T) {
			require.ErrorIs(t, operation.run(), errRepository)
		})
	}
}

func TestInvalidIdentifiersAndInputs(t *testing.T) {
	orders := New(&repositoryStub{})
	_, err := orders.GetByID(t.Context(), 0)
	require.ErrorIs(t, err, ErrInvalidOrder)
	_, err = orders.UpdateStatus(t.Context(), 1, model.Status("unknown"))
	require.ErrorIs(t, err, ErrInvalidOrder)
}

func validOrder() *model.Order {
	return &model.Order{Items: []model.Item{
		{Name: "coffee", Quantity: 2, Price: 250},
		{Name: "cake", Quantity: 1, Price: 300},
	}}
}

func orderWithItem(item model.Item) *model.Order {
	return &model.Order{Items: []model.Item{item}}
}
