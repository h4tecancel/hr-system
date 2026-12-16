package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDefaultConfig(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	body := `{"database_url":"postgres://test/hr","secure_cookies":true,"author":{"name":"Иван Петров","group":"19"},"listen":"127.0.0.1:8000"}`
	if err := os.WriteFile("config.json", []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := Load("")
	want := Config{DatabaseURL: "postgres://test/hr", SecureCookies: true, Author: Author{Name: "Иван Петров", Group: "19"}}
	if err != nil || got != want {
		t.Fatalf("Load default = %+v, %v; want %+v", got, err, want)
	}
}

func TestLoadRejectsInvalidConfig(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "missing.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing config error = %v", err)
	}
	for _, tc := range []struct {
		name, input, message string
	}{
		{"unknown field", `{"extra":true}`, `unknown field "extra"`},
		{"wrong type", `{"secure_cookies":"yes"}`, "cannot unmarshal"},
		{"second object", `{} {}`, "ожидается один объект JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tc.input), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("Load error = %v, want %q", err, tc.message)
			}
		})
	}
}
