package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"

	"github.com/arashrasoulzadeh/eye/internal/retentionpolicy"
)

type Config struct {
	AllowComposePostgresPlaintext bool `mapstructure:"allow_compose_postgres_plaintext"`
	Port                int    `mapstructure:"port"`
	DBPath              string `mapstructure:"db_path"`
	DBDriver            string `mapstructure:"db_driver"`
	DatabaseURL         string `mapstructure:"database_url"`
	IngestDatabaseURL string `mapstructure:"ingest_database_url"`
	RequireScopedIngest bool `mapstructure:"require_scoped_ingest"`
	DBMigrationMode string `mapstructure:"db_migration_mode"`
	ClientSessionMode string `mapstructure:"client_session_mode"`
	MaterializedQuotaUsage bool `mapstructure:"materialized_quota_usage"`
	CORSOrigins         string `mapstructure:"cors_origins"`
	APIKeyTTLHours      int    `mapstructure:"api_key_ttl_hours"`
	BrokerURL           string `mapstructure:"broker_url"`
	BrokerStream        string `mapstructure:"broker_stream"`
	BrokerGroup         string `mapstructure:"broker_group"`
	BrokerConsumer      string `mapstructure:"broker_consumer"`
	EnablePostgresRLS   bool   `mapstructure:"enable_postgres_rls"`
	AdminKey            string `mapstructure:"admin_key"`
	APIKeySalt          string `mapstructure:"api_key_salt"`
	RetentionHours      int    `mapstructure:"retention_hours"`
	IngestReceiptRetentionHours int `mapstructure:"ingest_receipt_retention_hours"`
	IngestDrainMinEvents int `mapstructure:"ingest_drain_min_events"`
	IngestDrainAdaptiveMaxEvents int `mapstructure:"ingest_drain_adaptive_max_events"`
	IngestSamplingLowDepth int `mapstructure:"ingest_sampling_low_depth"`
	IngestSamplingHighDepth int `mapstructure:"ingest_sampling_high_depth"`
	SnapshotDir         string `mapstructure:"snapshot_dir"`
	PIIFields           string `mapstructure:"pii_fields"`
	PIIDetection        bool   `mapstructure:"pii_detection"`
	SchemaMode          string `mapstructure:"schema_mode"`
	DeadLetterNotifyURL string `mapstructure:"dead_letter_notify_url"`
	SMTPHost            string `mapstructure:"smtp_host"`
	SMTPPort            string `mapstructure:"smtp_port"`
	SMTPFrom            string `mapstructure:"smtp_from"`
	SMTPUser            string `mapstructure:"smtp_user"`
	SMTPPassword        string `mapstructure:"smtp_password"`
	OTLPEndpoint        string `mapstructure:"otlp_exporter_endpoint"`
	SessionDisableIP bool `mapstructure:"session_disable_ip"`
	SessionDisableUserAgent bool `mapstructure:"session_disable_user_agent"`
	SessionDisableDeviceInfo bool `mapstructure:"session_disable_device_info"`
	GeoIPDatabasePath   string `mapstructure:"geoip_database_path"`
	ModelRegistryDir    string `mapstructure:"model_registry_dir"`
}

var envFiles []string

