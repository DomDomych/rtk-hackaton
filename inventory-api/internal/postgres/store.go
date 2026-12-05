package postgres

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"rtk-hackaton/inventory-api/internal/inventory"
	"rtk-hackaton/inventory-api/migrations"
)

const stateQuery = "SELECT version, COALESCE(dataset_id, ''), dataset FROM inventory_state WHERE singleton"

type Store struct {
	pool *pgxpool.Pool
}

func Open(ctx context.Context, connectionString string) (*Store, error) {
	config, err := pgxpool.ParseConfig(connectionString)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection configuration")
	}
	config.MaxConns = 8
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(1875417621)"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, migrations.Initial)
		return err
	}); err != nil {
		pool.Close()
		return nil, fmt.Errorf("initialize inventory schema: %w", err)
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *Store) Load(ctx context.Context) (inventory.StoredState, error) {
	if tx, ok := ctx.Value(operationTransaction{}).(pgx.Tx); ok {
		return readState(tx.QueryRow(ctx, stateQuery))
	}
	return readState(s.pool.QueryRow(ctx, stateQuery))
}

func (s *Store) Mutate(ctx context.Context, change func(inventory.StoredState) (inventory.StoredState, error)) error {
	var database interface {
		Begin(context.Context) (pgx.Tx, error)
	} = s.pool
	if tx, ok := ctx.Value(operationTransaction{}).(pgx.Tx); ok {
		database = tx
	}
	err := pgx.BeginFunc(ctx, database, func(tx pgx.Tx) error {
		current, err := readState(tx.QueryRow(ctx, stateQuery+" FOR UPDATE"))
		if err != nil {
			return err
		}
		next, err := change(current)
		if err != nil || current.Version == next.Version {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE inventory_state SET version = $1, dataset_id = $2, dataset = $3::jsonb
			WHERE singleton
		`, next.Version, next.DatasetID, next.Data)
		return err
	})
	return storageError(err)
}

func readState(row pgx.Row) (inventory.StoredState, error) {
	var state inventory.StoredState
	err := row.Scan(&state.Version, &state.DatasetID, &state.Data)
	return state, storageError(err)
}

func storageError(err error) error {
	var connection *pgconn.ConnectError
	var network net.Error
	var pg *pgconn.PgError
	if errors.As(err, &connection) || errors.As(err, &network) || errors.Is(err, io.EOF) ||
		errors.Is(err, context.DeadlineExceeded) ||
		(errors.As(err, &pg) && (strings.HasPrefix(pg.Code, "08") || strings.HasPrefix(pg.Code, "57P0") || pg.Code == "53300")) {
		return fmt.Errorf("%w: %w", inventory.ErrDependencyUnavailable, err)
	}
	return err
}
