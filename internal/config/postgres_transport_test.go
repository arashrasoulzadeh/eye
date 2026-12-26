package config

import (
	"strings"
	"testing"
)

func TestProductionRequiresVerifiedTLSForRemotePostgres(t *testing.T) {
	t.Setenv("EYE_ENV", "production")
	for _, tc := range []struct {
		url   string
		valid bool
	}{
		{"postgres://user:secret@db.example.test/eye?sslmode=disable", false},
		{"postgres://user:secret@db.example.test/eye?sslmode=prefer", false},
		{"postgres://user:secret@db.example.test/eye?sslmode=require", false},
		{"postgres://user:secret@db.example.test/eye?sslmode=verify-full", true},
		{"postgres://user:secret@127.0.0.1/eye?sslmode=disable", true},
	} {
		t.Run(tc.url, func(t *testing.T) {
			cfg := &Config{AdminKey: "configured-admin", APIKeySalt: "configured-salt", DBDriver: "postgres", DatabaseURL: tc.url}
			err := cfg.ValidateForProduction()
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
		})
	}
}

func TestProductionChecksIngestTransportAndFallbacks(t *testing.T) {
	t.Setenv("EYE_ENV", "production")
	cfg := &Config{
		AdminKey: "configured-admin", APIKeySalt: "configured-salt", DBDriver: "postgres",
		DatabaseURL:       "postgres://user:secret@db.example.test/eye?sslmode=verify-full",
		IngestDatabaseURL: "postgres://user:secret@other.example.test/eye?sslmode=prefer",
	}
	err := cfg.ValidateForProduction()
	if err == nil || !strings.Contains(err.Error(), "ingest_database_url") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("expected a redacted ingest transport error, got %v", err)
	}
	if err := validatePostgresTransport("host=localhost,remote.example.test user=test sslmode=disable", false); err == nil {
		t.Fatal("unverified remote fallback must be rejected")
	}
}

func TestComposePostgresPlaintextRequiresExplicitOptIn(t *testing.T) {
	t.Setenv("EYE_ENV", "production")
	cfg := &Config{
		AdminKey: "configured-admin", APIKeySalt: "configured-salt",
		DBDriver: "postgres", DatabaseURL: "postgres://user:secret@postgres/eye?sslmode=disable",
	}
	if err := cfg.ValidateForProduction(); err == nil {
		t.Fatal("plaintext Compose host must be rejected by default")
	}
	cfg.AllowComposePostgresPlaintext = true
	if err := cfg.ValidateForProduction(); err != nil {
		t.Fatalf("explicit Compose host opt-in rejected: %v", err)
	}
	cfg.IngestDatabaseURL = "postgres://user:secret@other.example.test/eye?sslmode=disable"
	if err := cfg.ValidateForProduction(); err == nil {
		t.Fatal("Compose opt-in must not allow other remote hosts")
	}
	if err := validatePostgresTransport("host=postgres,other.example.test user=test sslmode=disable", true); err == nil {
		t.Fatal("Compose opt-in must not allow unverified remote fallbacks")
	}
}
