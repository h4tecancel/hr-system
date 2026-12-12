package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"hr-system/internal/contract"
	"hr-system/internal/domain"
	"hr-system/internal/token"

	"golang.org/x/crypto/bcrypt"
)

type AccountStore interface {
	Register(context.Context, string, string) error
	Credentials(context.Context, string) (domain.Account, string, error)
	StoreSession(context.Context, int64, []byte, string, time.Time) error
	Session(context.Context, []byte) (domain.Session, error)
	RemoveSession(context.Context, []byte) error
	Accounts(context.Context) ([]domain.Account, error)
	ChangeRole(context.Context, int64, int64, domain.Role) error
}

type Accounts struct {
	store           AccountStore
	unknownPassword []byte
}

func NewAccounts(store AccountStore) (*Accounts, error) {
	dummy, err := bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return &Accounts{store: store, unknownPassword: dummy}, nil
}

var loginPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,31}$`)

func NormalizeLogin(login string) string { return strings.ToLower(strings.TrimSpace(login)) }

func validateCredentials(login, password string) error {
	if !loginPattern.MatchString(login) {
		return contract.ValidationError("Логин должен содержать от 3 до 32 символов. Используйте латинские буквы, цифры, точку, дефис или подчёркивание. Начните с буквы или цифры.")
	}
	if utf8.RuneCountInString(password) < 8 || len(password) > 72 {
		return contract.ValidationError("Пароль должен содержать не менее 8 символов и занимать не более 72 байт.")
	}
	return nil
}

func PasswordHash(login, password string) (string, error) {
	if err := validateCredentials(login, password); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func (s *Accounts) Register(ctx context.Context, login, password, confirmation string) error {
	login = NormalizeLogin(login)
	if err := validateCredentials(login, password); err != nil {
		return err
	}
	if password != confirmation {
		return contract.ValidationError("Пароли не совпадают.")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.store.Register(ctx, login, string(hash))
}

func tokenHash(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}

func (s *Accounts) Login(ctx context.Context, login, password string) (domain.Account, string, error) {
	login = NormalizeLogin(login)
	if !loginPattern.MatchString(login) {
		return domain.Account{}, "", contract.ErrInvalidCredentials
	}
	user, storedHash, err := s.store.Credentials(ctx, login)
	hash := s.unknownPassword
	if err == nil {
		hash = []byte(storedHash)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return domain.Account{}, "", err
	}
	if len(password) > 72 {
		password = ""
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || user.ID == 0 {
		return domain.Account{}, "", contract.ErrInvalidCredentials
	}
	credential := token.New()
	if err := s.store.StoreSession(ctx, user.ID, tokenHash(credential), token.New(), time.Now().Add(contract.SessionLifetime)); err != nil {
		return domain.Account{}, "", err
	}
	return user, credential, nil
}

func (s *Accounts) Session(ctx context.Context, token string) (domain.Session, error) {
	return s.store.Session(ctx, tokenHash(token))
}

func (s *Accounts) Logout(ctx context.Context, token string) error {
	return s.store.RemoveSession(ctx, tokenHash(token))
}

func (s *Accounts) List(ctx context.Context) ([]domain.Account, error) {
	return s.store.Accounts(ctx)
}

func (s *Accounts) ChangeRole(ctx context.Context, actor, target int64, role domain.Role) error {
	if actor == target {
		return contract.ErrOwnRole
	}
	if !role.Valid() {
		return contract.ValidationError("Выберите роль из списка.")
	}
	return s.store.ChangeRole(ctx, actor, target, role)
}
