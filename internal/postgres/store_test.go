package postgres

import (
	"errors"
	"fmt"
	"net"
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v4"
	"hr-system/internal/domain"
)

func mockStore(t *testing.T) (*Store, pgxmock.PgxPoolIface) {
	t.Helper()
	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pool.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
	})
	return &Store{pool: pool}, pool
}

func expectError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

func TestDataErrors(t *testing.T) {
	unexpected := &pgconn.PgError{Code: "23514"}
	for _, tc := range []struct {
		name      string
		err, want error
	}{
		{"missing row", fmt.Errorf("scan: %w", pgx.ErrNoRows), domain.ErrNotFound},
		{"unique constraint", &pgconn.PgError{Code: "23505"}, domain.ErrDuplicate},
		{"foreign key", &pgconn.PgError{Code: "23503"}, domain.ErrReference},
		{"other SQL error", unexpected, unexpected},
		{"success", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) { expectError(t, dataError(tc.err), tc.want) })
	}
	expectError(t, changed(pgconn.NewCommandTag("DELETE 0"), nil), domain.ErrNotFound)
	expectError(t, changed(pgconn.NewCommandTag("DELETE 1"), nil), nil)
	expectError(t, changed(pgconn.CommandTag{}, &pgconn.PgError{Code: "23503"}), domain.ErrReference)
}

func TestEmployeeQueries(t *testing.T) {
	db, pool := mockStore(t)
	ctx := t.Context()
	hired := time.Date(2024, time.February, 29, 0, 0, 0, 0, time.UTC)
	details := domain.EmployeeDetails{
		Name: "Петров Иван", Number: "HR-19", DepartmentID: 2, PositionID: 3, Hired: hired, Status: domain.Active,
	}
	employee := domain.Employee{ID: 7, EmployeeDetails: details, Department: "Кадры", Position: "Специалист"}
	row := func() *pgxmock.Rows {
		return pgxmock.NewRows([]string{"id", "full_name", "personnel_no", "department_id", "position_id",
			"hire_date", "status", "department", "position"}).
			AddRow(employee.ID, details.Name, details.Number, details.DepartmentID, details.PositionID,
				details.Hired, details.Status, employee.Department, employee.Position)
	}
	pool.ExpectQuery(regexp.QuoteMeta("WHERE e.id=$1")).WithArgs(employee.ID).WillReturnRows(row())
	got, err := db.Employee(ctx, employee.ID)
	expectError(t, err, nil)
	if got != employee {
		t.Fatalf("employee = %+v, want %+v", got, employee)
	}
	for _, tc := range []struct {
		sort  domain.EmployeeSort
		order string
	}{
		{domain.ByName, "e.full_name ASC, e.id ASC"},
		{domain.ByNameDescending, "e.full_name DESC, e.id DESC"},
		{domain.NewestFirst, "e.hire_date DESC, e.id DESC"},
		{domain.OldestFirst, "e.hire_date ASC, e.id ASC"},
	} {
		t.Run(string(tc.sort), func(t *testing.T) {
			filter := domain.EmployeeFilter{Search: "HR-19", DepartmentID: 2, Status: domain.Active, Sort: tc.sort}
			pool.ExpectQuery(regexp.QuoteMeta("ORDER BY "+tc.order)+"$").
				WithArgs(filter.Search, filter.DepartmentID, filter.Status).WillReturnRows(row()).RowsWillBeClosed()
			got, err := db.Employees(ctx, filter)
			expectError(t, err, nil)
			if !reflect.DeepEqual(got, []domain.Employee{employee}) {
				t.Fatalf("employees = %+v", got)
			}
		})
	}
	pool.ExpectQuery("INSERT INTO employees .* RETURNING id").
		WithArgs(details.Name, details.Number, details.DepartmentID, details.PositionID, hired, details.Status).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(employee.ID))
	id, err := db.CreateEmployee(ctx, details)
	expectError(t, err, nil)
	if id != employee.ID {
		t.Fatalf("created ID = %d, want %d", id, employee.ID)
	}
	details.Status = domain.Dismissed
	pool.ExpectExec("UPDATE employees SET").
		WithArgs(details.Name, details.Number, details.DepartmentID, details.PositionID, hired, details.Status, id).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectError(t, db.UpdateEmployee(ctx, id, details), nil)
	pool.ExpectExec("DELETE FROM employees").WithArgs(id).WillReturnResult(pgxmock.NewResult("DELETE", 0))
	expectError(t, db.DeleteEmployee(ctx, id), domain.ErrNotFound)
}

