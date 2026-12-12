// Package api serves the internal JSON API used by the frontend.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"hr-system/internal/contract"
	"hr-system/internal/domain"
	"hr-system/internal/httpserver"
	"hr-system/internal/service"
	"hr-system/internal/token"
)

type handler struct {
	accounts  *service.Accounts
	personnel *service.Personnel
}

func New(accounts *service.Accounts, personnel *service.Personnel, ready func(*http.Request) error, options BrowserOptions) http.Handler {
	a := &handler{accounts: accounts, personnel: personnel}
	router := chi.NewRouter()
	router.Use(apiHeaders, httpserver.CanonicalPath)
	httpserver.Get(router, "/healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := ready(r); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	router.Post("/api/login", a.login)
	router.Post("/api/register", a.register)
	httpserver.Get(router, "/api/session", a.require("", func(w http.ResponseWriter, _ *http.Request, session domain.Session, _ string) {
		respond(w, http.StatusOK, session, nil)
	}))
	router.Post("/api/logout", a.require("", func(w http.ResponseWriter, r *http.Request, _ domain.Session, credential string) {
		respond(w, http.StatusNoContent, nil, a.accounts.Logout(r.Context(), credential))
	}))
	a.dataRoutes(router, a.require)
	browser := &browserHandler{api: a, options: options}
	router.Route("/browser", browser.routes)
	return router
}

func (a *handler) dataRoutes(router chi.Router, require func(domain.Role, action) http.HandlerFunc) {
	httpserver.Get(router, "/api/accounts", require(domain.Admin, withoutSession(a.accountList)))
	router.Put("/api/accounts/{id}/role", require(domain.Admin, a.changeRole))
	httpserver.Get(router, "/api/employees", require(domain.HR, withoutSession(a.employees)))
	router.Post("/api/employees", require(domain.HR, withoutSession(a.saveEmployee)))
	httpserver.Get(router, "/api/employees/{id}", require(domain.HR, withoutSession(a.employee)))
	router.Put("/api/employees/{id}", require(domain.HR, withoutSession(a.saveEmployee)))
	router.Delete("/api/employees/{id}", require(domain.HR, withoutSession(a.deleteEmployee)))
	httpserver.Get(router, "/api/directory/{kind}", require(domain.HR, withoutSession(a.directory)))
	router.Post("/api/directory/{kind}", require(domain.HR, withoutSession(a.saveDirectory)))
	router.Put("/api/directory/{kind}/{id}", require(domain.HR, withoutSession(a.saveDirectory)))
	router.Delete("/api/directory/{kind}/{id}", require(domain.HR, withoutSession(a.deleteDirectory)))
	httpserver.Get(router, "/api/stats", require(domain.HR, withoutSession(a.statistics)))
}

func apiHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

type action func(http.ResponseWriter, *http.Request, domain.Session, string)

func withoutSession(next http.HandlerFunc) action {
	return func(w http.ResponseWriter, r *http.Request, _ domain.Session, _ string) {
		next(w, r)
	}
}

func (a *handler) require(role domain.Role, next action) http.HandlerFunc {
	return a.requireSession(role, next, func(r *http.Request) string {
		credential, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !found {
			return ""
		}
		return credential
	})
}

func (a *handler) session(r *http.Request, credential string) (domain.Session, error) {
	if !token.Valid(credential) {
		return domain.Session{}, contract.ErrUnauthorized
	}
	session, err := a.accounts.Session(r.Context(), credential)
	if errors.Is(err, domain.ErrNotFound) {
		err = contract.ErrUnauthorized
	}
	return session, err
}

func (a *handler) requireSession(role domain.Role, next action, credentialFor func(*http.Request) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		credential := credentialFor(r)
		session, err := a.session(r, credential)
		if err != nil {
			respond(w, 0, nil, err)
			return
		}
		if role != "" && session.Account.Role != role {
			respond(w, 0, nil, domain.ErrForbidden)
			return
		}
		next(w, r, session, credential)
	}
}

func readInput(w http.ResponseWriter, r *http.Request, input any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeProblem(w, http.StatusUnsupportedMediaType, "bad_request", "Ожидается Content-Type application/json.")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil {
		writeProblem(w, http.StatusBadRequest, "bad_request", "Некорректное тело запроса.")
		return false
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		writeProblem(w, http.StatusBadRequest, "bad_request", "Ожидается один объект JSON.")
		return false
	}
	return true
}

func positiveID(value string) (int64, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == value
}

func requiredID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := positiveID(r.PathValue("id"))
	if !ok {
		respond(w, 0, nil, domain.ErrNotFound)
	}
	return id, ok
}

