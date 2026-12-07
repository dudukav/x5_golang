package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"hw5/internal/config"
)

func TestRunRejectsUnavailableDatabase(t *testing.T) {
	cfg := config.Config{
		HTTPAddr:    "127.0.0.1:0",
		DatabaseURL: "postgresql://127.0.0.1:1/orders?sslmode=disable",
		DBTimeout:   250 * time.Millisecond,
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	err := run(t.Context(), cfg, logger)
	require.ErrorContains(t, err, "connect to PostgreSQL")
}

func TestRunStartsAndShutsDown(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run the service against PostgreSQL")
	}

	address := make(startedAddress, 1)
	logger := slog.New(slog.NewJSONHandler(address, nil))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- run(ctx, config.Config{
			HTTPAddr: "127.0.0.1:0", DatabaseURL: dsn, DBTimeout: time.Second,
		}, logger)
	}()

	var addr string
	select {
	case addr = <-address:
	case err := <-done:
		t.Fatalf("server exited before listening: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not start")
	}

	url := "http://" + addr + "/health"
	client := &http.Client{Timeout: time.Second}
	response, err := client.Get(url)
	require.NoError(t, err)
	response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)

	err = run(t.Context(), config.Config{
		HTTPAddr:    addr,
		DatabaseURL: dsn,
		DBTimeout:   time.Second,
	}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	require.ErrorContains(t, err, "listen:")

	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}

	response, err = client.Get(url)
	if response != nil {
		response.Body.Close()
	}
	require.Error(t, err)
}

type startedAddress chan string

func (address startedAddress) Write(data []byte) (int, error) {
	var entry struct {
		Address string `json:"address"`
	}
	if err := json.Unmarshal(data, &entry); err != nil {
		return 0, err
	}
	if entry.Address != "" {
		address <- entry.Address
	}
	return len(data), nil
}
