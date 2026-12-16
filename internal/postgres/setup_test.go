package postgres

import (
	"errors"
	"regexp"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
	"hr-system/internal/domain"
)

func TestMigrateAppliesOnlyPendingFiles(t *testing.T) {
	db, pool := mockStore(t)
	files, err := sqlFiles.ReadDir("migrations")
	if err != nil || len(files) == 0 {
		t.Fatalf("embedded migrations: %v, error: %v", files, err)
	}
	for _, applied := range []bool{false, true} {
		pool.ExpectBegin()
		pool.ExpectExec(regexp.QuoteMeta("SELECT pg_advisory_xact_lock(7261901)")).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		pool.ExpectExec("CREATE TABLE IF NOT EXISTS schema_migrations").WillReturnResult(pgxmock.NewResult("CREATE", 0))
		for _, file := range files {
			name := file.Name()
			pool.ExpectQuery("SELECT EXISTS .*schema_migrations").WithArgs(name).
				WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(applied))
			if !applied {
				body, err := sqlFiles.ReadFile("migrations/" + name)
				if err != nil {
					t.Fatal(err)
				}
				pool.ExpectExec(regexp.QuoteMeta(string(body))).WillReturnResult(pgxmock.NewResult("CREATE", 0))
				pool.ExpectExec("INSERT INTO schema_migrations").WithArgs(name).WillReturnResult(pgxmock.NewResult("INSERT", 1))
			}
		}
		pool.ExpectCommit()
		// pgx defers a final rollback, which is a no-op on a closed transaction.
		pool.ExpectRollback().WillReturnError(pgx.ErrTxClosed)
		expectError(t, db.Migrate(t.Context()), nil)
	}
}

func TestBootstrapAdminTransaction(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		role                 domain.Role
		adminExists, created bool
		want                 error
	}{
		{name: "first admin", created: true},
		{name: "already admin", role: domain.Admin},
		{name: "different role", role: domain.HR, want: ErrBootstrapRole},
		{name: "second admin", adminExists: true, want: ErrAdminExists},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, pool := mockStore(t)
			const login, hash = "first.admin", "password-hash"
			pool.ExpectBegin()
			pool.ExpectExec(regexp.QuoteMeta(accountRoleLock)).WillReturnResult(pgxmock.NewResult("SELECT", 1))
			roles := pgxmock.NewRows([]string{"role"})
			if tc.role != "" {
				roles.AddRow(tc.role)
			}
			pool.ExpectQuery("SELECT role FROM users WHERE login").WithArgs(login).WillReturnRows(roles)
			if tc.role == "" {
				pool.ExpectQuery("SELECT EXISTS .*role='admin'").WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(tc.adminExists))
			}
			if tc.created {
				pool.ExpectExec("INSERT INTO users").WithArgs(login, hash, domain.Admin).WillReturnResult(pgxmock.NewResult("INSERT", 1))
			}
			if tc.want == nil {
				pool.ExpectCommit()
			} else {
				pool.ExpectRollback()
			}
			pool.ExpectRollback().WillReturnError(pgx.ErrTxClosed)
			created, err := db.Bootstrap(t.Context(), login, hash, domain.Admin)
			expectError(t, err, tc.want)
			if created != tc.created {
				t.Fatalf("created = %v, want %v", created, tc.created)
			}
		})
	}
}

func TestSeedDemoTransaction(t *testing.T) {
	admin := BootstrapAccount{Login: "demo.admin", PasswordHash: "admin-hash"}
	hr := BootstrapAccount{Login: "demo.hr", PasswordHash: "hr-hash"}
	failure := errors.New("demo insert failed")
	demo, err := sqlFiles.ReadFile("demo.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		initialized bool
		seedError   error
	}{
		{name: "empty database"},
		{name: "existing database", initialized: true},
		{name: "rollback after employee seed fails", seedError: failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, pool := mockStore(t)
			pool.ExpectBegin()
			pool.ExpectExec(regexp.QuoteMeta(accountRoleLock)).WillReturnResult(pgxmock.NewResult("SELECT", 1))
			pool.ExpectQuery("SELECT EXISTS .*FROM users").WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(tc.initialized))
			if !tc.initialized {
				pool.ExpectExec("INSERT INTO users").WithArgs(admin.Login, admin.PasswordHash, hr.Login, hr.PasswordHash).
					WillReturnResult(pgxmock.NewResult("INSERT", 2))
				insert := pool.ExpectExec(regexp.QuoteMeta(string(demo)))
				if tc.seedError != nil {
					insert.WillReturnError(tc.seedError)
				} else {
					insert.WillReturnResult(pgxmock.NewResult("INSERT", 12))
				}
			}
			if tc.seedError == nil {
				pool.ExpectCommit()
			} else {
				pool.ExpectRollback()
			}
			pool.ExpectRollback().WillReturnError(pgx.ErrTxClosed)
			expectError(t, db.SeedDemo(t.Context(), admin, hr), tc.seedError)
		})
	}
}
