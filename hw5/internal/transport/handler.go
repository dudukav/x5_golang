package transport

import (
	"context"

	"hw5/internal/model"
	"hw5/internal/transport/openapi"
)

type Server struct {
	orders OrderService
}

var _ openapi.StrictServerInterface = (*Server)(nil)

func New(orders OrderService) *Server {
	return &Server{orders: orders}
}

func (h *Server) Health(context.Context, openapi.HealthRequestObject) (openapi.HealthResponseObject, error) {
	status := "ok"
	return openapi.Health200JSONResponse{Status: &status}, nil
}

func (h *Server) CreateOrder(ctx context.Context, request openapi.CreateOrderRequestObject) (openapi.CreateOrderResponseObject, error) {
	items := make([]model.Item, len(request.Body.Items))
	for i, item := range request.Body.Items {
		items[i] = model.Item{Name: item.Name, Quantity: item.Quantity, Price: item.Price}
	}

	order, err := h.orders.Create(ctx, &model.Order{
		Customer: stringValue(request.Body.Customer),
		Items:    items,
	})
	if err != nil {
		return nil, err
	}
	return openapi.CreateOrder201JSONResponse(orderResponse(order)), nil
}

func (h *Server) ListOrders(ctx context.Context, _ openapi.ListOrdersRequestObject) (openapi.ListOrdersResponseObject, error) {
	orders, err := h.orders.List(ctx)
	if err != nil {
		return nil, err
	}

	response := make(openapi.ListOrders200JSONResponse, len(orders))
	for i, order := range orders {
		response[i] = orderResponse(order)
	}
	return response, nil
}

func (h *Server) GetOrder(ctx context.Context, request openapi.GetOrderRequestObject) (openapi.GetOrderResponseObject, error) {
	order, err := h.orders.GetByID(ctx, request.Id)
	if err != nil {
		return nil, err
	}
	return openapi.GetOrder200JSONResponse(orderResponse(order)), nil
}

func (h *Server) UpdateOrderStatus(ctx context.Context, request openapi.UpdateOrderStatusRequestObject) (openapi.UpdateOrderStatusResponseObject, error) {
	order, err := h.orders.UpdateStatus(ctx, request.Id, model.Status(request.Body.Status))
	if err != nil {
		return nil, err
	}
	return openapi.UpdateOrderStatus200JSONResponse(orderResponse(order)), nil
}

func (h *Server) GetOrderHistory(ctx context.Context, request openapi.GetOrderHistoryRequestObject) (openapi.GetOrderHistoryResponseObject, error) {
	history, err := h.orders.History(ctx, request.Id)
	if err != nil {
		return nil, err
	}

	response := make(openapi.GetOrderHistory200JSONResponse, len(history))
	for i, change := range history {
		response[i] = statusChangeResponse(change)
	}
	return response, nil
}

func orderResponse(order *model.Order) openapi.Order {
	items := make([]openapi.Item, len(order.Items))
	for i, item := range order.Items {
		items[i] = openapi.Item{Name: item.Name, Quantity: item.Quantity, Price: item.Price}
	}
	history := make([]openapi.StatusChange, len(order.History))
	for i, change := range order.History {
		history[i] = statusChangeResponse(change)
	}

	var customer *string
	if order.Customer != "" {
		customer = &order.Customer
	}
	return openapi.Order{
		Id:         order.ID,
		Customer:   customer,
		Items:      items,
		TotalPrice: order.TotalPrice,
		Status:     openapi.Status(order.Status),
		CreatedAt:  order.CreatedAt,
		History:    history,
	}
}

func statusChangeResponse(change model.StatusChange) openapi.StatusChange {
	return openapi.StatusChange{Status: openapi.Status(change.Status), ChangedAt: change.ChangedAt}
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
