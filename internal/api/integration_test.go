package api_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"hr-system/internal/api"
	"hr-system/internal/config"
	"hr-system/internal/contract"
	"hr-system/internal/domain"
	"hr-system/internal/postgres"
	"hr-system/internal/service"

	"github.com/jackc/pgx/v5"
)

const password = "Local-Test-19!"

func TestHTTPRouting(t *testing.T) {
	backend := httptest.NewServer(api.New(nil, nil, func(*http.Request) error { return nil }, api.BrowserOptions{}))
	t.Cleanup(backend.Close)
	apiBrowser := newBrowser(t, backend.URL)
	apiBrowser.request(t, http.MethodHead, "/healthz", nil, nil, http.StatusNoContent)
	apiBrowser.request(t, http.MethodHead, "/api/session", nil, nil, http.StatusUnauthorized)
	apiBrowser.request(t, http.MethodGet, "/api/login", nil, nil, http.StatusMethodNotAllowed)

	guest := newBrowser(t, backend.URL+"/browser")
	guest.request(t, http.MethodHead, "/api/session", nil, nil, http.StatusOK)
	guest.get(t, "/api/login", http.StatusMethodNotAllowed)
	guest.get(t, "/api/employees", http.StatusUnauthorized)
	guest.get(t, "/api/session", http.StatusOK).omits(t, "account")
}

