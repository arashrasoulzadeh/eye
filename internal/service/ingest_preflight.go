package service

import (
	"context"
	"database/sql"
	"time"

	"gorm.io/gorm"
)

// Release the preflight connection before queue admission, which requires
// another transaction on the same limited pool. A read-only transaction
// prevents a future change in preparation from accidentally persisting data.
func runScopedIngestPreflight(db *gorm.DB, setTenant func(*gorm.DB,string) error, tenantID string, prepare func(*gorm.DB)) error {
	ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second)
	defer cancel()
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err:=setTenant(tx,tenantID);err!=nil { return err }
		prepare(tx)
		return ctx.Err()
	},&sql.TxOptions{ReadOnly:true})
}
