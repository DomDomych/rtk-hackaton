package postgres

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
	"rtk-hackaton/inventory-api/internal/inventory"
)

func (s *Store) ResetDemo(ctx context.Context, expectedVersion string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(1875417623)"); err != nil {
			return err
		}
		var chatExists bool
		if err := tx.QueryRow(ctx, "SELECT to_regclass('assistant_job') IS NOT NULL").Scan(&chatExists); err != nil {
			return err
		}
		if chatExists {
			var active bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM assistant_job WHERE status IN ('queued','running'))").Scan(&active); err != nil {
				return err
			}
			if active {
				return &inventory.Error{Code: inventory.CodeConflict, Message: "Дождитесь завершения команд чата и повторите очистку"}
			}
		}
		var version int64
		if err := tx.QueryRow(ctx, "SELECT version FROM inventory_state WHERE singleton FOR UPDATE").Scan(&version); err != nil {
			return err
		}
		if strconv.FormatInt(version, 10) != expectedVersion {
			return &inventory.Error{Code: inventory.CodeStaleVersion}
		}
		if _, err := tx.Exec(ctx, "UPDATE inventory_state SET version=version+1, dataset_id=NULL, dataset=NULL WHERE singleton"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM inventory_operation"); err != nil {
			return err
		}
		if chatExists {
			_, err := tx.Exec(ctx, "DELETE FROM assistant_job")
			return err
		}
		return nil
	})
	return storageError(err)
}
