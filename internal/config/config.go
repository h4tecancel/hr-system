// Package config loads the local runtime and author settings.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

type Author struct {
	Name, Group, Contact, Experience, Started, Finished string
}

type Config struct {
	DatabaseURL   string `json:"database_url"`
	SecureCookies bool   `json:"secure_cookies"`
	Author        Author
}

func Load(path string) (Config, error) {
	if path == "" {
		path = "config.json"
	}
	file, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("откройте %s: %w", path, err)
	}
	defer file.Close()
	var data struct {
		Config
		// Accept the address from older configurations. HR_API_ADDR sets the API address.
		Listen string `json:"listen"`
	}
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&data); err != nil {
		return Config{}, fmt.Errorf("прочитайте настройки %s: %w", path, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("в файле %s ожидается один объект JSON", path)
	}
	return data.Config, nil
}
