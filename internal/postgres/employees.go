package postgres

import (
	"context"

	"hr-system/internal/domain"

	"github.com/jackc/pgx/v5"
)

const employeeFields = `SELECT e.id, e.full_name, e.personnel_no, e.department_id,
    e.position_id, e.hire_date, e.status, d.name, p.name
    FROM employees e JOIN departments d ON d.id=e.department_id
    JOIN positions p ON p.id=e.position_id`

func scanEmployee(row pgx.Row) (domain.Employee, error) {
	var e domain.Employee
	err := row.Scan(&e.ID, &e.Name, &e.Number, &e.DepartmentID,
		&e.PositionID, &e.Hired, &e.Status, &e.Department, &e.Position)
	return e, err
}

func (s *Store) Employee(ctx context.Context, id int64) (domain.Employee, error) {
	employee, err := scanEmployee(s.pool.QueryRow(ctx, employeeFields+" WHERE e.id=$1", id))
	return employee, dataError(err)
}

func (s *Store) Employees(ctx context.Context, filter domain.EmployeeFilter) ([]domain.Employee, error) {
	// All ORDER BY fragments are constants. Search input always remains a parameter.
	order := "e.full_name ASC, e.id ASC"
	switch filter.Sort {
	case domain.ByNameDescending:
		order = "e.full_name DESC, e.id DESC"
	case domain.NewestFirst:
		order = "e.hire_date DESC, e.id DESC"
	case domain.OldestFirst:
		order = "e.hire_date ASC, e.id ASC"
	}
	rows, err := s.pool.Query(ctx, employeeFields+`
        WHERE ($1='' OR strpos(lower(e.full_name), lower($1 COLLATE ru_hr))>0
                    OR strpos(upper(e.personnel_no COLLATE ru_hr), upper($1 COLLATE ru_hr))>0)
          AND ($2::bigint=0 OR e.department_id=$2)
          AND ($3='' OR e.status=$3)
        ORDER BY `+order, filter.Search, filter.DepartmentID, filter.Status)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Employee, error) {
		return scanEmployee(row)
	})
}

func (s *Store) CreateEmployee(ctx context.Context, e domain.EmployeeDetails) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `INSERT INTO employees
        (full_name, personnel_no, department_id, position_id, hire_date, status)
        VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		e.Name, e.Number, e.DepartmentID, e.PositionID, e.Hired, e.Status).Scan(&id)
	return id, dataError(err)
}

func (s *Store) UpdateEmployee(ctx context.Context, id int64, e domain.EmployeeDetails) error {
	return changed(s.pool.Exec(ctx, `UPDATE employees SET full_name=$1, personnel_no=$2,
        department_id=$3, position_id=$4, hire_date=$5, status=$6 WHERE id=$7`,
		e.Name, e.Number, e.DepartmentID, e.PositionID, e.Hired, e.Status, id))
}

func (s *Store) DeleteEmployee(ctx context.Context, id int64) error {
	return changed(s.pool.Exec(ctx, "DELETE FROM employees WHERE id=$1", id))
}
