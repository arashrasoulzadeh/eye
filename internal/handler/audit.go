package handler

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"time"

	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/model"
)

func randomAuditID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// auditRecordingResponseWriter captures the status code the wrapped handler
// actually wrote, so the audit entry reflects what happened rather than
// assuming 200.
type auditRecordingResponseWriter struct {
	http.ResponseWriter
	status int
	wroteFinal bool
}

func (w *auditRecordingResponseWriter) WriteHeader(code int) {
	if w.wroteFinal {return}
	// Informational responses are not the final HTTP status.
	if code>=200||code==http.StatusSwitchingProtocols {
		w.status=code
		w.wroteFinal=true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *auditRecordingResponseWriter) Write(data []byte) (int,error) {
	if !w.wroteFinal {w.WriteHeader(http.StatusOK)}
	return w.ResponseWriter.Write(data)
}

func (w *auditRecordingResponseWriter) Unwrap() http.ResponseWriter {return w.ResponseWriter}

// Audit wraps next so every non-GET request that reaches it is recorded to
// the AuditLog table after the handler completes. It must be placed INSIDE
// AdminAuth (i.e. AdminAuth(key, Audit(db, next))) so a request that fails
// authentication never reaches this middleware and is never logged as an
// action — only requests that actually passed admin auth are audited.
//
// Named sessions carry an authenticated immutable account ID. The legacy
// shared key and anonymous sessions remain the unattributed "admin" actor.
// Verified tenant session creation carries the authenticated tenant ID.
// Never infer attribution from an untrusted request header or credential.
func Audit(db *gorm.DB, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		actor:="admin"
		if principal,ok:=r.Context().Value(adminPrincipalKey{}).(adminPrincipal);ok&&principal.UserID!="" {
			actor="user:"+principal.UserID
		} else if tenant,ok:=r.Context().Value(authenticatedSessionTenantKey{}).(string);ok&&tenant!="" {
			actor="tenant:"+tenant
		}
		rw := &auditRecordingResponseWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rw, r)

		entry := &model.AuditLog{
			ID:         randomAuditID(),
			Action:     r.Method,
			Resource:   r.URL.Path,
			ActorKey:   actor,
			StatusCode: rw.status,
			CreatedAt:  time.Now().Unix(),
		}
		_ = db.Create(entry).Error
	})
}
