package main

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
)

// Treat the source as an existing filesystem path, never a caller-controlled DSN.
func sqliteSourceDSN(path string) (string, error) {
	if path == "" {
		return "", errors.New("SQLite source path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", errors.New("invalid SQLite source path")
	}
	info, err := os.Stat(absolute)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("SQLite source must be an existing regular file")
	}
	u := url.URL{Scheme: "file", Path: absolute, RawQuery: "mode=ro&_busy_timeout=10000"}
	return u.String(), nil
}