func TestDirectoryQueries(t *testing.T) {
	db, pool := mockStore(t)
	ctx := t.Context()
	kind, id := domain.Positions, int64(7)
	pool.ExpectExec("INSERT INTO positions").WithArgs("Специалист").WillReturnResult(pgxmock.NewResult("INSERT", 1))
	expectError(t, db.CreateDirectoryItem(ctx, kind, "Специалист"), nil)
	pool.ExpectExec("UPDATE positions SET").WithArgs("Аналитик", id).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectError(t, db.RenameDirectoryItem(ctx, kind, id, "Аналитик"), nil)
	pool.ExpectQuery("SELECT id, name FROM positions ORDER BY name, id").
		WillReturnRows(pgxmock.NewRows([]string{"id", "name"}).AddRow(id, "Аналитик")).RowsWillBeClosed()
	items, err := db.Directory(ctx, kind)
	expectError(t, err, nil)
	if !reflect.DeepEqual(items, []domain.DirectoryItem{{ID: id, Name: "Аналитик"}}) {
		t.Fatalf("directory = %+v", items)
	}
	pool.ExpectExec("DELETE FROM positions").WithArgs(id).WillReturnError(&pgconn.PgError{Code: "23503"})
	expectError(t, db.DeleteDirectoryItem(ctx, kind, id), domain.ErrReference)
	if _, err := db.Directory(ctx, "unknown"); err == nil {
		t.Fatal("invalid directory was accepted")
	}
}

func TestAccountQueries(t *testing.T) {
	db, pool := mockStore(t)
	ctx := t.Context()
	user := domain.Account{ID: 7, Login: "user.hr", Role: domain.HR}
	pool.ExpectExec("INSERT INTO users").WithArgs(user.Login, "password-hash").WillReturnResult(pgxmock.NewResult("INSERT", 1))
	expectError(t, db.Register(ctx, user.Login, "password-hash"), nil)
	pool.ExpectQuery("SELECT id, login, role, password_hash").
		WithArgs(user.Login).WillReturnRows(pgxmock.NewRows([]string{"id", "login", "role", "password_hash"}).
		AddRow(user.ID, user.Login, user.Role, "password-hash"))
	account, hash, err := db.Credentials(ctx, user.Login)
	expectError(t, err, nil)
	if account != user || hash != "password-hash" {
		t.Fatalf("credentials mapped incorrectly: %+v", account)
	}
	user.CreatedAt = time.Date(2024, time.January, 8, 0, 0, 0, 0, time.UTC)
	pool.ExpectQuery("SELECT id, login, role, created_at").
		WillReturnRows(pgxmock.NewRows([]string{"id", "login", "role", "created_at"}).
			AddRow(user.ID, user.Login, user.Role, user.CreatedAt)).RowsWillBeClosed()
	list, err := db.Accounts(ctx)
	expectError(t, err, nil)
	if !reflect.DeepEqual(list, []domain.Account{user}) {
		t.Fatalf("accounts = %+v", list)
	}
}

