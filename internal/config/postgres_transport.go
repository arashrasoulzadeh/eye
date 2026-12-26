package config

import (
	"crypto/tls"
	"fmt"
	"net"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

func (c *Config) validateProductionPostgresTransport() error {
	for _, entry := range []struct{ name, dsn string }{
		{"database_url", c.DatabaseURL}, {"ingest_database_url", c.IngestDatabaseURL},
	} {
		if strings.TrimSpace(entry.dsn) == "" {
			continue
		}
		if err := validatePostgresTransport(entry.dsn, c.AllowComposePostgresPlaintext); err != nil {
			return fmt.Errorf("%s must use verified TLS for remote production connections", entry.name)
		}
	}
	return nil
}

// Inspect every parsed fallback, including libpq environment overrides.
// Never include the connection string in errors.
func validatePostgresTransport(dsn string, allowCompose bool) error {
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("invalid PostgreSQL configuration")
	}
	valid := func(host string, config *tls.Config) bool {
		ip := net.ParseIP(host)
		return strings.HasPrefix(host, "/") || strings.EqualFold(host, "localhost") ||
			(allowCompose && host == "postgres") ||
			(ip != nil && ip.IsLoopback()) ||
			(host != "" && config != nil && !config.InsecureSkipVerify && config.ServerName != "")
	}
	if !valid(cfg.Host, cfg.TLSConfig) {
		return fmt.Errorf("unverified connection")
	}
	for _, fallback := range cfg.Fallbacks {
		if !valid(fallback.Host, fallback.TLSConfig) {
			return fmt.Errorf("unverified fallback")
		}
	}
	return nil
}
