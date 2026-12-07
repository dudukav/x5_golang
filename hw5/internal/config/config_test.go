package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLoadHTTPAddr(t *testing.T) {
	t.Setenv("HTTP_ADDR", "127.0.0.1:9000")

	t.Setenv("DATABASE_URL", "postgresql://localhost/orders")
	got, err := Load()
	require.NoError(t, err)
	if got.HTTPAddr != "127.0.0.1:9000" {
		t.Fatalf("HTTPAddr = %q, want %q", got.HTTPAddr, "127.0.0.1:9000")
	}
}

func TestLoadUsesDefaultHTTPAddr(t *testing.T) {
	for _, value := range []string{"", "   "} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("HTTP_ADDR", value)

			t.Setenv("DATABASE_URL", "postgresql://localhost/orders")
			got, err := Load()
			require.NoError(t, err)
			if got.HTTPAddr != DefaultHTTPAddr {
				t.Fatalf("HTTPAddr = %q, want default %q", got.HTTPAddr, DefaultHTTPAddr)
			}
		})
	}
}

func TestDatabaseSettings(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	_, err := Load()
	require.ErrorContains(t, err, "DATABASE_URL")

	t.Setenv("DATABASE_URL", "postgresql://localhost/orders")
	t.Setenv("DB_TIMEOUT", "invalid")
	_, err = Load()
	require.ErrorContains(t, err, "DB_TIMEOUT")
	t.Setenv("DB_TIMEOUT", "0s")
	_, err = Load()
	require.ErrorContains(t, err, "DB_TIMEOUT")
	t.Setenv("DB_TIMEOUT", "2s")
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, 2*time.Second, cfg.DBTimeout)
}
