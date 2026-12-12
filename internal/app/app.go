// Package app starts the backend and wires the API, services and database.
package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"
	_ "time/tzdata"

	"hr-system/internal/api"
	"hr-system/internal/config"
	"hr-system/internal/domain"
	"hr-system/internal/httpserver"
	"hr-system/internal/postgres"
	"hr-system/internal/service"
)

func Main() {
	httpserver.Main(func(ctx context.Context) error {
		return run(ctx, os.Args[1:])
	})
}

func run(ctx context.Context, args []string) error {
	if len(args) > 1 || (len(args) == 1 && args[0] != "admin" && args[0] != "demo") {
		return errors.New("использование: go run ./cmd/server [admin|demo]")
	}
	databaseURL, addr := os.Getenv("HR_DATABASE_URL"), os.Getenv("HR_API_ADDR")
	configFile := os.Getenv("HR_CONFIG")
	var cfg config.Config
	if databaseURL == "" || (len(args) == 0 && configFile != "") {
		loaded, err := config.Load(configFile)
		if err != nil {
			return err
		}
		cfg = loaded
	}
	if databaseURL == "" {
		databaseURL = cfg.DatabaseURL
		if databaseURL == "" {
			return errors.New("укажите database_url в настройках или задайте HR_DATABASE_URL")
		}
	}
	if addr == "" {
		addr = "127.0.0.1:8081"
	}
	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	db, err := postgres.Open(initCtx, databaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Migrate(initCtx); err != nil {
		return err
	}
	if len(args) == 1 {
		return bootstrap(initCtx, db, args[0])
	}
	if raw := os.Getenv("HR_SEED_DEMO"); raw != "" {
		enabled, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("HR_SEED_DEMO: %w", err)
		}
		if enabled {
			if err := seedDemo(initCtx, db); err != nil {
				return err
			}
		}
	}
	cancel()

	accounts, err := service.NewAccounts(db)
	if err != nil {
		return err
	}
	browser, err := browserOptions(cfg)
	if err != nil {
		return err
	}
	router := api.New(accounts, service.NewPersonnel(db), func(r *http.Request) error {
		probe, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		return db.Ping(probe)
	}, browser)
	return httpserver.Serve(ctx, "API HR-системы", addr, router)
}

func browserOptions(cfg config.Config) (api.BrowserOptions, error) {
	options := api.BrowserOptions{Author: cfg.Author, SecureCookies: cfg.SecureCookies}
	if raw := os.Getenv("HR_SECURE_COOKIES"); raw != "" {
		secure, err := strconv.ParseBool(raw)
		if err != nil {
			return options, fmt.Errorf("HR_SECURE_COOKIES: %w", err)
		}
		options.SecureCookies = secure
	}
	return options, nil
}

func accountFromEnv(prefix string) (postgres.BootstrapAccount, error) {
	login := service.NormalizeLogin(os.Getenv(prefix + "_LOGIN"))
	hash, err := service.PasswordHash(login, os.Getenv(prefix+"_PASSWORD"))
	if err != nil {
		return postgres.BootstrapAccount{}, fmt.Errorf("проверьте %s_LOGIN и %s_PASSWORD: %w", prefix, prefix, err)
	}
	return postgres.BootstrapAccount{Login: login, PasswordHash: hash}, nil
}

func seedDemo(ctx context.Context, db *postgres.Store) error {
	admin, err := accountFromEnv("HR_ADMIN")
	if err != nil {
		return err
	}
	hr, err := accountFromEnv("HR_DEMO")
	if err != nil {
		return err
	}
	return db.SeedDemo(ctx, admin, hr)
}

func bootstrap(ctx context.Context, db *postgres.Store, mode string) error {
	role, prefix := domain.Admin, "HR_ADMIN"
	if mode == "demo" {
		role, prefix = domain.HR, "HR_DEMO"
	}
	account, err := accountFromEnv(prefix)
	if err != nil {
		return err
	}
	created, err := db.Bootstrap(ctx, account.Login, account.PasswordHash, role)
	if err != nil {
		return err
	}
	if created {
		log.Printf("Учётная запись %s создана", account.Login)
	} else {
		log.Printf("Учётная запись %s уже существует, используется прежний пароль", account.Login)
	}
	return nil
}
