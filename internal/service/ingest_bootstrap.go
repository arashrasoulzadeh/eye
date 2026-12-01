package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// IngestBootstrap authenticates using the restricted PostgreSQL functions.
// It never loads credential hashes or session payloads into the process.
type IngestBootstrap struct {
	DB *gorm.DB
	Salt string
}

func (a *IngestBootstrap) credentialHash(key string) string {
	sum := sha256.Sum256([]byte(a.Salt + ":" + key))
	return hex.EncodeToString(sum[:])
}

func (a *IngestBootstrap) Authenticate(ctx context.Context, sessions []string, key string) (string,bool) {
	if key == "" || len(sessions) == 0 { return "",false }
	payload,err:=json.Marshal(sessions)
	if err!=nil { return "",false }
	ctx,cancel:=context.WithTimeout(ctx,5*time.Second)
	defer cancel()
	var tenant sql.NullString
	// Suppress SQL interpolation in error logs: the hash is a credential.
	err=a.DB.Session(&gorm.Session{Logger:logger.Default.LogMode(logger.Silent)}).WithContext(ctx).
		Raw("SELECT public.eye_authenticate_ingest(CAST(? AS jsonb), ?)",string(payload),a.credentialHash(key)).Row().Scan(&tenant)
	if err!=nil || !tenant.Valid || tenant.String=="" { return "",false }
	return tenant.String,true
}

func (a *IngestBootstrap) VerifyTenantKey(tenantID,key string) bool {
	if tenantID=="" || key=="" { return false }
	ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second)
	defer cancel()
	var valid bool
	err:=a.DB.Session(&gorm.Session{Logger:logger.Default.LogMode(logger.Silent)}).WithContext(ctx).
		Raw("SELECT public.eye_verify_tenant_key(?, ?)",tenantID,a.credentialHash(key)).Row().Scan(&valid)
	return err==nil && valid
}
