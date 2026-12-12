package postgres

import (
	"context"

	"hr-system/internal/domain"

	"github.com/jackc/pgx/v5"
)

func (s *Store) Statistics(ctx context.Context) (domain.Statistics, error) {
	var data domain.Statistics
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status='active'),
            (SELECT count(*) FROM users) FROM employees`).Scan(&data.Total, &data.Active, &data.Users)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT d.name, count(e.id) AS total FROM departments d
            LEFT JOIN employees e ON e.department_id=d.id GROUP BY d.id ORDER BY total DESC, d.name`)
		if err != nil {
			return err
		}
		data.Departments, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.DepartmentCount, error) {
			var item domain.DepartmentCount
			err := row.Scan(&item.Name, &item.Count)
			return item, err
		})
		return err
	})
	return data, err
}