func TestPostgresWorkflows(t *testing.T) {
	db, testURL := isolatedStore(t)
	ctx := t.Context()
	for range 2 {
		if err := db.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, account := range []struct {
		login string
		role  domain.Role
	}{{"demo.admin", domain.Admin}, {"demo.hr", domain.HR}} {
		hash, err := service.PasswordHash(account.login, password)
		if err != nil {
			t.Fatal(err)
		}
		for _, wantCreated := range []bool{true, false} {
			created, err := db.Bootstrap(ctx, account.login, hash, account.role)
			if err != nil || created != wantCreated {
				t.Fatalf("bootstrap %s: created=%v, error=%v", account.login, created, err)
			}
		}
		if account.role == domain.Admin {
			if _, err := db.Bootstrap(ctx, "another.admin", hash, domain.Admin); !errors.Is(err, postgres.ErrAdminExists) {
				t.Fatalf("second bootstrap admin: %v", err)
			}
		}
	}

	server := startServer(t, db)
	t.Run("registration and permissions in an existing session", func(t *testing.T) {
		guest := newBrowser(t, server.URL+"/browser")
		guest.get(t, "/api/employees", 401)
		guest.get(t, "/api/session", 200).omits(t, "account").omits(t, "author")
		guest.get(t, "/api/unknown", 404)
		guest.write(t, "POST", "/api/login", map[string]any{"login": "demo.admin", "password": "wrong"}, 401).
			contains(t, "Неверный логин или пароль")
		fields := map[string]any{
			"login": " New.User ", "password": password, "confirmation": "different", "role": "admin",
		}
		guest.write(t, "POST", "/api/register", fields, 400)
		delete(fields, "role")
		guest.write(t, "POST", "/api/register", fields, 422).contains(t, "Пароли не совпадают")
		fields["confirmation"] = password
		guest.request(t, "POST", "/api/register", fields, nil, 403)
		guest.write(t, "POST", "/api/register", fields, 201)
		guest.write(t, "POST", "/api/register", fields, 409)
		guest.login(t, "new.user", domain.Pending)
		guest.get(t, "/api/employees", 403).contains(t, "Доступ запрещён")
		guest.write(t, "POST", "/api/employees", nil, 403)
		guest.get(t, "/api/stats", 403)
		guest.get(t, "/api/accounts", 403)
		guest.get(t, "/api/session", 200).contains(t, "Автор для проверки")

		admin := newBrowser(t, server.URL+"/browser")
		admin.login(t, "demo.admin", domain.Admin)
		admin.get(t, "/api/employees", 403)
		admin.get(t, "/api/stats", 403)
		admin.get(t, "/api/accounts", 200).contains(t, "pending")
		target, _, err := db.Credentials(ctx, "new.user")
		if err != nil {
			t.Fatal(err)
		}
		actor, _, err := db.Credentials(ctx, "demo.admin")
		if err != nil {
			t.Fatal(err)
		}
		path := fmt.Sprintf("/api/accounts/%d/role", target.ID)
		admin.write(t, "PUT", fmt.Sprintf("/api/accounts/%d/role", actor.ID), map[string]any{"role": "hr"}, 403)
		admin.write(t, "PUT", path, map[string]any{"role": "invalid"}, 422)
		admin.write(t, "PUT", path, map[string]any{"role": "hr"}, 204)
		guest.get(t, "/api/session", 200).contains(t, `"Role":"hr"`)
		guest.get(t, "/api/employees", 200).contains(t, "Ёлкин")
		guest.write(t, "PUT", path, map[string]any{"role": "admin"}, 403)
		admin.write(t, "PUT", path, map[string]any{"role": "pending"}, 204)
		guest.get(t, "/api/employees", 403)
		guest.write(t, "POST", "/api/logout", nil, 204)
		guest.get(t, "/api/session", 200).omits(t, "account")

		// Two administrators cannot simultaneously remove each other's access.
		admin.write(t, "PUT", path, map[string]any{"role": "admin"}, 204)
		begin := make(chan struct{})
		results := make(chan error, 2)
		for _, ids := range [][2]int64{{actor.ID, target.ID}, {target.ID, actor.ID}} {
			go func() {
				<-begin
				results <- db.ChangeRole(t.Context(), ids[0], ids[1], domain.Pending)
			}()
		}
		close(begin)
		var changed, denied int
		for range 2 {
			err := <-results
			switch {
			case err == nil:
				changed++
			case errors.Is(err, domain.ErrForbidden):
				denied++
			default:
				t.Fatal(err)
			}
		}
		if changed != 1 || denied != 1 {
			t.Fatalf("concurrent role changes: changed=%d, denied=%d", changed, denied)
		}
	})
	t.Run("registry, directories, statistics and persistence", func(t *testing.T) {
		hr := newBrowser(t, server.URL+"/browser")
		hr.login(t, "demo.hr", domain.HR)
		hr.get(t, "/api/accounts", 403)
		hr.get(t, "/api/employees", 200).order(t, "Егорова", "Ёлкин", "Зайцева")
		hr.get(t, "/api/employees?sort=name-desc", 200).order(t, "Орлов", "Алексеева")
		hr.get(t, "/api/employees?sort=recent", 200).order(t, "Орлов", "Громов")
		hr.get(t, "/api/employees?sort=oldest", 200).order(t, "Громов", "Орлов")
		hr.get(t, "/api/employees?q="+url.QueryEscape("ЁЛКИН"), 200).contains(t, "Михаил Романович").omits(t, "Алексеева")
		hr.get(t, "/api/employees?q=hr-1003", 200).contains(t, "Васильева").omits(t, "Белов")
		var noEmployees []domain.Employee
		hr.get(t, "/api/employees?q=%25", 200).decode(t, &noEmployees)
		if len(noEmployees) != 0 {
			t.Fatalf("unexpected search results: %v", noEmployees)
		}
		hr.get(t, "/api/employees?sort=invalid", 422)
		hr.get(t, "/api/employees/999999", 404).contains(t, "not_found")

		departmentID := directoryID(t, db, domain.Departments, "Отдел кадров")
		positionID := directoryID(t, db, domain.Positions, "Специалист по кадрам")
		hr.get(t, fmt.Sprintf("/api/employees?department=%d&status=active", departmentID), 200).contains(t, "Алексеева").omits(t, "Белов")

		departments := "/api/directory/departments"
		hr.write(t, "DELETE", fmt.Sprintf("%s/%d", departments, departmentID), nil, 409).contains(t, "reference")
		hr.write(t, "POST", departments, map[string]any{"name": "отдел кадров"}, 409)
		positions := "/api/directory/positions"
		hr.get(t, "/api/directory/%70ositions", http.StatusOK).contains(t, "Специалист по кадрам")
		hr.write(t, "POST", positions, map[string]any{"name": "Проверка <b>тега</b>"}, 204)
		hr.get(t, positions, 200).contains(t, `Проверка \u003cb\u003eтега\u003c/b\u003e`)
		extra := directoryID(t, db, domain.Positions, "Проверка <b>тега</b>")
		itemPath := fmt.Sprintf("%s/%d", positions, extra)
		hr.write(t, "PUT", itemPath, map[string]any{"name": "Проверка должности"}, 204)
		hr.get(t, positions, 200).contains(t, "Проверка должности")
		hr.write(t, "DELETE", itemPath, nil, 204)

		accounts, err := db.Accounts(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		checkStats := func(total, active int64) {
			t.Helper()
			var stats domain.Statistics
			hr.get(t, "/api/stats", 200).contains(t, "Информационные технологии").decode(t, &stats)
			if stats.Total != total || stats.Active != active || stats.Users != int64(len(accounts)) {
				t.Fatalf("unexpected statistics: %+v", stats)
			}
		}
		checkStats(12, 8)
		collection := "/api/employees"
		fields := map[string]any{
			"name": "Тестов Виктор Ильич", "number": "QA-0019", "hired": "2023-02-01",
			"department_id": departmentID, "position_id": positionID, "status": "active",
		}
		hr.request(t, "POST", collection, fields, nil, 403).contains(t, "Проверка формы не пройдена")
		hr.request(t, "POST", collection, fields, map[string]string{
			"Origin": "https://example.invalid", "X-CSRF-Token": hr.token(t),
		}, 403)
		fields["hired"] = "2099-01-01"
		hr.write(t, "POST", collection, fields, 422).contains(t, "дату приёма")
		fields["hired"], fields["number"] = "2023-02-01", "HR-1001"
		hr.write(t, "POST", collection, fields, 409).contains(t, "duplicate")
		fields["number"], fields["position_id"] = "QA-0019", 999999
		hr.write(t, "POST", collection, fields, 409).contains(t, "reference")
		fields["position_id"] = positionID
		var created contract.ID
		hr.write(t, "POST", collection, fields, 201).decode(t, &created)
		card := fmt.Sprintf("%s/%d", collection, created.ID)
		hr.get(t, card, 200).contains(t, "Тестов Виктор Ильич").contains(t, "2023-02-01")
		checkStats(13, 9)
		fields["status"], fields["name"] = "leave", "Тестов Виктор Олегович"
		hr.write(t, "PUT", card, fields, 200)
		hr.get(t, card, 200).contains(t, "Тестов Виктор Олегович").contains(t, "leave")
		checkStats(13, 8)

		// Recreate the server and pool. The browser keeps its session cookie.
		server.Close()
		reopened, err := postgres.Open(t.Context(), testURL)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(reopened.Close)
		if err := reopened.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
		hr.base = startServer(t, reopened).URL + "/browser"
		hr.get(t, card, 200).contains(t, "Тестов Виктор Олегович")
		hr.write(t, "DELETE", card, nil, 204)
		hr.get(t, card, 404)
		checkStats(12, 8)
		hr.write(t, "POST", "/api/logout", nil, 204)
		hr.get(t, "/api/employees", 401)
	})
}

func isolatedStore(t *testing.T) (*postgres.Store, string) {
	t.Helper()
	raw := os.Getenv("HR_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("HR_TEST_DATABASE_URL не задан. Укажите URL проверочной базы PostgreSQL.")
	}
	conn, err := pgx.Connect(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	var random [8]byte
	rand.Read(random[:])
	schema := fmt.Sprintf("hr_test_%x", random)
	identifier := pgx.Identifier{schema}.Sanitize()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+identifier+" CASCADE"); err != nil {
			t.Errorf("drop test schema %s: %v", schema, err)
		}
		_ = conn.Close(ctx)
	})
	if _, err := conn.Exec(t.Context(), "CREATE SCHEMA "+identifier); err != nil {
		t.Fatal(err)
	}
	dsn, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	params := dsn.Query()
	params.Set("search_path", schema)
	dsn.RawQuery = params.Encode()
	db, err := postgres.Open(t.Context(), dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db, dsn.String()
}

func startServer(t *testing.T, db *postgres.Store) *httptest.Server {
	t.Helper()
	accounts, err := service.NewAccounts(db)
	if err != nil {
		t.Fatal(err)
	}
	backend := httptest.NewServer(api.New(accounts, service.NewPersonnel(db), func(r *http.Request) error {
		return db.Ping(r.Context())
	}, api.BrowserOptions{Author: config.Author{Name: "Автор для проверки"}}))
	t.Cleanup(backend.Close)
	direct := newBrowser(t, backend.URL)
	direct.get(t, "/api/employees", 401)
	var hr contract.LoginResult
	direct.request(t, "POST", "/api/login", map[string]any{"login": "demo.hr", "password": password}, nil, 200).decode(t, &hr)
	headers := map[string]string{"Authorization": "Bearer " + hr.Token}
	direct.request(t, "PUT", fmt.Sprintf("/api/accounts/%d/role", hr.Account.ID), map[string]any{"role": "admin"}, headers, 403)
	direct.request(t, "POST", "/api/logout", nil, headers, 204)
	return backend
}

func directoryID(t *testing.T, db *postgres.Store, kind domain.Directory, name string) int64 {
	t.Helper()
	items, err := db.Directory(t.Context(), kind)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Name == name {
			return item.ID
		}
	}
	t.Fatalf("directory item %q is missing", name)
	return 0
}

