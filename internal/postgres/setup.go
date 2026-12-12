package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"

	"hr-system/internal/domain"

	"github.com/jackc/pgx/v5"
)

//go:embed migrations/*.sql demo.sql
var sqlFiles embed.FS

func (s *Store) Migrate(ctx context.Context) error {
	files, err := sqlFiles.ReadDir("migrations")
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(7261901)"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
            name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		for _, file := range files {
			name := file.Name()
			var applied bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name=$1)", name).Scan(&applied); err != nil {
				return err
			}
			if applied {
				continue
			}
			body, err := sqlFiles.ReadFile("migrations/" + name)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(body)); err != nil {
				return fmt.Errorf("миграция %s: %w", name, err)
			}
			if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (name) VALUES ($1)", name); err != nil {
				return err
			}
		}
		return nil
	})
}

var (
	ErrBootstrapRole = errors.New("этот логин уже принадлежит учётной записи с другой ролью")
	ErrAdminExists   = errors.New("первый администратор уже создан. Новую роль можно назначить в разделе «Учётные записи»")
)

func (s *Store) Bootstrap(ctx context.Context, login, hash string, role domain.Role) (bool, error) {
	created := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, accountRoleLock); err != nil {
			return err
		}
		var existingRole domain.Role
		err := tx.QueryRow(ctx, "SELECT role FROM users WHERE login=$1", login).Scan(&existingRole)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if existingRole != "" && existingRole != role {
			return ErrBootstrapRole
		}
		if role == domain.Admin && existingRole == "" {
			var exists bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE role='admin')").Scan(&exists); err != nil {
				return err
			}
			if exists {
				return ErrAdminExists
			}
		}
		if existingRole == "" {
			if _, err := tx.Exec(ctx, "INSERT INTO users (login, password_hash, role) VALUES ($1,$2,$3)", login, hash, role); err != nil {
				return dataError(err)
			}
			created = true
		}
		if role == domain.HR {
			return insertDemoEmployees(ctx, tx)
		}
		return nil
	})
	return created && err == nil, err
}

type BootstrapAccount struct {
	Login, PasswordHash string
}

// SeedDemo initializes a new database atomically and leaves existing accounts and records intact.
func (s *Store) SeedDemo(ctx context.Context, admin, hr BootstrapAccount) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, accountRoleLock); err != nil {
			return err
		}
		var initialized bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users)").Scan(&initialized); err != nil || initialized {
			return err
		}
		if admin.Login == hr.Login {
			return errors.New("логины администратора и кадровика должны отличаться")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO users (login, password_hash, role)
		    VALUES ($1,$2,'admin'),($3,$4,'hr')`, admin.Login, admin.PasswordHash, hr.Login, hr.PasswordHash); err != nil {
			return dataError(err)
		}
		return insertDemoEmployees(ctx, tx)
	})
}

func insertDemoEmployees(ctx context.Context, tx pgx.Tx) error {
	body, err := sqlFiles.ReadFile("demo.sql")
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, string(body)); err != nil {
		return fmt.Errorf("демонстрационные данные: %w", err)
	}
	return nil
}
