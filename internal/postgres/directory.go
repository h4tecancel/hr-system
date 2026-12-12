package postgres

import (
	"context"
	"errors"

	"hr-system/internal/domain"

	"github.com/jackc/pgx/v5"
)

func directoryTable(directory domain.Directory) (string, error) {
	switch directory {
	case domain.Departments:
		return "departments", nil
	case domain.Positions:
		return "positions", nil
	default:
		return "", errors.New("unknown directory")
	}
}

func (s *Store) Directory(ctx context.Context, directory domain.Directory) ([]domain.DirectoryItem, error) {
	table, err := directoryTable(directory)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, "SELECT id, name FROM "+table+" ORDER BY name, id")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.DirectoryItem, error) {
		var item domain.DirectoryItem
		err := row.Scan(&item.ID, &item.Name)
		return item, err
	})
}

func (s *Store) CreateDirectoryItem(ctx context.Context, directory domain.Directory, name string) error {
	table, err := directoryTable(directory)
	if err != nil {
		return err
	}
	return changed(s.pool.Exec(ctx, "INSERT INTO "+table+" (name) VALUES ($1)", name))
}

func (s *Store) RenameDirectoryItem(ctx context.Context, directory domain.Directory, id int64, name string) error {
	table, err := directoryTable(directory)
	if err != nil {
		return err
	}
	return changed(s.pool.Exec(ctx, "UPDATE "+table+" SET name=$1 WHERE id=$2", name, id))
}

func (s *Store) DeleteDirectoryItem(ctx context.Context, directory domain.Directory, id int64) error {
	table, err := directoryTable(directory)
	if err != nil {
		return err
	}
	return changed(s.pool.Exec(ctx, "DELETE FROM "+table+" WHERE id=$1", id))
}
