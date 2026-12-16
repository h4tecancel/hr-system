package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"hr-system/internal/contract"
	"hr-system/internal/domain"
)

type loginStore struct {
	AccountStore
	hash                          string
	credentialError, sessionError error
}

func (s loginStore) Credentials(context.Context, string) (domain.Account, string, error) {
	if s.credentialError != nil {
		return domain.Account{}, "", s.credentialError
	}
	return domain.Account{ID: 1, Login: "local.user", Role: domain.HR}, s.hash, nil
}

func (s loginStore) StoreSession(context.Context, int64, []byte, string, time.Time) error {
	return s.sessionError
}

func TestLoginFailures(t *testing.T) {
	const password = "Local-Test-12345"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("storage unavailable")
	for _, tc := range []struct {
		name, login, password               string
		credentialError, sessionError, want error
	}{
		{"invalid login", "?", password, failure, nil, contract.ErrInvalidCredentials},
		{"unknown login", "local.user", password, domain.ErrNotFound, nil, contract.ErrInvalidCredentials},
		{"password too long", "local.user", strings.Repeat("ё", 37), nil, nil, contract.ErrInvalidCredentials},
		{"credentials lookup fails", "local.user", password, failure, nil, failure},
		{"session write fails", "local.user", password, nil, failure, failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			accounts := Accounts{
				store:           loginStore{hash: string(hash), credentialError: tc.credentialError, sessionError: tc.sessionError},
				unknownPassword: hash,
			}
			account, token, err := accounts.Login(t.Context(), tc.login, tc.password)
			if !errors.Is(err, tc.want) || account != (domain.Account{}) || token != "" {
				t.Fatalf("failed login returned account=%+v, token issued=%v, error=%v", account, token != "", err)
			}
		})
	}
}

func TestRegistrationValidationBeforeStore(t *testing.T) {
	accounts := Accounts{}
	for _, tc := range []struct{ name, login, password, confirmation string }{
		{"short login", "ab", "Test-12345", "Test-12345"},
		{"short password", "local.user", "1234567", "1234567"},
		{"password over byte limit", "local.user", strings.Repeat("я", 37), strings.Repeat("я", 37)},
		{"password confirmation differs", "local.user", "Test-12345", "Other-12345"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var validation contract.ValidationError
			if err := accounts.Register(t.Context(), tc.login, tc.password, tc.confirmation); !errors.As(err, &validation) {
				t.Fatalf("Register error = %v, want validation error", err)
			}
		})
	}
}
