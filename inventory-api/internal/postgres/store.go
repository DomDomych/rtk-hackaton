package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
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

func (s *Store) Close() {
	s.pool.Close()
}

func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func (s *Store) Read(ctx context.Context) (inventory.State, error) {
	return readState(s.pool.QueryRow(ctx, stateQuery))
}

func (s *Store) Update(ctx context.Context, change func(inventory.State) (inventory.State, error)) (inventory.State, error) {
	var next inventory.State
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		current, err := readState(tx.QueryRow(ctx, stateQuery+" FOR UPDATE"))
		if err != nil {
			return err
		}
		next, err = change(current)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(next.Dataset)
		if err != nil {
			return err
		}
		var version int64
		err = tx.QueryRow(ctx, `
			UPDATE inventory_state SET version = version + 1, dataset_id = $1, dataset = $2::jsonb
			WHERE singleton RETURNING version
		`, next.DatasetID, raw).Scan(&version)
		next.Version = strconv.FormatInt(version, 10)
		return err
	})
	if err != nil {
		return inventory.State{}, err
	}
	return next, nil
}

func readState(row pgx.Row) (inventory.State, error) {
	var state inventory.State
	var version int64
	var raw []byte
	if err := row.Scan(&version, &state.DatasetID, &raw); err != nil {
		return inventory.State{}, err
	}
	state.Version = strconv.FormatInt(version, 10)
	if len(raw) != 0 {
		if err := json.Unmarshal(raw, &state.Dataset); err != nil {
			return inventory.State{}, fmt.Errorf("decode inventory state: %w", err)
		}
	}
	return state, nil
}