func Load() (*Config, error) {
	if pflag.Lookup("env") == nil {
		pflag.StringSliceVar(&envFiles, "env", []string{}, "env files to load")
	}
	pflag.Parse()
	for _, f := range envFiles {
		viper.SetConfigFile(f)
		viper.SetConfigType("yaml")
		_ = viper.MergeInConfig()
		// try env file
		viper.SetConfigFile(f)
		viper.SetConfigType("env")
		_ = viper.MergeInConfig()
	}
	viper.AutomaticEnv()
	// AutomaticEnv alone does not make environment-only keys visible to Unmarshal.
	// Bind every declared setting, including options without defaults.
	for _, key := range []string{
		"allow_compose_postgres_plaintext",
		"port",
		"db_path",
		"db_driver",
		"database_url",
		"ingest_database_url",
		"require_scoped_ingest",
		"db_migration_mode",
		"client_session_mode",
		"materialized_quota_usage",
		"cors_origins",
		"api_key_ttl_hours",
		"broker_url",
		"broker_stream",
		"broker_group",
		"broker_consumer",
		"enable_postgres_rls",
		"admin_key",
		"api_key_salt",
		"retention_hours",
		"ingest_receipt_retention_hours",
		"ingest_drain_min_events",
		"ingest_drain_adaptive_max_events",
		"ingest_sampling_low_depth",
		"ingest_sampling_high_depth",
		"snapshot_dir",
		"pii_fields",
		"pii_detection",
		"schema_mode",
		"dead_letter_notify_url",
		"smtp_host",
		"smtp_port",
		"smtp_from",
		"smtp_user",
		"smtp_password",
		"otlp_exporter_endpoint",
		"session_disable_ip",
		"session_disable_user_agent",
		"session_disable_device_info",
		"geoip_database_path",
		"model_registry_dir",
	} {
		if err := viper.BindEnv(key); err != nil {
			return nil, fmt.Errorf("bind configuration key %s: %w", key, err)
		}
	}
	viper.SetDefault("port", 8080)
	viper.SetDefault("db_path", "eye.db")
	viper.SetDefault("db_driver", "sqlite")
	viper.SetDefault("db_migration_mode", "startup")
	viper.SetDefault("client_session_mode", "strict")
	viper.SetDefault("require_scoped_ingest", false)
	viper.SetDefault("materialized_quota_usage", false)
	viper.SetDefault("api_key_salt", "dev-insecure-salt")
	viper.SetDefault("admin_key", "dev-insecure-admin-key")
	viper.SetDefault("retention_hours", 24*30)
	viper.SetDefault("ingest_receipt_retention_hours", 24*30)
	viper.SetDefault("ingest_drain_min_events", 0)
	viper.SetDefault("ingest_drain_adaptive_max_events", 0)
	viper.SetDefault("ingest_sampling_low_depth", 50)
	viper.SetDefault("ingest_sampling_high_depth", 200)
	viper.SetDefault("snapshot_dir", "./snapshots")
	viper.SetDefault("session_disable_ip", false)
	viper.SetDefault("session_disable_user_agent", false)
	viper.SetDefault("session_disable_device_info", false)
	viper.SetDefault("geoip_database_path", "")
	viper.SetDefault("model_registry_dir", "./models")
	viper.SetDefault("broker_stream", "eye-events")
	viper.SetDefault("broker_group", "eye-consumers")
	viper.SetDefault("broker_consumer", "eye-server")
	c := &Config{}
	if err := viper.Unmarshal(c); err != nil {
		return nil, err
	}
	c.SchemaMode = strings.ToLower(strings.TrimSpace(c.SchemaMode))
	if c.SchemaMode == "" { c.SchemaMode = "off" }
	switch c.SchemaMode {
	case "off", "warn", "reject", "reject_versioned":
	default:
		return nil, fmt.Errorf("schema_mode must be off, warn, reject or reject_versioned")
	}
	c.ClientSessionMode = strings.ToLower(strings.TrimSpace(c.ClientSessionMode))
	switch c.ClientSessionMode {
	case "legacy", "dual", "strict":
	default:
		return nil, fmt.Errorf("client_session_mode must be legacy, dual or strict")
	}
	c.DBMigrationMode = strings.ToLower(strings.TrimSpace(c.DBMigrationMode))
	switch c.DBMigrationMode {
	case "startup", "only", "external":
	default:
		return nil, fmt.Errorf("db_migration_mode must be startup, only or external")
	}
	if c.DBMigrationMode == "external" && !c.IsPostgres() {
		return nil, fmt.Errorf("external migration mode requires PostgreSQL")
	}
	if c.RetentionHours < 0 || c.RetentionHours > retentionpolicy.MaxHours {
		return nil, fmt.Errorf("retention_hours must be between 0 and %d", retentionpolicy.MaxHours)
	}
	if c.IngestReceiptRetentionHours < 0 || c.IngestReceiptRetentionHours > 87600 {
		return nil, fmt.Errorf("ingest_receipt_retention_hours must be between 0 and 87600")
	}
	if c.IngestDrainAdaptiveMaxEvents != 0 && (c.IngestDrainAdaptiveMaxEvents < 500 || c.IngestDrainAdaptiveMaxEvents > 2000) {
		return nil, fmt.Errorf("ingest_drain_adaptive_max_events must be 0 or between 500 and 2000")
	}
	if c.IngestDrainMinEvents < 0 || c.IngestDrainMinEvents > 500 {
		return nil, fmt.Errorf("ingest_drain_min_events must be between 0 and 500")
	}
	// Parse the raw values as integers so weak configuration decoding cannot
	// silently truncate a fractional depth.
	low, lowErr := strconv.Atoi(viper.GetString("ingest_sampling_low_depth"))
	high, highErr := strconv.Atoi(viper.GetString("ingest_sampling_high_depth"))
	if lowErr != nil || highErr != nil || low < 1 || high <= low || high > 2000 {
		return nil, fmt.Errorf("sampling thresholds must be integers with 1 <= ingest_sampling_low_depth < ingest_sampling_high_depth <= 2000")
	}
	c.IngestSamplingLowDepth, c.IngestSamplingHighDepth = low, high
	// An explicitly configured secret file must not silently fall back to an
	// environment value or development default when the mount is broken.
	for _, secret := range []struct {
		name string
		value *string
	}{
		{"ADMIN_KEY", &c.AdminKey},
		{"API_KEY_SALT", &c.APIKeySalt},
		{"DATABASE_URL", &c.DatabaseURL},
		{"INGEST_DATABASE_URL", &c.IngestDatabaseURL},
	} {
		value, err := secretFromFile(secret.name, *secret.value)
		if err != nil {
			return nil, err
		}
		*secret.value = value
	}
	if c.RequireScopedIngest && (strings.TrimSpace(c.IngestDatabaseURL) == "" || strings.TrimSpace(c.DatabaseURL) == "") {
		return nil, fmt.Errorf("required scoped ingestion needs both runtime and ingestion database credentials")
	}
	if strings.TrimSpace(c.IngestDatabaseURL) != "" && (!c.IsPostgres() || !c.EnablePostgresRLS || c.DBMigrationMode != "external") {
		return nil, fmt.Errorf("ingest_database_url requires PostgreSQL, enabled RLS and external migration mode")
	}
	if c.MaterializedQuotaUsage && (!c.IsPostgres() || c.DBMigrationMode != "external") {
		return nil, fmt.Errorf("materialized_quota_usage requires externally migrated PostgreSQL")
	}
	return c, nil
}

