package api

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hr-system/internal/contract"
	"hr-system/internal/domain"
	"hr-system/internal/service"
	"hr-system/internal/token"
)

type personnelStub struct {
	employee  domain.Employee
	filter    domain.EmployeeFilter
	directory domain.DirectoryItem
}

func (s *personnelStub) Employee(_ context.Context, id int64) (domain.Employee, error) {
	if id != s.employee.ID || id == 0 {
		return domain.Employee{}, domain.ErrNotFound
	}
	return s.employee, nil
}

func (s *personnelStub) Employees(_ context.Context, filter domain.EmployeeFilter) ([]domain.Employee, error) {
	s.filter = filter
	return []domain.Employee{s.employee}, nil
}

func (s *personnelStub) CreateEmployee(_ context.Context, details domain.EmployeeDetails) (int64, error) {
	if s.employee.ID != 0 {
		return 0, domain.ErrDuplicate
	}
	s.employee = domain.Employee{ID: 7, EmployeeDetails: details}
	return s.employee.ID, nil
}

func (s *personnelStub) UpdateEmployee(_ context.Context, id int64, details domain.EmployeeDetails) error {
	if id != s.employee.ID {
		return domain.ErrNotFound
	}
	s.employee.EmployeeDetails = details
	return nil
}

func (s *personnelStub) DeleteEmployee(_ context.Context, id int64) error {
	if id != s.employee.ID {
		return domain.ErrNotFound
	}
	s.employee = domain.Employee{}
	return nil
}

func (s *personnelStub) Directory(_ context.Context, kind domain.Directory) ([]domain.DirectoryItem, error) {
	if kind != domain.Departments {
		return nil, domain.ErrNotFound
	}
	return []domain.DirectoryItem{s.directory}, nil
}

func (s *personnelStub) CreateDirectoryItem(_ context.Context, kind domain.Directory, name string) error {
	if kind != domain.Departments {
		return domain.ErrNotFound
	}
	s.directory = domain.DirectoryItem{ID: 3, Name: name}
	return nil
}

func (s *personnelStub) RenameDirectoryItem(_ context.Context, kind domain.Directory, id int64, name string) error {
	if kind != domain.Departments || id != s.directory.ID {
		return domain.ErrNotFound
	}
	s.directory.Name = name
	return nil
}

func (s *personnelStub) DeleteDirectoryItem(_ context.Context, kind domain.Directory, id int64) error {
	if kind != domain.Departments || id != s.directory.ID {
		return domain.ErrNotFound
	}
	if s.employee.ID != 0 && s.employee.DepartmentID == id {
		return domain.ErrReference
	}
	s.directory = domain.DirectoryItem{}
	return nil
}

func (s *personnelStub) Statistics(context.Context) (domain.Statistics, error) {
	return domain.Statistics{
		Total: 1, Active: 1, Users: 2,
		Departments: []domain.DepartmentCount{{Name: s.directory.Name, Count: 1}},
	}, nil
}

func TestPersonnelRoutes(t *testing.T) {
	accountStore, accounts := newAccountStub(t)
	credential := token.New()
	accountStore.sessions[sha256.Sum256([]byte(credential))] = domain.Session{
		Account: domain.Account{ID: 6, Role: domain.HR},
	}
	store := &personnelStub{}
	router := New(accounts, service.NewPersonnel(store), nil, BrowserOptions{})
	request := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := jsonRequest(method, "/api"+path, body)
		req.Header.Set("Authorization", "Bearer "+credential)
		return serve(t, router, req, status)
	}
	request("GET", "/directory/missing", "", http.StatusNotFound)
	request("POST", "/directory/departments", `{"name":" "}`, http.StatusUnprocessableEntity)
	request("POST", "/directory/departments", `{"name":"  Отдел кадров  "}`, http.StatusNoContent)
	res := request("GET", "/directory/departments", "", http.StatusOK)
	items := decodeResponse[[]domain.DirectoryItem](t, res)
	if len(items) != 1 || items[0] != (domain.DirectoryItem{ID: 3, Name: "Отдел кадров"}) {
		t.Fatalf("departments = %+v", items)
	}
	request("PUT", "/directory/departments/3", `{"name":"Персонал"}`, http.StatusNoContent)
	if store.directory.Name != "Персонал" {
		t.Fatalf("department name = %q", store.directory.Name)
	}

	const input = `{"name":"  Петров  Иван  ","number":" hr-19 ","hired":"2024-02-29","status":"active","department_id":3,"position_id":2}`
	request("POST", "/employees", "{}", http.StatusUnprocessableEntity)
	res = request("POST", "/employees", input, http.StatusCreated)
	if id := decodeResponse[contract.ID](t, res).ID; id != 7 {
		t.Fatalf("created employee ID = %d", id)
	}
	request("POST", "/employees", input, http.StatusConflict)
	res = request("GET", "/employees/7", "", http.StatusOK)
	employee := decodeResponse[domain.Employee](t, res)
	if employee.ID != 7 || employee.Name != "Петров Иван" || employee.Number != "HR-19" ||
		employee.Hired.Format("2006-01-02") != "2024-02-29" || employee.Status != domain.Active ||
		employee.DepartmentID != 3 || employee.PositionID != 2 {
		t.Fatalf("employee = %+v", employee)
	}
	request("GET", "/employees?department=0", "", http.StatusUnprocessableEntity)
	request("GET", "/employees?sort=wrong", "", http.StatusUnprocessableEntity)
	res = request("GET", "/employees?q=+HR-19+&department=3&status=active", "", http.StatusOK)
	if got := decodeResponse[[]domain.Employee](t, res); len(got) != 1 || got[0].ID != 7 {
		t.Fatalf("employees = %+v", got)
	}
	if want := (domain.EmployeeFilter{Search: "HR-19", DepartmentID: 3, Status: domain.Active, Sort: domain.ByName}); store.filter != want {
		t.Fatalf("store filter = %+v, want %+v", store.filter, want)
	}
	res = request("GET", "/stats", "", http.StatusOK)
	stats := decodeResponse[domain.Statistics](t, res)
	if stats.Total != 1 || stats.Active != 1 || stats.Users != 2 ||
		len(stats.Departments) != 1 || stats.Departments[0] != (domain.DepartmentCount{Name: "Персонал", Count: 1}) {
		t.Fatalf("statistics = %+v", stats)
	}
	request("PUT", "/employees/-7", input, http.StatusNotFound)
	res = request("PUT", "/employees/7", strings.Replace(input, "active", "leave", 1), http.StatusOK)
	if id := decodeResponse[contract.ID](t, res).ID; id != 7 || store.employee.Status != domain.OnLeave {
		t.Fatalf("update returned id=%d, stored status=%q", id, store.employee.Status)
	}
	request("DELETE", "/directory/departments/3", "", http.StatusConflict)
	request("DELETE", "/employees/7", "", http.StatusNoContent)
	request("GET", "/employees/7", "", http.StatusNotFound)
	request("DELETE", "/directory/departments/3", "", http.StatusNoContent)
	if store.directory.ID != 0 {
		t.Fatalf("department still present: %+v", store.directory)
	}
}
