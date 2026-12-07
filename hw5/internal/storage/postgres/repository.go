package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	_ "github.com/lib/pq"

	"hw5/internal/model"
)

type Repository struct {
	db      *sql.DB
	timeout time.Duration
}

func Open(ctx context.Context, dsn string, timeout time.Duration) (*Repository, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("open PostgreSQL pool: %w", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxIdleTime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	return &Repository{db: db, timeout: timeout}, nil
}

func (r *Repository) Close() error {
	return r.db.Close()
}

func (r *Repository) Create(ctx context.Context, order *model.Order) (*model.Order, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin create: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	created := *order
	err = tx.QueryRowContext(ctx, `
		INSERT INTO orders (customer, status, total_price, created_at)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at`,
		order.Customer, order.Status, order.TotalPrice, order.CreatedAt,
	).Scan(&created.ID, &created.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("insert order: %w", err)
	}
	created.CreatedAt = created.CreatedAt.UTC()
	for i, item := range order.Items {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO order_items (order_id, position, name, quantity, price)
			VALUES ($1, $2, $3, $4, $5)`, created.ID, i+1, item.Name, item.Quantity, item.Price)
		if err != nil {
			return nil, fmt.Errorf("insert item %d: %w", i+1, err)
		}
	}

	var first model.StatusChange
	err = tx.QueryRowContext(ctx, `
		INSERT INTO order_status_history (order_id, status, changed_at)
		VALUES ($1, $2, $3)
		RETURNING status, changed_at`, created.ID, created.Status, created.CreatedAt,
	).Scan(&first.Status, &first.ChangedAt)
	if err != nil {
		return nil, fmt.Errorf("insert initial status: %w", err)
	}
	first.ChangedAt = first.ChangedAt.UTC()
	created.History = []model.StatusChange{first}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit order: %w", err)
	}
	return &created, nil
}

const selectOrder = `
	SELECT o.id, o.customer, o.status, o.total_price, o.created_at,
	       COALESCE((
	           SELECT json_agg(json_build_object(
	               'name', i.name, 'quantity', i.quantity, 'price', i.price
	           ) ORDER BY i.position)
	           FROM order_items i WHERE i.order_id = o.id
	       ), '[]'),
	       COALESCE((
	           SELECT json_agg(json_build_object(
	               'status', h.status, 'changed_at', h.changed_at
	           ) ORDER BY h.id)
	           FROM order_status_history h WHERE h.order_id = o.id
	       ), '[]')
	FROM orders o`

func (r *Repository) GetByID(ctx context.Context, id int) (*model.Order, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	return scanOrder(r.db.QueryRowContext(ctx, selectOrder+" WHERE o.id = $1", id))
}

func (r *Repository) List(ctx context.Context) ([]*model.Order, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	rows, err := r.db.QueryContext(ctx, selectOrder+" ORDER BY o.id")
	if err != nil {
		return nil, fmt.Errorf("query orders: %w", err)
	}
	defer rows.Close()

	orders := make([]*model.Order, 0)
	for rows.Next() {
		order, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		orders = append(orders, order)
	}
	return orders, rows.Err()
}

func (r *Repository) ChangeStatus(ctx context.Context, id int, next func(model.Status) (model.StatusChange, error)) (*model.Order, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, fmt.Errorf("begin status change: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var current model.Status
	err = tx.QueryRowContext(ctx, "SELECT status FROM orders WHERE id = $1 FOR UPDATE", id).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lock order: %w", err)
	}
	change, err := next(current)
	if err != nil {
		return nil, err
	}

	_, err = tx.ExecContext(ctx, "UPDATE orders SET status = $1 WHERE id = $2", change.Status, id)
	if err != nil {
		return nil, fmt.Errorf("update status: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO order_status_history (order_id, status, changed_at)
		VALUES ($1, $2, $3)`, id, change.Status, change.ChangedAt)
	if err != nil {
		return nil, fmt.Errorf("insert status history: %w", err)
	}
	updated, err := scanOrder(tx.QueryRowContext(ctx, selectOrder+" WHERE o.id = $1", id))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit status change: %w", err)
	}
	return updated, nil
}

func scanOrder(row interface{ Scan(...any) error }) (*model.Order, error) {
	var order model.Order
	var items, history []byte
	err := row.Scan(&order.ID, &order.Customer, &order.Status, &order.TotalPrice, &order.CreatedAt, &items, &history)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan order: %w", err)
	}
	if err := json.Unmarshal(items, &order.Items); err != nil {
		return nil, fmt.Errorf("decode items: %w", err)
	}
	if err := json.Unmarshal(history, &order.History); err != nil {
		return nil, fmt.Errorf("decode history: %w", err)
	}
	order.CreatedAt = order.CreatedAt.UTC()
	for i := range order.History {
		order.History[i].ChangedAt = order.History[i].ChangedAt.UTC()
	}
	return &order, nil
}