type browser struct {
	client *http.Client
	base   string
}

func newBrowser(t *testing.T, base string) browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return browser{base: base, client: &http.Client{
		Jar: jar, Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (b browser) login(t *testing.T, login string, role domain.Role) {
	t.Helper()
	reply := b.write(t, "POST", "/api/login", map[string]any{"login": login, "password": password}, 200).omits(t, `"token"`)
	var account domain.Account
	reply.decode(t, &account)
	if account.Role != role {
		t.Fatalf("login role = %q, want %q", account.Role, role)
	}
	if cookies := strings.Join(reply.headers.Values("Set-Cookie"), "\n"); !strings.Contains(cookies, "hr_session=") ||
		!strings.Contains(cookies, "HttpOnly") || !strings.Contains(cookies, "SameSite=Strict") {
		t.Fatal("login did not set a protected session cookie")
	}
}

func (b browser) get(t *testing.T, path string, status int) response {
	t.Helper()
	return b.request(t, "GET", path, nil, nil, status)
}

func (b browser) token(t *testing.T) string {
	t.Helper()
	var session struct{ CSRF string }
	b.get(t, "/api/session", 200).decode(t, &session)
	if len(session.CSRF) != 64 {
		t.Fatal("CSRF token missing from session")
	}
	return session.CSRF
}

func (b browser) write(t *testing.T, method, path string, fields map[string]any, status int) response {
	t.Helper()
	return b.request(t, method, path, fields, map[string]string{"X-CSRF-Token": b.token(t)}, status)
}

func (b browser) request(t *testing.T, method, path string, fields map[string]any, headers map[string]string, status int) response {
	t.Helper()
	var body string
	if fields != nil {
		data, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		body = string(data)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, b.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if fields != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	reply, err := b.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer reply.Body.Close()
	data, err := io.ReadAll(reply.Body)
	if err != nil {
		t.Fatal(err)
	}
	if reply.StatusCode != status {
		t.Fatalf("%s %s: got %d, want %d\n%s", method, path, reply.StatusCode, status, data)
	}
	return response{string(data), reply.Header}
}

type response struct {
	body    string
	headers http.Header
}

func (r response) decode(t *testing.T, data any) {
	t.Helper()
	if err := json.Unmarshal([]byte(r.body), data); err != nil {
		t.Fatal(err)
	}
}

func (r response) contains(t *testing.T, value string) response {
	t.Helper()
	if !strings.Contains(r.body, value) {
		t.Errorf("response missing %q", value)
	}
	return r
}

func (r response) omits(t *testing.T, value string) response {
	t.Helper()
	if strings.Contains(r.body, value) {
		t.Errorf("unexpected value %q in response", value)
	}
	return r
}

func (r response) order(t *testing.T, values ...string) {
	t.Helper()
	previous := -1
	for _, value := range values {
		index := strings.Index(r.body, value)
		if index <= previous {
			t.Fatalf("wrong order or missing row: %v", values)
		}
		previous = index
	}
}
