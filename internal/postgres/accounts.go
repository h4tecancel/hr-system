package postgres

import (
	"context"
	"time"

	"hr-system/internal/domain"

	"github.com/jackc/pgx/v5"
)

// Serialize role changes and first-admin creation against each other.
const accountRoleLock = "SELECT pg_advisory_xact_lock(7261902)"

func (s *Store) Register(ctx context.Context, login, hash string) error {
	return changed(s.pool.Exec(ctx, "INSERT INTO users (login, password_hash) VALUES ($1,$2)", login, hash))
}

func (s *Store) Credentials(ctx context.Context, login string) (domain.Account, string, error) {
	var account domain.Account
	var hash string
	err := s.pool.QueryRow(ctx, "SELECT id, login, role, password_hash FROM users WHERE login=$1", login).
		Scan(&account.ID, &account.Login, &account.Role, &hash)
	return account, hash, dataError(err)
}

func (s *Store) StoreSession(ctx context.Context, userID int64, hash []byte, csrf string, expires time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE expires_at<=now()"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, csrf_token, expires_at)
            VALUES ($1,$2,$3,$4)`, hash, userID, csrf, expires)
		return err
	})
}

func (s *Store) Session(ctx context.Context, hash []byte) (domain.Session, error) {
	var session domain.Session
	err := s.pool.QueryRow(ctx, `SELECT u.id, u.login, u.role, s.csrf_token
        FROM sessions s JOIN users u ON u.id=s.user_id
        WHERE s.token_hash=$1 AND s.expires_at>now()`, hash).
		Scan(&session.Account.ID, &session.Account.Login, &session.Account.Role, &session.CSRF)
	return session, dataError(err)
}

func (s *Store) RemoveSession(ctx context.Context, hash []byte) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM sessions WHERE token_hash=$1", hash)
	return err
}

func (s *Store) Accounts(ctx context.Context) ([]domain.Account, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, login, role, created_at
        FROM users ORDER BY (role='pending') DESC, login`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Account, error) {
		var account domain.Account
		err := row.Scan(&account.ID, &account.Login, &account.Role, &account.CreatedAt)
		return account, err
	})
}

func (s *Store) ChangeRole(ctx context.Context, actor, target int64, role domain.Role) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, accountRoleLock); err != nil {
			return err
		}
		var currentRole domain.Role
		err := tx.QueryRow(ctx, "SELECT role FROM users WHERE id=$1", actor).Scan(&currentRole)
		if err == pgx.ErrNoRows || (err == nil && currentRole != domain.Admin) {
			return domain.ErrForbidden
		}
		if err != nil {
			return err
		}
		return changed(tx.Exec(ctx, "UPDATE users SET role=$1 WHERE id=$2", role, target))
	})
}
