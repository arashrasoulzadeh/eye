package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigAddr(t *testing.T) {
	os.Setenv("PORT", "9090")
	defer os.Unsetenv("PORT")

	cfg := &Config{Port: 9090}
	addr := cfg.Addr()
	if addr != ":9090" {
		t.Errorf("Addr() = %q, want :9090", addr)
	}
}

func TestValidateForProductionRejectsDevelopmentCredentials(t *testing.T) {
	os.Setenv("EYE_ENV", "production")
	defer os.Unsetenv("EYE_ENV")

	cfg := &Config{AdminKey: "dev-insecure-admin-key", APIKeySalt: "dev-insecure-salt"}
	if err := cfg.ValidateForProduction(); err == nil {
		t.Fatal("expected production validation to reject development credentials")
	}
}

func TestValidateForProductionRejectsMissingAdminKey(t *testing.T) {
	os.Setenv("EYE_ENV", "production")
	defer os.Unsetenv("EYE_ENV")

	cfg := &Config{APIKeySalt: "salt-from-secret"}
	if err := cfg.ValidateForProduction(); err == nil {
		t.Fatal("expected missing admin key to be rejected")
	}
}

func TestValidateForProductionRejectsMissingAPISalt(t *testing.T) {
	os.Setenv("EYE_ENV", "production")
	defer os.Unsetenv("EYE_ENV")

	cfg := &Config{AdminKey: "admin-from-secret"}
	if err := cfg.ValidateForProduction(); err == nil {
		t.Fatal("expected missing API key salt to be rejected")
	}
}

func TestValidateForProductionRejectsDevelopmentAdminWithValidSalt(t *testing.T) {
	os.Setenv("EYE_ENV", "production")
	defer os.Unsetenv("EYE_ENV")

	cfg := &Config{AdminKey: "dev-insecure-admin-key", APIKeySalt: "salt-from-secret"}
	if err := cfg.ValidateForProduction(); err == nil {
		t.Fatal("expected development admin key to be rejected")
	}
}

func TestValidateForProductionRejectsDevelopmentSaltWithValidAdmin(t *testing.T) {
	os.Setenv("EYE_ENV", "production")
	defer os.Unsetenv("EYE_ENV")

	cfg := &Config{AdminKey: "admin-from-secret", APIKeySalt: "dev-insecure-salt"}
	if err := cfg.ValidateForProduction(); err == nil {
		t.Fatal("expected development API key salt to be rejected")
	}
}

func TestValidateForProductionAllowsDevelopmentCredentialsOutsideProduction(t *testing.T) {
	os.Setenv("EYE_ENV", "development")
	defer os.Unsetenv("EYE_ENV")

	cfg := &Config{AdminKey: "dev-insecure-admin-key", APIKeySalt: "dev-insecure-salt"}
	if err := cfg.ValidateForProduction(); err != nil {
		t.Fatalf("development credentials should be allowed outside production: %v", err)
	}
}

func TestLoadReadsSecretFileOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin-key")
	if err := os.WriteFile(path, []byte("file-admin-key\n"), 0600); err != nil {
		t.Fatal(err)
	}
	os.Setenv("ADMIN_KEY_FILE", path)
	defer os.Unsetenv("ADMIN_KEY_FILE")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AdminKey != "file-admin-key" {
		t.Fatalf("admin key = %q, want file-admin-key", cfg.AdminKey)
	}
}

func TestValidateForProductionAcceptsConfiguredCredentials(t *testing.T) {
	os.Setenv("EYE_ENV", "production")
	defer os.Unsetenv("EYE_ENV")

	cfg := &Config{AdminKey: "admin-from-secret", APIKeySalt: "salt-from-secret"}
	if err := cfg.ValidateForProduction(); err != nil {
		t.Fatalf("expected configured production credentials to pass: %v", err)
	}
}