func secretFromFile(name, current string) (string, error) {
	path := strings.TrimSpace(os.Getenv(name + "_FILE"))
	if path == "" {
		return current, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("cannot read configured %s_FILE", name)
	}
	value := strings.TrimSpace(string(data))
	if value == "" {
		return "", fmt.Errorf("configured %s_FILE is empty", name)
	}
	return value, nil
}

func (c *Config) Addr() string { return fmt.Sprintf(":%d", c.Port) }

// ValidateForProduction rejects credentials that are safe only for local
// development. Callers can keep the convenient development defaults while
// making production startup fail closed when EYE_ENV=production.
func (c *Config) ValidateForProduction() error {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("EYE_ENV")), "production") {
		switch strings.TrimSpace(c.AdminKey) {
		case "", "dev-insecure-admin-key", "dev-admin-key-1234567890", "replace-with-a-long-random-admin-key":
			return fmt.Errorf("admin_key must be explicitly configured in production")
		}
		switch strings.TrimSpace(c.APIKeySalt) {
		case "", "dev-insecure-salt", "replace-with-a-long-random-api-key-salt":
			return fmt.Errorf("api_key_salt must be explicitly configured in production")
		}
		if c.IsPostgres() {
			if err := c.validateProductionPostgresTransport(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Config) IsPostgres() bool {
	switch strings.ToLower(strings.TrimSpace(c.DBDriver)) {
	case "postgres", "postgresql", "timescale": return true
	default: return false
	}
}
