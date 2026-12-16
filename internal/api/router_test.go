package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"hr-system/internal/config"
	"hr-system/internal/contract"
	"hr-system/internal/domain"
	"hr-system/internal/service"
	"hr-system/internal/token"
)

type accountStub struct {
	service.AccountStore
	account      domain.Account
	passwordHash string
	sessions     map[[32]byte]domain.Session
}

func (s *accountStub) Register(_ context.Context, login, hash string) error {
	if login == s.account.Login {
		return domain.ErrDuplicate
	}
	s.account = domain.Account{ID: 1, Login: login, Role: domain.Pending}
	s.passwordHash = hash
	return nil
}

func (s *accountStub) Credentials(_ context.Context, login string) (domain.Account, string, error) {
	if login != s.account.Login {
		return domain.Account{}, "", domain.ErrNotFound
	}
	return s.account, s.passwordHash, nil
}

func (s *accountStub) StoreSession(_ context.Context, id int64, hash []byte, csrf string, _ time.Time) error {
	if id != s.account.ID {
		return domain.ErrNotFound
	}
	s.sessions[[32]byte(hash)] = domain.Session{Account: s.account, CSRF: csrf}
	return nil
}

func (s *accountStub) Session(_ context.Context, hash []byte) (domain.Session, error) {
	session, ok := s.sessions[[32]byte(hash)]
	if !ok {
		return domain.Session{}, domain.ErrNotFound
	}
	return session, nil
}

func (s *accountStub) RemoveSession(_ context.Context, hash []byte) error {
	delete(s.sessions, [32]byte(hash))
	return nil
}

func (s *accountStub) Accounts(context.Context) ([]domain.Account, error) {
	return []domain.Account{s.account}, nil
}

func (s *accountStub) ChangeRole(_ context.Context, actor, target int64, role domain.Role) error {
	if actor != 99 || target != s.account.ID {
		return domain.ErrNotFound
	}
	s.account.Role = role
	return nil
}

func newAccountStub(t *testing.T) (*accountStub, *service.Accounts) {
	t.Helper()
	store := &accountStub{sessions: make(map[[32]byte]domain.Session)}
	accounts, err := service.NewAccounts(store)
	if err != nil {
		t.Fatal(err)
	}
	return store, accounts
}

func serve(t *testing.T, handler http.Handler, req *http.Request, status int) *httptest.ResponseRecorder {
	t.Helper()
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != status {
		t.Fatalf("%s %s: status = %d, want %d, response %s", req.Method, req.URL, res.Code, status, res.Body)
	}
	return res
}