func TestLoadBindsEnvironmentOnlySettings(t *testing.T) {
	t.Setenv("CORS_ORIGINS", "https://analytics.example.test")
	t.Setenv("ENABLE_POSTGRES_RLS", "true")
	t.Setenv("BROKER_URL", "redis://broker:6379")
	t.Setenv("API_KEY_TTL_HOURS", "72")
	t.Setenv("PII_DETECTION", "true")
	t.Setenv("OTLP_EXPORTER_ENDPOINT", "http://otel:4318")
	t.Setenv("DATABASE_URL", "postgres://example.test/eye")
	t.Setenv("DATABASE_URL_FILE", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CORSOrigins != "https://analytics.example.test" ||
		!cfg.EnablePostgresRLS || cfg.BrokerURL != "redis://broker:6379" ||
		cfg.APIKeyTTLHours != 72 || !cfg.PIIDetection ||
		cfg.OTLPEndpoint != "http://otel:4318" ||
		cfg.DatabaseURL != "postgres://example.test/eye" {
		t.Fatal("one or more environment-only settings were not loaded")
	}
}

func TestLoadRejectsUnavailableExplicitSecretFiles(t *testing.T) {
	for _, name := range []string{"ADMIN_KEY", "API_KEY_SALT", "DATABASE_URL"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "existing-fallback")
			path := filepath.Join(t.TempDir(), "secret")
			t.Setenv(name+"_FILE", path)
			if _, err := Load(); err == nil {
				t.Fatal("missing explicit secret file silently accepted")
			}
			if err := os.WriteFile(path, []byte("  \n"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(); err == nil {
				t.Fatal("empty explicit secret file silently accepted")
			}
			if err := os.WriteFile(path, []byte("mounted-secret\n"), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			actual := map[string]string{"ADMIN_KEY": cfg.AdminKey, "API_KEY_SALT": cfg.APIKeySalt, "DATABASE_URL": cfg.DatabaseURL}[name]
			if actual != "mounted-secret" {
				t.Fatal("mounted secret did not override fallback")
			}
		})
	}
}

func TestIngestReceiptRetentionConfiguration(t *testing.T) {
	for _, tc := range []struct {
		value string
		want int
		invalid bool
	}{
		{"", 720, false}, {"0", 0, false}, {"168", 168, false},
		{"-1", 0, true}, {"87601", 0, true}, {"invalid", 0, true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("INGEST_RECEIPT_RETENTION_HOURS", tc.value)
			cfg, err := Load()
			if tc.invalid {
				if err == nil { t.Fatal("invalid receipt retention accepted") }
				return
			}
			if err != nil { t.Fatal(err) }
			if cfg.IngestReceiptRetentionHours != tc.want { t.Fatalf("retention=%d want %d", cfg.IngestReceiptRetentionHours, tc.want) }
		})
	}
}

func TestIngestDrainMinEventsConfiguration(t *testing.T) {
	for _, tc := range []struct{ value string; want int; invalid bool }{
		{"", 0, false}, {"0", 0, false}, {"250", 250, false}, {"500", 500, false}, {"-1", 0, true}, {"501", 0, true}, {"invalid", 0, true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("INGEST_DRAIN_MIN_EVENTS", tc.value)
			cfg, err := Load()
			if tc.invalid { if err == nil { t.Fatal("invalid drain floor accepted") }; return }
			if err != nil { t.Fatal(err) }
			if cfg.IngestDrainMinEvents != tc.want { t.Fatalf("floor=%d want %d", cfg.IngestDrainMinEvents, tc.want) }
		})
	}
}

func TestDatabaseMigrationModes(t *testing.T) {
	for _, tc := range []struct{ driver, mode, want string; invalid bool }{
		{"sqlite","","startup",false}, {"sqlite","only","only",false},
		{"sqlite","external","",true}, {"postgres","external","external",false},
		{"timescale"," ONLY ","only",false}, {"postgres","invalid","",true},
	} {
		t.Run(tc.driver+"/"+tc.mode,func(t *testing.T){
			t.Setenv("DB_DRIVER",tc.driver)
			t.Setenv("DB_MIGRATION_MODE",tc.mode)
			cfg,err:=Load()
			if tc.invalid { if err==nil { t.Fatal("invalid migration mode accepted") }; return }
			if err!=nil { t.Fatal(err) }
			if cfg.DBMigrationMode!=tc.want { t.Fatalf("mode=%q want %q",cfg.DBMigrationMode,tc.want) }
		})
	}
}

func TestSeparateIngestDatabaseConfiguration(t *testing.T) {
	t.Setenv("INGEST_DATABASE_URL","postgres://example.test/eye")
	t.Setenv("DB_DRIVER","postgres")
	t.Setenv("DB_MIGRATION_MODE","external")
	t.Setenv("ENABLE_POSTGRES_RLS","true")
	cfg,err:=Load()
	if err!=nil || cfg.IngestDatabaseURL!="postgres://example.test/eye" { t.Fatalf("valid scoped configuration: %v",err) }
	t.Setenv("ENABLE_POSTGRES_RLS","false")
	if _,err:=Load();err==nil { t.Fatal("accepted scoped credentials without RLS") }
	t.Setenv("ENABLE_POSTGRES_RLS","true")
	t.Setenv("DB_MIGRATION_MODE","startup")
	if _,err:=Load();err==nil { t.Fatal("accepted scoped credentials with startup migrations") }
}

