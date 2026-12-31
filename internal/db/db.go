package db

import (
	"context"
	_ "embed"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

// Open connects to PostgreSQL, waiting briefly for it to start, and applies the schema.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	for i := 0; ; i++ {
		if err = pool.Ping(ctx); err == nil {
			break
		}
		if i == 30 {
			return nil, err
		}
		time.Sleep(time.Second)
	}
	// The lock stops two processes from creating the same tables at once. It is released
	// with the implicit transaction that wraps these statements.
	_, err = pool.Exec(ctx, "SELECT pg_advisory_xact_lock(724001);\n"+schema)
	return pool, err
}