func jsonRequest(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func decodeResponse[T any](t *testing.T, res *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(res.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode response %s: %v", res.Body, err)
	}
	return value
}

func TestBearerAccountLifecycle(t *testing.T) {
	store, accounts := newAccountStub(t)
	router := New(accounts, nil, nil, BrowserOptions{})
	const loginBody = `{"login":"  NEW.User  ","password":"Unit-Test-19!"}`
	const registration = `{"login":"  NEW.User  ","password":"Unit-Test-19!","confirmation":"Unit-Test-19!"}`
	serve(t, router, jsonRequest("POST", "/api/register", registration), http.StatusCreated)
	if store.account.Login != "new.user" {
		t.Fatalf("registered login = %q", store.account.Login)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(store.passwordHash), []byte("Unit-Test-19!")); err != nil {
		t.Fatalf("stored hash does not match password: %v", err)
	}
	serve(t, router, jsonRequest("POST", "/api/register", registration), http.StatusConflict)
	serve(t, router, jsonRequest("POST", "/api/login", `{"login":"new.user","password":"wrong"}`), http.StatusUnauthorized)
	res := serve(t, router, jsonRequest("POST", "/api/login", loginBody), http.StatusOK)
	login := decodeResponse[contract.LoginResult](t, res)
	if !token.Valid(login.Token) || login.Account != store.account {
		t.Fatalf("unexpected login response: %+v", login)
	}

	request := func(method, path, body, credential string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := jsonRequest(method, path, body)
		req.Header.Set("Authorization", "Bearer "+credential)
		return serve(t, router, req, status)
	}
	res = request("GET", "/api/session", "", login.Token, http.StatusOK)
	if session := decodeResponse[domain.Session](t, res); session.Account != login.Account || !token.Valid(session.CSRF) {
		t.Fatalf("unexpected session: %+v", session)
	}
	request("GET", "/api/accounts", "", login.Token, http.StatusForbidden)
	adminToken := token.New()
	store.sessions[sha256.Sum256([]byte(adminToken))] = domain.Session{
		Account: domain.Account{ID: 99, Role: domain.Admin},
	}
	res = request("GET", "/api/accounts", "", adminToken, http.StatusOK)
	if got := decodeResponse[[]domain.Account](t, res); !reflect.DeepEqual(got, []domain.Account{store.account}) {
		t.Fatalf("accounts = %+v", got)
	}
	request("PUT", "/api/accounts/01/role", `{"role":"hr"}`, adminToken, http.StatusNotFound)
	request("PUT", "/api/accounts/99/role", `{"role":"hr"}`, adminToken, http.StatusForbidden)
	request("PUT", "/api/accounts/1/role", `{"role":"owner"}`, adminToken, http.StatusUnprocessableEntity)
	request("PUT", "/api/accounts/1/role", `{"role":"hr"}`, adminToken, http.StatusNoContent)
	if store.account.Role != domain.HR {
		t.Fatalf("assigned role = %q", store.account.Role)
	}
	request("POST", "/api/logout", "", login.Token, http.StatusNoContent)
	request("GET", "/api/session", "", login.Token, http.StatusUnauthorized)
}

func TestBrowserSessionLifecycle(t *testing.T) {
	store, accounts := newAccountStub(t)
	author := config.Author{Name: "Test Author"}
	router := New(accounts, nil, nil, BrowserOptions{Author: author, SecureCookies: true})
	sessionPath := "/browser/api/session"
	res := serve(t, router, httptest.NewRequest("GET", sessionPath, nil), http.StatusOK)
	state := decodeResponse[browserState](t, res)
	csrfCookie := responseCookie(t, res, "__Host-hr_csrf")
	if state.Account != nil || state.Author != nil || !token.Valid(state.CSRF) ||
		csrfCookie.Value != state.CSRF || csrfCookie.MaxAge != 0 {
		t.Fatalf("guest state = %+v, cookie = %v", state, csrfCookie)
	}
	req := httptest.NewRequest("GET", sessionPath, nil)
	req.AddCookie(csrfCookie)
	res = serve(t, router, req, http.StatusOK)
	if got := decodeResponse[browserState](t, res); got.CSRF != state.CSRF || len(res.Result().Cookies()) != 0 {
		t.Fatalf("guest token unexpectedly rotated: %+v", got)
	}

	write := func(path, body string, cookie *http.Cookie, header string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := jsonRequest("POST", "/browser/api/"+path, body)
		req.AddCookie(cookie)
		req.Header.Set("X-CSRF-Token", header)
		req.Header.Set("Origin", "https://example.com")
		return serve(t, router, req, status)
	}
	const registration = `{"login":"browser.user","password":"Local-Unit-19!","confirmation":"Local-Unit-19!"}`
	write("register", registration, csrfCookie, "", http.StatusForbidden)
	write("register", registration, csrfCookie, state.CSRF, http.StatusCreated)
	res = write("login", `{"login":"browser.user","password":"Local-Unit-19!"}`, csrfCookie, state.CSRF, http.StatusOK)
	if got := decodeResponse[domain.Account](t, res); got != store.account || strings.Contains(res.Body.String(), "token") {
		t.Fatalf("unexpected browser login response: %s", res.Body)
	}
	sessionCookie := responseCookie(t, res, "__Host-hr_session")
	if !token.Valid(sessionCookie.Value) || sessionCookie.MaxAge != int(contract.SessionLifetime.Seconds()) ||
		responseCookie(t, res, "__Host-hr_csrf").MaxAge != -1 {
		t.Fatal("login did not set a session and expire the guest token")
	}
	req = httptest.NewRequest("GET", sessionPath, nil)
	req.AddCookie(sessionCookie)
	res = serve(t, router, req, http.StatusOK)
	authenticated := decodeResponse[browserState](t, res)
	if authenticated.Account == nil || *authenticated.Account != store.account ||
		authenticated.Author == nil || *authenticated.Author != author ||
		!token.Valid(authenticated.CSRF) || authenticated.CSRF == state.CSRF {
		t.Fatalf("unexpected authenticated state: %+v", authenticated)
	}
	write("logout", "", sessionCookie, state.CSRF, http.StatusForbidden)
	res = write("logout", "", sessionCookie, authenticated.CSRF, http.StatusNoContent)
	if responseCookie(t, res, "__Host-hr_session").MaxAge != -1 {
		t.Fatal("logout did not expire the session cookie")
	}
	req = httptest.NewRequest("GET", sessionPath, nil)
	req.AddCookie(sessionCookie)
	res = serve(t, router, req, http.StatusOK)
	if got := decodeResponse[browserState](t, res); got.Account != nil {
		t.Fatalf("ended session still authenticated: %+v", got)
	}
}

func responseCookie(t *testing.T, res *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range res.Result().Cookies() {
		if cookie.Name == name {
			if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode ||
				cookie.Path != "/" || cookie.Domain != "" {
				t.Fatalf("invalid cookie attributes: %v", cookie)
			}
			return cookie
		}
	}
	t.Fatalf("missing cookie %s", name)
	return nil
}

func TestCSRFPolicy(t *testing.T) {
	credential := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name, site, origin, header string
		valid                      bool
	}{
		{"same origin", "same-origin", "https://EXAMPLE.com", credential, true},
		{"no origin", "", "", credential, true},
		{"cross site", "cross-site", "", credential, false},
		{"foreign port", "", "https://example.com:8443", credential, false},
		{"foreign scheme", "", "ftp://example.com", credential, false},
		{"malformed origin", "", "https://%", credential, false},
		{"missing header", "", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/", nil)
			req.Header.Set("Sec-Fetch-Site", tc.site)
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("X-CSRF-Token", tc.header)
			if got := validCSRF(req, credential); got != tc.valid {
				t.Fatalf("validCSRF = %v, want %v", got, tc.valid)
			}
		})
	}
}

func TestAPIInputErrors(t *testing.T) {
	_, accounts := newAccountStub(t)
	router := New(accounts, nil, func(*http.Request) error { return errors.New("db unavailable") }, BrowserOptions{})
	res := serve(t, router, httptest.NewRequest("GET", "/healthz", nil), http.StatusServiceUnavailable)
	if res.Header().Get("Cache-Control") != "no-store" || res.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing API response headers: %v", res.Header())
	}
	for _, tc := range []struct {
		name, mediaType, body string
		status                int
	}{
		{"wrong media type", "text/plain", "{}", 415},
		{"malformed JSON", "application/json", "{", 400},
		{"unknown field", "application/json", `{"role":"admin"}`, 400},
		{"two documents", "application/json", "{} {}", 400},
		{"too large", "application/json", `{"login":"` + strings.Repeat("a", 64<<10) + `"}`, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := jsonRequest("POST", "/api/login", tc.body)
			req.Header.Set("Content-Type", tc.mediaType)
			res := serve(t, router, req, tc.status)
			if got := decodeResponse[contract.Problem](t, res); got.Code != "bad_request" {
				t.Fatalf("problem = %+v", got)
			}
		})
	}
}