func TestSessionQueries(t *testing.T) {
	db, pool := mockStore(t)
	ctx := t.Context()
	id, hash, csrf := int64(7), []byte("session-hash"), "csrf"
	expires := time.Date(2028, time.January, 8, 0, 0, 0, 0, time.UTC)
	pool.ExpectBegin()
	pool.ExpectExec("DELETE FROM sessions WHERE expires_at").WillReturnResult(pgxmock.NewResult("DELETE", 2))
	pool.ExpectExec("INSERT INTO sessions").WithArgs(hash, id, csrf, expires).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()
	pool.ExpectRollback().WillReturnError(pgx.ErrTxClosed)
	expectError(t, db.StoreSession(ctx, id, hash, csrf, expires), nil)
	pool.ExpectQuery("SELECT u.id, u.login, u.role, s.csrf_token .* s.expires_at>now").
		WithArgs(hash).WillReturnRows(pgxmock.NewRows([]string{"id", "login", "role", "csrf_token"}).
		AddRow(id, "user.hr", domain.HR, csrf))
	session, err := db.Session(ctx, hash)
	expectError(t, err, nil)
	if want := (domain.Session{Account: domain.Account{ID: id, Login: "user.hr", Role: domain.HR}, CSRF: csrf}); session != want {
		t.Fatalf("session = %+v, want %+v", session, want)
	}
	pool.ExpectExec("DELETE FROM sessions WHERE token_hash").WithArgs(hash).WillReturnResult(pgxmock.NewResult("DELETE", 1))
	expectError(t, db.RemoveSession(ctx, hash), nil)

	failure := errors.New("delete expired sessions failed")
	pool.ExpectBegin()
	pool.ExpectExec("DELETE FROM sessions WHERE expires_at").WillReturnError(failure)
	pool.ExpectRollback()
	pool.ExpectRollback().WillReturnError(pgx.ErrTxClosed)
	expectError(t, db.StoreSession(ctx, id, hash, csrf, expires), failure)
}

func TestChangeRoleTransaction(t *testing.T) {
	db, pool := mockStore(t)
	ctx := t.Context()
	actor, target := int64(1), int64(2)
	begin := func(role domain.Role) {
		pool.ExpectBegin()
		pool.ExpectExec(regexp.QuoteMeta(accountRoleLock)).WillReturnResult(pgxmock.NewResult("SELECT", 1))
		pool.ExpectQuery("SELECT role FROM users WHERE id").WithArgs(actor).
			WillReturnRows(pgxmock.NewRows([]string{"role"}).AddRow(role))
	}
	begin(domain.HR)
	pool.ExpectRollback()
	pool.ExpectRollback().WillReturnError(pgx.ErrTxClosed)
	expectError(t, db.ChangeRole(ctx, actor, target, domain.HR), domain.ErrForbidden)
	begin(domain.Admin)
	pool.ExpectExec("UPDATE users SET role").WithArgs(domain.HR, target).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectCommit()
	pool.ExpectRollback().WillReturnError(pgx.ErrTxClosed)
	expectError(t, db.ChangeRole(ctx, actor, target, domain.HR), nil)
}

func TestStatisticsSnapshot(t *testing.T) {
	db, pool := mockStore(t)
	pool.ExpectBeginTx(pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	pool.ExpectQuery("SELECT count").WillReturnRows(pgxmock.NewRows([]string{"total", "active", "users"}).
		AddRow(int64(3), int64(2), int64(4)))
	pool.ExpectQuery("SELECT d.name, count").WillReturnRows(pgxmock.NewRows([]string{"name", "total"}).
		AddRow("Кадры", int64(3)).AddRow("Логистика", int64(0))).RowsWillBeClosed()
	pool.ExpectCommit()
	pool.ExpectRollback().WillReturnError(pgx.ErrTxClosed)
	got, err := db.Statistics(t.Context())
	expectError(t, err, nil)
	want := domain.Statistics{Total: 3, Active: 2, Users: 4, Departments: []domain.DepartmentCount{
		{Name: "Кадры", Count: 3}, {Name: "Логистика", Count: 0},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("statistics = %+v, want %+v", got, want)
	}
}

func TestOpenErrors(t *testing.T) {
	if db, err := Open(t.Context(), "postgres://%"); db != nil || err == nil {
		t.Fatalf("invalid DSN: db=%v, error=%v", db, err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if db, err := Open(t.Context(), "postgres://hr@"+addr+"/hr?sslmode=disable&connect_timeout=1"); db != nil || err == nil {
		if db != nil {
			db.Close()
		}
		t.Fatalf("unavailable database: db=%v, error=%v", db, err)
	}
}