func writeProblem(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, contract.Problem{Code: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	if value != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
	w.WriteHeader(status)
	if value != nil {
		_ = json.NewEncoder(w).Encode(value)
	}
}

func respond(w http.ResponseWriter, status int, result any, err error) {
	var validation contract.ValidationError
	switch {
	case err == nil:
		writeJSON(w, status, result)
	case errors.As(err, &validation):
		writeProblem(w, http.StatusUnprocessableEntity, "validation", validation.Error())
	case errors.Is(err, contract.ErrUnauthorized):
		writeProblem(w, http.StatusUnauthorized, "unauthorized", "Войдите в систему.")
	case errors.Is(err, contract.ErrInvalidCredentials):
		writeProblem(w, http.StatusUnauthorized, "invalid_credentials", "Неверный логин или пароль.")
	case errors.Is(err, contract.ErrOwnRole):
		writeProblem(w, http.StatusForbidden, "own_role", "Администратор не может изменить собственную роль.")
	case errors.Is(err, domain.ErrForbidden):
		writeProblem(w, http.StatusForbidden, "forbidden", "Доступ запрещён.")
	case errors.Is(err, domain.ErrNotFound):
		writeProblem(w, http.StatusNotFound, "not_found", "Запись не найдена.")
	case errors.Is(err, domain.ErrDuplicate):
		writeProblem(w, http.StatusConflict, "duplicate", "Запись с таким значением уже существует.")
	case errors.Is(err, domain.ErrReference):
		writeProblem(w, http.StatusConflict, "reference", "Операция нарушает связь со справочником или сотрудником.")
	default:
		log.Printf("Ошибка API: %v", err)
		writeProblem(w, http.StatusInternalServerError, "internal", "Не удалось выполнить операцию.")
	}
}

func (a *handler) register(w http.ResponseWriter, r *http.Request) {
	var input contract.Credentials
	if !readInput(w, r, &input) {
		return
	}
	err := a.accounts.Register(r.Context(), input.Login, input.Password, input.Confirmation)
	respond(w, http.StatusCreated, nil, err)
}

func (a *handler) login(w http.ResponseWriter, r *http.Request) {
	a.authenticate(w, r, func(result contract.LoginResult) {
		respond(w, http.StatusOK, result, nil)
	})
}

func (a *handler) authenticate(w http.ResponseWriter, r *http.Request, success func(contract.LoginResult)) {
	var input contract.Credentials
	if !readInput(w, r, &input) {
		return
	}
	user, credential, err := a.accounts.Login(r.Context(), input.Login, input.Password)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	success(contract.LoginResult{Account: user, Token: credential})
}

func (a *handler) accountList(w http.ResponseWriter, r *http.Request) {
	accounts, err := a.accounts.List(r.Context())
	respond(w, http.StatusOK, accounts, err)
}

func (a *handler) changeRole(w http.ResponseWriter, r *http.Request, session domain.Session, _ string) {
	id, ok := requiredID(w, r)
	if !ok {
		return
	}
	var input contract.RoleInput
	if !readInput(w, r, &input) {
		return
	}
	err := a.accounts.ChangeRole(r.Context(), session.Account.ID, id, input.Role)
	respond(w, http.StatusNoContent, nil, err)
}

func (a *handler) employees(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := domain.EmployeeFilter{
		Search: q.Get("q"), Status: domain.Status(q.Get("status")), Sort: domain.EmployeeSort(q.Get("sort")),
	}
	if value := q.Get("department"); value != "" {
		id, ok := positiveID(value)
		if !ok {
			respond(w, 0, nil, contract.ValidationError("Выберите подразделение из списка."))
			return
		}
		filter.DepartmentID = id
	}
	employees, err := a.personnel.Employees(r.Context(), filter)
	respond(w, http.StatusOK, employees, err)
}

func (a *handler) employee(w http.ResponseWriter, r *http.Request) {
	if id, ok := requiredID(w, r); ok {
		result, err := a.personnel.Employee(r.Context(), id)
		respond(w, http.StatusOK, result, err)
	}
}

func (a *handler) saveEmployee(w http.ResponseWriter, r *http.Request) {
	var id int64
	status := http.StatusCreated
	if r.Method == http.MethodPut {
		var ok bool
		id, ok = requiredID(w, r)
		if !ok {
			return
		}
		status = http.StatusOK
	}
	var input contract.EmployeeInput
	if !readInput(w, r, &input) {
		return
	}
	id, err := a.personnel.SaveEmployee(r.Context(), id, input)
	respond(w, status, contract.ID{ID: id}, err)
}

func (a *handler) deleteEmployee(w http.ResponseWriter, r *http.Request) {
	if id, ok := requiredID(w, r); ok {
		respond(w, http.StatusNoContent, nil, a.personnel.DeleteEmployee(r.Context(), id))
	}
}

func directoryKind(w http.ResponseWriter, r *http.Request) (domain.Directory, bool) {
	kind := domain.Directory(r.PathValue("kind"))
	if !kind.Valid() {
		respond(w, 0, nil, domain.ErrNotFound)
		return "", false
	}
	return kind, true
}

func (a *handler) directory(w http.ResponseWriter, r *http.Request) {
	if kind, ok := directoryKind(w, r); ok {
		items, err := a.personnel.Directory(r.Context(), kind)
		respond(w, http.StatusOK, items, err)
	}
}

func (a *handler) saveDirectory(w http.ResponseWriter, r *http.Request) {
	kind, ok := directoryKind(w, r)
	if !ok {
		return
	}
	var id int64
	if r.Method == http.MethodPut {
		id, ok = requiredID(w, r)
		if !ok {
			return
		}
	}
	var input contract.NameInput
	if !readInput(w, r, &input) {
		return
	}
	respond(w, http.StatusNoContent, nil, a.personnel.SaveDirectoryItem(r.Context(), kind, id, input.Name))
}

func (a *handler) deleteDirectory(w http.ResponseWriter, r *http.Request) {
	kind, ok := directoryKind(w, r)
	if !ok {
		return
	}
	if id, ok := requiredID(w, r); ok {
		respond(w, http.StatusNoContent, nil, a.personnel.DeleteDirectoryItem(r.Context(), kind, id))
	}
}

func (a *handler) statistics(w http.ResponseWriter, r *http.Request) {
	result, err := a.personnel.Statistics(r.Context())
	respond(w, http.StatusOK, result, err)
}