func TestMaterializedQuotaConfiguration(t *testing.T) {
	t.Setenv("MATERIALIZED_QUOTA_USAGE","true")
	t.Setenv("DB_DRIVER","sqlite")
	t.Setenv("DB_MIGRATION_MODE","startup")
	if _,err:=Load();err==nil { t.Fatal("materialized usage enabled on SQLite") }
	t.Setenv("DB_DRIVER","postgres")
	if _,err:=Load();err==nil { t.Fatal("materialized usage enabled without external migrations") }
	t.Setenv("DB_MIGRATION_MODE","external")
	cfg,err:=Load()
	if err!=nil || !cfg.MaterializedQuotaUsage { t.Fatalf("valid configuration: %v",err) }
	t.Setenv("MATERIALIZED_QUOTA_USAGE","false")
	cfg,err=Load()
	if err!=nil || cfg.MaterializedQuotaUsage { t.Fatalf("disabled configuration: %v",err) }
}

func TestIngestDrainAdaptiveConfiguration(t *testing.T) {
	for _,tc:=range []struct{ raw string; want int; invalid bool }{
		{"",0,false},{"0",0,false},{"500",500,false},{"1000",1000,false},{"2000",2000,false},{"499",0,true},{"2001",0,true},{"-1",0,true},{"invalid",0,true},
	} {
		t.Run(tc.raw,func(t *testing.T){
			t.Setenv("INGEST_DRAIN_ADAPTIVE_MAX_EVENTS",tc.raw)
			cfg,err:=Load()
			if tc.invalid { if err==nil { t.Fatal("invalid adaptive cap accepted") };return }
			if err!=nil { t.Fatal(err) }
			if cfg.IngestDrainAdaptiveMaxEvents!=tc.want { t.Fatalf("adaptive=%d want=%d",cfg.IngestDrainAdaptiveMaxEvents,tc.want) }
		})
	}
}

func TestSessionPrivacyConfiguration(t *testing.T) {
	for _,flag:=range []string{"SESSION_DISABLE_IP","SESSION_DISABLE_USER_AGENT","SESSION_DISABLE_DEVICE_INFO"}{t.Setenv(flag,"true")}
	cfg,err:=Load()
	if err!=nil{t.Fatal(err)}
	if !cfg.SessionDisableIP||!cfg.SessionDisableUserAgent||!cfg.SessionDisableDeviceInfo{t.Fatal("privacy configuration not loaded")}
	for _,flag:=range []string{"SESSION_DISABLE_IP","SESSION_DISABLE_USER_AGENT","SESSION_DISABLE_DEVICE_INFO"}{t.Setenv(flag,"false")}
	cfg,err=Load()
	if err!=nil{t.Fatal(err)}
	if cfg.SessionDisableIP||cfg.SessionDisableUserAgent||cfg.SessionDisableDeviceInfo{t.Fatal("legacy behavior not restored")}
	t.Setenv("SESSION_DISABLE_IP","not-a-bool")
	if _,err:=Load();err==nil{t.Fatal("invalid privacy configuration accepted")}
}

func TestProductionRejectsShippedSampleCredentials(t *testing.T) {
	t.Setenv("EYE_ENV"," production ")
	for _,key:=range []string{"","  ","dev-insecure-admin-key","dev-admin-key-1234567890","replace-with-a-long-random-admin-key"} {
		cfg:=&Config{AdminKey:key,APIKeySalt:"actual-configured-salt"}
		if err:=cfg.ValidateForProduction();err==nil{t.Fatal("shipped or blank admin credential accepted")}
	}
	for _,salt:=range []string{"","  ","dev-insecure-salt","replace-with-a-long-random-api-key-salt"} {
		cfg:=&Config{AdminKey:"actual-configured-admin",APIKeySalt:salt}
		if err:=cfg.ValidateForProduction();err==nil{t.Fatal("shipped or blank salt accepted")}
	}
}

