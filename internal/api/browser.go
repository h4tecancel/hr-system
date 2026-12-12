package api

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"hr-system/internal/config"
	"hr-system/internal/contract"
	"hr-system/internal/domain"
	"hr-system/internal/httpserver"
	"hr-system/internal/token"
)

type BrowserOptions struct {
	Author        config.Author
	SecureCookies bool
}

type browserHandler struct {
	api     *handler
	options BrowserOptions
}

type browserState struct {
	Account *domain.Account `json:"account,omitempty"`
	CSRF    string          `json:"csrf"`
	Author  *config.Author  `json:"author,omitempty"`
}

func (b *browserHandler) routes(router chi.Router) {
	httpserver.Get(router, "/api/session", b.browserSession)
	router.Post("/api/login", b.guest(b.login))
	router.Post("/api/register", b.guest(b.api.register))
	router.Post("/api/logout", b.require("", b.logout))
	b.api.dataRoutes(router, b.require)
}

func (b *browserHandler) browserSession(w http.ResponseWriter, r *http.Request) {
	session, err := b.api.session(r, b.cookieToken(r, "session"))
	if err == nil {
		writeJSON(w, http.StatusOK, browserState{Account: &session.Account, CSRF: session.CSRF, Author: &b.options.Author})
		return
	}
	if !errors.Is(err, contract.ErrUnauthorized) {
		respond(w, 0, nil, err)
		return
	}
	csrf := b.cookieToken(r, "csrf")
	if csrf == "" {
		csrf = token.New()
		b.cookie(w, "csrf", csrf, 0)
	}
	writeJSON(w, http.StatusOK, browserState{CSRF: csrf})
}

func (b *browserHandler) login(w http.ResponseWriter, r *http.Request) {
	b.api.authenticate(w, r, func(result contract.LoginResult) {
		b.cookie(w, "csrf", "", -1)
		b.cookie(w, "session", result.Token, int(contract.SessionLifetime.Seconds()))
		writeJSON(w, http.StatusOK, result.Account)
	})
}

func (b *browserHandler) logout(w http.ResponseWriter, r *http.Request, _ domain.Session, credential string) {
	err := b.api.accounts.Logout(r.Context(), credential)
	if err == nil {
		b.cookie(w, "session", "", -1)
	}
	respond(w, http.StatusNoContent, nil, err)
}

func (b *browserHandler) guest(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if checkCSRF(w, r, b.cookieToken(r, "csrf")) {
			next(w, r)
		}
	}
}

func (b *browserHandler) require(role domain.Role, next action) http.HandlerFunc {
	return b.api.requireSession(role, func(w http.ResponseWriter, r *http.Request, session domain.Session, credential string) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || checkCSRF(w, r, session.CSRF) {
			next(w, r, session, credential)
		}
	}, func(r *http.Request) string {
		return b.cookieToken(r, "session")
	})
}

func (b *browserHandler) cookieName(name string) string {
	if b.options.SecureCookies {
		return "__Host-hr_" + name
	}
	return "hr_" + name
}

func (b *browserHandler) cookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: b.cookieName(name), Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: b.options.SecureCookies, SameSite: http.SameSiteStrictMode,
	})
}

func (b *browserHandler) cookieToken(r *http.Request, name string) string {
	cookie, err := r.Cookie(b.cookieName(name))
	if err != nil || !token.Valid(cookie.Value) {
		return ""
	}
	return cookie.Value
}

func checkCSRF(w http.ResponseWriter, r *http.Request, token string) bool {
	if validCSRF(r, token) {
		return true
	}
	writeProblem(w, http.StatusForbidden, "csrf", "Проверка формы не пройдена. Обновите страницу.")
	return false
}

func validCSRF(r *http.Request, token string) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(parsed.Host, r.Host) || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return false
		}
	}
	return len(token) == 64 && subtle.ConstantTimeCompare([]byte(token), []byte(r.Header.Get("X-CSRF-Token"))) == 1
}
