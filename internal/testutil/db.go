// Package testutil owns disposable test fixtures; the application never imports it.
package testutil

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/store"
	"net/url"
	"os"
	"testing"
	"time"
)

// OpenStore isolates migrations and all durable test mutations in a fresh schema.
// Only the generated schema is removed. The configured database is never reset.
func OpenStore(t *testing.T) *store.Store {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "gather_test_" + domain.ID()
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err = conn.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		_ = conn.Close(ctx)
		t.Fatal(err)
	}
	var fixture *store.Store
	t.Cleanup(func() {
		if fixture != nil {
			fixture.Close()
		}
		cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		if _, e := conn.Exec(cleanup, "DROP SCHEMA "+identifier+" CASCADE"); e != nil {
			t.Errorf("cleanup isolated test schema: %v", e)
		}
		_ = conn.Close(cleanup)
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := parsed.Query()
	q.Set("search_path", schema)
	parsed.RawQuery = q.Encode()
	fixture, err = store.Open(ctx, parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	return fixture
}