func TestRequiredScopedIngestFailsClosed(t *testing.T) {
	t.Setenv("REQUIRE_SCOPED_INGEST","true")
	t.Setenv("DB_DRIVER","postgres")
	t.Setenv("DB_MIGRATION_MODE","external")
	t.Setenv("ENABLE_POSTGRES_RLS","true")
	t.Setenv("DATABASE_URL_FILE","")
	t.Setenv("INGEST_DATABASE_URL_FILE","")
	t.Setenv("DATABASE_URL","postgres://runtime:fixture@db/eye")
	t.Setenv("INGEST_DATABASE_URL","")
	if _,err:=Load();err==nil { t.Fatal("missing required scoped credentials accepted") }
	t.Setenv("INGEST_DATABASE_URL","  ")
	if _,err:=Load();err==nil { t.Fatal("empty required scoped credentials accepted") }
	t.Setenv("INGEST_DATABASE_URL","postgres://ingest:fixture@db/eye")
	cfg,err:=Load()
	if err!=nil || !cfg.RequireScopedIngest { t.Fatalf("valid required scoped credentials: %v",err) }
	t.Setenv("REQUIRE_SCOPED_INGEST","false")
	t.Setenv("INGEST_DATABASE_URL","")
	if _,err:=Load();err!=nil { t.Fatalf("optional scoped credentials changed legacy contract: %v",err) }
}

func TestSchemaModeConfiguration(t *testing.T) {
	for _,tc:=range []struct{raw,want string; invalid bool}{
		{"","off",false},{"off","off",false},{"warn","warn",false},
		{"reject","reject",false},{" REJECT ","reject",false},
		{"reject_versioned","reject_versioned",false},{"reject-versioned","",true},
		{"unexpected","",true},
	}{
		t.Run(tc.raw,func(t *testing.T){
			t.Setenv("SCHEMA_MODE",tc.raw)
			cfg,err:=Load()
			if tc.invalid{if err==nil{t.Fatal("invalid schema mode accepted")};return}
			if err!=nil{t.Fatal(err)}
			if cfg.SchemaMode!=tc.want{t.Fatalf("mode=%q want %q",cfg.SchemaMode,tc.want)}
		})
	}
}

func TestRawEventRetentionConfigurationRejectsOverflow(t *testing.T) {
	for _, raw := range []string{"-1", "2562048", "5124096"} {
		t.Setenv("RETENTION_HOURS", raw)
		if _, err := Load(); err == nil {
			t.Fatalf("invalid retention_hours %s accepted", raw)
		}
	}
	t.Setenv("RETENTION_HOURS", "2562047")
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
}

func TestIngestSamplingThresholdConfiguration(t *testing.T) {
	for _, tc := range []struct {
		low, high string
		wantLow, wantHigh int
		invalid bool
	}{
		{"", "", 50, 200, false},
		{"100", "500", 100, 500, false},
		{"1", "2000", 1, 2000, false},
		{"100", "", 100, 200, false},
		{"0", "200", 0, 0, true},
		{"-1", "200", 0, 0, true},
		{"200", "200", 0, 0, true},
		{"201", "200", 0, 0, true},
		{"50", "2001", 0, 0, true},
		{"50", "0", 0, 0, true},
		{"1.5", "200", 0, 0, true},
		{"50", "invalid", 0, 0, true},
	} {
		t.Run(tc.low+"/"+tc.high,func(t *testing.T) {
			t.Setenv("INGEST_SAMPLING_LOW_DEPTH",tc.low)
			t.Setenv("INGEST_SAMPLING_HIGH_DEPTH",tc.high)
			cfg,err:=Load()
			if tc.invalid {
				if err==nil { t.Fatal("invalid sampling thresholds accepted") }
				return
			}
			if err!=nil { t.Fatal(err) }
			if cfg.IngestSamplingLowDepth!=tc.wantLow || cfg.IngestSamplingHighDepth!=tc.wantHigh {
				t.Fatalf("low/high=%d/%d want=%d/%d",cfg.IngestSamplingLowDepth,cfg.IngestSamplingHighDepth,tc.wantLow,tc.wantHigh)
			}
		})
	}
}

func TestClientSessionModeConfiguration(t *testing.T) {
 for _,mode:=range []string{"strict","legacy","dual","invalid"} {
  t.Run(mode,func(t *testing.T){
   t.Setenv("CLIENT_SESSION_MODE",mode)
   cfg,err:=Load()
   if mode=="invalid" {if err==nil{t.Fatal("unsafe configuration accepted")};return}
   if err!=nil || cfg.ClientSessionMode!=mode{t.Fatalf("mode %q not loaded: %v",mode,err)}
  })
 }
}
