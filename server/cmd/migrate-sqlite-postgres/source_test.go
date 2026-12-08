package main

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestSQLiteSourceDSN(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "source ?#%.db")
	for _, invalid := range []string{"", filepath.Join(dir, "missing.db"), dir} {
		if _, err := sqliteSourceDSN(invalid); err == nil {
			t.Errorf("accepted invalid source %q", invalid)
		}
	}
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	dsn, err := sqliteSourceDSN(path)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "file" || u.Path != path || u.Query().Get("mode") != "ro" || u.Query().Get("_busy_timeout") != "10000" {
		t.Fatalf("unexpected source DSN: %s", dsn)
	}
}
