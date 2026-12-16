package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
	"hr-system/internal/config"
	"hr-system/internal/contract"
)

func TestBrowserOptionsFromEnvironment(t *testing.T) {
	cfg := config.Config{Author: config.Author{Name: "Тест"}, SecureCookies: true}
	for _, tc := range []struct {
		raw           string
		secure, valid bool
	}{
		{"", true, true},
		{"false", false, true},
		{"1", true, true},
		{"invalid", true, false},
	} {
		t.Run("HR_SECURE_COOKIES="+tc.raw, func(t *testing.T) {
			t.Setenv("HR_SECURE_COOKIES", tc.raw)
			got, err := browserOptions(cfg)
			if got.Author != cfg.Author || got.SecureCookies != tc.secure || (err == nil) != tc.valid {
				t.Fatalf("browser options = %+v, %v", got, err)
			}
		})
	}
}

func TestBootstrapCredentialsFromEnvironment(t *testing.T) {
	t.Setenv("HR_TEST_BOOTSTRAP_LOGIN", "  Demo.Admin  ")
	t.Setenv("HR_TEST_BOOTSTRAP_PASSWORD", "short")
	var validation contract.ValidationError
	if _, err := accountFromEnv("HR_TEST_BOOTSTRAP"); !errors.As(err, &validation) ||
		!strings.Contains(err.Error(), "HR_TEST_BOOTSTRAP_PASSWORD") {
		t.Fatalf("invalid credentials error = %v", err)
	}
	const password = "Local-App-Unit-123!"
	t.Setenv("HR_TEST_BOOTSTRAP_PASSWORD", password)
	got, err := accountFromEnv("HR_TEST_BOOTSTRAP")
	if err != nil || got.Login != "demo.admin" {
		t.Fatalf("bootstrap login = %q, error = %v", got.Login, err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(got.PasswordHash), []byte(password)); err != nil {
		t.Fatalf("bootstrap hash does not match password: %v", err)
	}
}

func TestRunRejectsInvalidStartupInputs(t *testing.T) {
	t.Setenv("HR_DATABASE_URL", "")
	t.Setenv("HR_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	for _, args := range [][]string{{"wrong"}, {"admin", "demo"}} {
		if err := run(t.Context(), args); err == nil || !strings.Contains(err.Error(), "[admin|demo]") {
			t.Fatalf("run(%v) = %v", args, err)
		}
	}
	if err := run(t.Context(), nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("run without config = %v", err)
	}
	if err := os.WriteFile(os.Getenv("HR_CONFIG"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "HR_DATABASE_URL") {
		t.Fatalf("run without database address = %v", err)
	}
	t.Setenv("HR_DATABASE_URL", "postgres://%")
	if err := run(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "database_url") {
		t.Fatalf("run with invalid database address = %v", err)
	}
}
