// Package config reads settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/joho/godotenv"
)

// Load reads .env if there is one. It exists only on the laptop, and values
// already set outside win over it.
func Load() error {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read .env: %w", err)
	}
	return nil
}

// Optional returns a setting, or "" if it is missing.
func Optional(name string) string {
	return os.Getenv(name)
}

// Require returns a setting, or an error if it is missing.
func Require(name string) (string, error) {
	value := os.Getenv(name)
	if value == "" {
		return "", fmt.Errorf("%s is not set", name)
	}
	return value, nil
}
