package memory

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"hw5/internal/model"
)

func TestRepositoryCreatesIndependentOrders(t *testing.T) {
	repository := New()
	input := &model.Order{Status: model.StatusNew, Items: []model.Item{{Name: "coffee"}}}
	first, err := repository.Create(t.Context(), input)
	require.NoError(t, err)
	second, err := repository.Create(t.Context(), input)
	require.NoError(t, err)
	require.Equal(t, 1, first.ID)
	require.Equal(t, 2, second.ID)
	first.Items[0].Name = "modified"

	orders, err := repository.List(t.Context())
	require.NoError(t, err)
	require.Equal(t, []int{first.ID, second.ID}, []int{orders[0].ID, orders[1].ID})
	require.Equal(t, input.Items, orders[0].Items)
}

func TestChangeStatus(t *testing.T) {
	repository := New()
	order, err := repository.Create(t.Context(), &model.Order{Status: model.StatusNew})
	require.NoError(t, err)

	next := func(current model.Status) (model.StatusChange, error) {
		require.Equal(t, model.StatusNew, current)
		return model.StatusChange{Status: model.StatusProcessing}, nil
	}
	_, err = repository.ChangeStatus(t.Context(), order.ID+1, next)
	require.ErrorIs(t, err, model.ErrNotFound)
	failure := errors.New("cannot transition")
	_, err = repository.ChangeStatus(t.Context(), order.ID, func(model.Status) (model.StatusChange, error) {
		return model.StatusChange{}, failure
	})
	require.ErrorIs(t, err, failure)
	updated, err := repository.ChangeStatus(t.Context(), order.ID, next)
	require.NoError(t, err)
	require.Equal(t, model.StatusProcessing, updated.Status)
	require.Equal(t, []model.StatusChange{{Status: model.StatusProcessing}}, updated.History)
}

func TestCancelledRequests(t *testing.T) {
	repository := New()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := repository.Create(ctx, &model.Order{})
	require.ErrorIs(t, err, context.Canceled)
	_, err = repository.GetByID(ctx, 1)
	require.ErrorIs(t, err, context.Canceled)
	_, err = repository.List(ctx)
	require.ErrorIs(t, err, context.Canceled)
	_, err = repository.ChangeStatus(ctx, 1, nil)
	require.ErrorIs(t, err, context.Canceled)
}
