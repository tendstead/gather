// Package store serializes each state mutation inside a PostgreSQL transaction.
// The coarse row lock deliberately provides one durable invariant boundary for
// jobs, reservations and notification events, including across app processes.
package store

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/tendstead/gather/internal/domain"
)

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct{ pool *pgxpool.Pool }

func Open(ctx context.Context, url string) (*Store, error) {
	p, e := pgxpool.New(ctx, url)
	if e != nil {
		return nil, e
	}
	s := &Store{p}
	tx, e := p.Begin(ctx)
	if e != nil {
		p.Close()
		return nil, e
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, e = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(729135610)"); e == nil {
		var b []byte
		b, e = migrations.ReadFile("migrations/001_initial.sql")
		if e == nil {
			_, e = tx.Exec(ctx, string(b))
		}
	}
	if e == nil {
		b, _ := json.Marshal(domain.NewState())
		_, e = tx.Exec(ctx, "INSERT INTO gather_state(id,data) VALUES(1,$1) ON CONFLICT DO NOTHING", b)
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		p.Close()
		return nil, e
	}
	return s, nil
}
func (s *Store) Close()                         { s.pool.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }
func (s *Store) Read(ctx context.Context) (domain.State, error) {
	var b []byte
	var st domain.State
	e := s.pool.QueryRow(ctx, "SELECT data FROM gather_state WHERE id=1").Scan(&b)
	if e == nil {
		e = json.Unmarshal(b, &st)
	}
	return st, e
}
func (s *Store) Update(ctx context.Context, fn func(*domain.State) error) error {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var b []byte
	if e = tx.QueryRow(ctx, "SELECT data FROM gather_state WHERE id=1 FOR UPDATE").Scan(&b); e != nil {
		return e
	}
	var st domain.State
	if e = json.Unmarshal(b, &st); e != nil {
		return fmt.Errorf("decode state: %w", e)
	}
	if st.Idempotency == nil {
		st.Idempotency = map[string][]string{}
	}
	if st.ArchivedRecipes == nil {
		st.ArchivedRecipes = map[string]bool{}
	}
	if st.Journals == nil {
		st.Journals = map[string]domain.Journal{}
	}
	if e = fn(&st); e != nil {
		return e
	}
	b, e = json.Marshal(st)
	if e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "UPDATE gather_state SET data=$1,updated_at=now() WHERE id=1", b); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

// Singleton protects filesystem finalization/recovery from a second server.
func (s *Store) Singleton(ctx context.Context) (func(), error) {
	c, e := s.pool.Acquire(ctx)
	if e != nil {
		return nil, e
	}
	var ok bool
	e = c.QueryRow(ctx, "SELECT pg_try_advisory_lock(729135611)").Scan(&ok)
	if e != nil || !ok {
		c.Release()
		return nil, fmt.Errorf("another Gather server holds the worker lock")
	}
	return func() { _, _ = c.Exec(context.Background(), "SELECT pg_advisory_unlock(729135611)"); c.Release() }, nil
}
