package postgres_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"hw5/internal/model"
	"hw5/internal/service"
	"hw5/internal/storage/postgres"
	"hw5/internal/transport"
)

func TestPostgreSQL(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}

	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	schema := fmt.Sprintf("orders_test_%d", time.Now().UnixNano())
	_, err = db.ExecContext(t.Context(), "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := db.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE")
		if err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	}()

	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	params := parsed.Query()
	params.Set("search_path", schema)
	parsed.RawQuery = params.Encode()
	dsn = parsed.String()

	testDB, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer testDB.Close()

	migrate := func(direction string) {
		t.Helper()
		script, err := os.ReadFile("../../../migrations/001_orders." + direction + ".sql")
		require.NoError(t, err)
		_, err = testDB.ExecContext(t.Context(), string(script))
		require.NoError(t, err)
	}
	migrate("up")
	migrate("up")

	repository, err := postgres.Open(t.Context(), dsn, 3*time.Second)
	require.NoError(t, err)
	defer repository.Close()
	orders := service.New(repository)
	router := transport.New(orders).Routes(slog.New(slog.NewJSONHandler(io.Discard, nil)))

	var created model.Order
	t.Run("all routes over HTTP", func(t *testing.T) {
		server := httptest.NewServer(router)
		defer server.Close()
		request := func(method, path, body string, status int, dest any) {
			t.Helper()
			req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(body))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			res, err := server.Client().Do(req)
			require.NoError(t, err)
			defer res.Body.Close()
			payload, err := io.ReadAll(res.Body)
			require.NoError(t, err)
			require.Equal(t, status, res.StatusCode, string(payload))
			require.NotEmpty(t, res.Header.Get("X-Request-Id"))
			if dest != nil {
				require.NoError(t, json.Unmarshal(payload, dest))
			}
		}

		request("GET", "/health", "", 200, nil)
		request("POST", "/api/v1/orders", `{"customer":"Alice","items":[{"name":"B","quantity":2,"price":30},{"name":"A","quantity":1,"price":20}]}`, 201, &created)
		orderPath := fmt.Sprintf("/api/v1/orders/%d", created.ID)
		require.Equal(t, int64(80), created.TotalPrice)
		require.Equal(t, model.StatusNew, created.Status)
		require.Len(t, created.History, 1)
		require.Equal(t, created.CreatedAt, created.History[0].ChangedAt)
		request("GET", "/api/v1/orders", "", 200, nil)
		var loaded model.Order
		request("GET", orderPath, "", 200, &loaded)
		require.Equal(t, created, loaded)
		request("PATCH", orderPath+"/status", `{"status":"completed"}`, 409, nil)
		request("PATCH", orderPath+"/status", `{"status":"processing"}`, 200, nil)
		var history []model.StatusChange
		request("GET", orderPath+"/history", "", 200, &history)
		require.Len(t, history, 2)
		require.Equal(t, model.StatusProcessing, history[1].Status)
		request("GET", "/api/v1/orders/9999", "", 404, nil)
		request("GET", "/api/v1/orders/9999/history", "", 404, nil)
		request("PATCH", "/api/v1/orders/9999/status", `{"status":"processing"}`, 404, nil)
	})
	require.NotZero(t, created.ID)

	t.Run("rollback on item constraint violation", func(t *testing.T) {
		broken := created
		broken.Items = []model.Item{{Name: "valid", Quantity: 1, Price: 10}, {Name: "bad", Quantity: 0, Price: 10}}
		_, err := repository.Create(t.Context(), &broken)
		require.ErrorContains(t, err, "insert item 2")
		var orderCount, itemCount, historyCount int
		err = testDB.QueryRowContext(t.Context(), `
			SELECT (SELECT count(*) FROM orders),
			       (SELECT count(*) FROM order_items),
			       (SELECT count(*) FROM order_status_history)`).Scan(&orderCount, &itemCount, &historyCount)
		require.NoError(t, err)
		require.Equal(t, []int{1, 2, 2}, []int{orderCount, itemCount, historyCount})
	})

	t.Run("rollback on history constraint violation", func(t *testing.T) {
		_, err := testDB.ExecContext(t.Context(), "ALTER TABLE order_status_history ADD CHECK (status <> 'completed')")
		require.NoError(t, err)
		_, err = orders.UpdateStatus(t.Context(), created.ID, model.StatusCompleted)
		require.ErrorContains(t, err, "insert status history")
		stored, err := orders.GetByID(t.Context(), created.ID)
		require.NoError(t, err)
		require.Equal(t, model.StatusProcessing, stored.Status)
		require.Len(t, stored.History, 2)

		_, err = testDB.ExecContext(t.Context(), "ALTER TABLE orders ADD CHECK (status <> 'completed')")
		require.NoError(t, err)
		_, err = orders.UpdateStatus(t.Context(), created.ID, model.StatusCompleted)
		require.ErrorContains(t, err, "update status")
	})

	t.Run("one concurrent transition wins across pools", func(t *testing.T) {
		otherPool, err := postgres.Open(t.Context(), dsn, time.Second)
		require.NoError(t, err)
		defer otherPool.Close()
		otherService := service.New(otherPool)

		start := make(chan struct{})
		results := make(chan error, 2)
		for _, svc := range []*service.Service{orders, otherService} {
			go func() {
				<-start
				_, err := svc.UpdateStatus(t.Context(), created.ID, model.StatusCancelled)
				results <- err
			}()
		}
		close(start)
		successes := 0
		for range 2 {
			if err := <-results; err == nil {
				successes++
			} else {
				require.ErrorIs(t, err, service.ErrInvalidStatusTransition)
			}
		}
		require.Equal(t, 1, successes)
		persisted, err := otherService.GetByID(t.Context(), created.ID)
		require.NoError(t, err)
		require.Equal(t, model.StatusCancelled, persisted.Status)
		require.Len(t, persisted.History, 3)
	})

	t.Run("request deadline cancels waiting SQL", func(t *testing.T) {
		tx, err := testDB.BeginTx(t.Context(), nil)
		require.NoError(t, err)
		defer tx.Rollback()
		_, err = tx.ExecContext(t.Context(), "SELECT id FROM orders WHERE id = $1 FOR UPDATE", created.ID)
		require.NoError(t, err)

		ctx, cancel := context.WithTimeout(t.Context(), 75*time.Millisecond)
		defer cancel()
		_, err = orders.UpdateStatus(ctx, created.ID, model.StatusCancelled)
		require.Error(t, err)
		require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
	})

	t.Run("cancelled context prevents writes", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := orders.Create(ctx, &created)
		require.ErrorIs(t, err, context.Canceled)
		_, err = orders.UpdateStatus(ctx, created.ID, model.StatusProcessing)
		require.ErrorIs(t, err, context.Canceled)
	})

	migrate("down")
	var hasOrders bool
	err = testDB.QueryRowContext(t.Context(), "SELECT to_regclass('orders') IS NOT NULL").Scan(&hasOrders)
	require.NoError(t, err)
	require.False(t, hasOrders)
	_, err = orders.GetByID(t.Context(), created.ID)
	require.ErrorContains(t, err, "scan order")
	_, err = orders.List(t.Context())
	require.ErrorContains(t, err, "query orders")
	_, err = orders.UpdateStatus(t.Context(), created.ID, model.StatusCancelled)
	require.ErrorContains(t, err, "lock order")
	_, err = repository.Create(t.Context(), &created)
	require.ErrorContains(t, err, "insert order")

	migrate("up")
	list, err := orders.List(t.Context())
	require.NoError(t, err)
	require.Empty(t, list)

	_, err = testDB.ExecContext(t.Context(), "ALTER TABLE order_status_history ADD CHECK (status <> 'new')")
	require.NoError(t, err)
	_, err = orders.Create(t.Context(), &created)
	require.ErrorContains(t, err, "insert initial status")
	list, err = orders.List(t.Context())
	require.NoError(t, err)
	require.Empty(t, list)
}
