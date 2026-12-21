// Package postgres stores users and encrypted records in PostgreSQL
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrations embed.FS

const (
	migrationsDir   = "migrations"
	maxConnections  = 20
	maxConnIdleTime = 5 * time.Minute
	connectTimeout  = 5 * time.Second
)

// Database wraps a PostgreSQL connection pool
type Database struct {
	pool *pgxpool.Pool
}

// NewDatabase opens a connection pool and checks the connection
func NewDatabase(ctx context.Context, uri string) (*Database, error) {
	if uri == "" {
		return nil, errors.New("database URI is empty")
	}
	poolConfig, err := pgxpool.ParseConfig(uri)
	if err != nil {
		return nil, fmt.Errorf("parse database URI: %w", err)
	}
	poolConfig.MaxConns = maxConnections
	poolConfig.MaxConnIdleTime = maxConnIdleTime

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("create connection pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	if err = pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return &Database{pool: pool}, nil
}

// Migrate applies pending migrations
func (d *Database) Migrate(ctx context.Context) error {
	return d.runMigrations(func(provider *goose.Provider) error {
		_, err := provider.Up(ctx)
		return err
	})
}

// Down rolls back every migration
func (d *Database) Down(ctx context.Context) error {
	return d.runMigrations(func(provider *goose.Provider) error {
		_, err := provider.DownTo(ctx, 0)
		return err
	})
}

// runMigrations creates a goose provider for one run
//
// The provider keeps the dialect and the migration files in itself, so
// concurrent runs do not share the global state of the goose package
func (d *Database) runMigrations(action func(*goose.Provider) error) error {
	files, err := fs.Sub(migrations, migrationsDir)
	if err != nil {
		return fmt.Errorf("open migrations: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, stdlib.OpenDBFromPool(d.pool), files)
	if err != nil {
		return fmt.Errorf("create migration provider: %w", err)
	}
	// Close releases only the database/sql wrapper, the pool stays open
	defer provider.Close()
	return action(provider)
}

// Pool returns the underlying connection pool
func (d *Database) Pool() *pgxpool.Pool {
	return d.pool
}

// Close closes the connection pool
func (d *Database) Close() {
	d.pool.Close()
}
