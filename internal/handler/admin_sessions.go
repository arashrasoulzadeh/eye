package handler

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func adminSessionToken() (string, string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token := hex.EncodeToString(b)
	hash := sha256.Sum256([]byte(token))
	return token, hex.EncodeToString(hash[:])
}

func adminSessionID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// authenticateAdmin shares the credential policy for HTTP and gRPC read
// endpoints. A zero session identifies successful shared-key authentication.
type adminPrincipal struct {
	model.AdminSession
	Role string
}
type adminPrincipalKey struct{}

func authenticateAdmin(ctx context.Context, db *gorm.DB, legacyKey, key, token string) (adminPrincipal, bool) {
	session := adminPrincipal{Role:"owner"}
	if secureKeyEqual(legacyKey,key) { return session,true }
	token = strings.TrimSpace(token)
	if token == "" || db == nil { return session,false }
	hash := sha256.Sum256([]byte(token))
	err := db.WithContext(ctx).Where("token_hash = ? AND revoked_at = 0 AND expires_at > ?", hex.EncodeToString(hash[:]), time.Now().Unix()).First(&session.AdminSession).Error
	if err != nil { return session,false }
	if session.UserID == "" && session.Email != "" { return session,false }
	if session.UserID != "" {
		var user model.AdminUser
		if err:=db.WithContext(ctx).Where("status = ? AND id = ?", "active",session.UserID).First(&user).Error;err!=nil || user.Email=="" || !containsRole([]string{"owner","admin","analyst","viewer"},user.Role) { return session,false }
		session.Email=user.Email
		session.Role=user.Role
	}
	return session,true
}

// AdminSessionAuth accepts a durable revocable session, with the configured
// shared key retained as a migration fallback for existing deployments.
func AdminSessionAuth(db *gorm.DB, legacyKey string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys,tokens:=r.Header.Values("x-admin-key"),r.Header.Values("x-admin-session")
		if len(keys)>1 || len(tokens)>1 { http.Error(w,"unauthorized",http.StatusUnauthorized);return }
		key,token:=r.Header.Get("x-admin-key"),r.Header.Get("x-admin-session")
		if token!="" { key="" }
		ctx,cancel:=context.WithTimeout(r.Context(),2*time.Second)
		session,ok:=authenticateAdmin(ctx,db,legacyKey,key,token)
		cancel()
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		r.Header.Del("x-admin-email")
		if session.Email != "" { r.Header.Set("x-admin-email",session.Email) }
		r=r.WithContext(context.WithValue(r.Context(),adminPrincipalKey{},session))
		if session.ID!="" && isAdminLivePath(r.URL.Path) {
			ctx,stop:=watchAdminSession(r.Context(),db,token,session.AdminSession)
			defer stop()
			r=r.WithContext(ctx)
		}
		next.ServeHTTP(w,r)
	})
}

func RevokeAdminSession(db *gorm.DB, token string) error {
	hash := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).Model(&model.AdminSession{}).Where("token_hash = ? AND revoked_at = 0", hex.EncodeToString(hash[:])).Update("revoked_at", time.Now().Unix()).Error
}

type AdminSessionsHandler struct {
	DB       *gorm.DB
	AdminKey string
}

func AdminSessionRoleAuth(db *gorm.DB, adminKey string, resolveRole func(string) (string, bool), allowed []string, next http.Handler) http.Handler {
	return AdminSessionAuth(db, adminKey, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		email := r.Header.Get("x-admin-email")
		if email != "" {
			role, ok := resolveRole(email)
			if !ok || !containsRole(allowed, role) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	}))
}

// AdminWorkspaceAuth preserves existing owner/admin writes while restricting
// analyst/viewer identities to reads. Only explicitly listed read-only POST
// endpoints are allowed. Other mutations remain restricted to owner/admin.
func isWorkspaceReadRequest(r *http.Request) bool {
 if r.Method == http.MethodGet || r.Method == http.MethodHead { return true }
 if r.Method != http.MethodPost { return false }
 if r.URL.Path == "/analytics/funnel" || r.URL.Path == "/analytics/ask" { return true }
 parts := strings.Split(r.URL.Path, "/")
 return len(parts) == 4 && parts[0] == "" && parts[1] == "schemas" &&
  parts[2] != "" && parts[3] == "compatibility"
}

func AdminWorkspaceAuth(db *gorm.DB, key string, next http.Handler) http.Handler {
	return AdminSessionAuth(db,key,http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		p,ok:=r.Context().Value(adminPrincipalKey{}).(adminPrincipal)
		if !ok { http.Error(w,"forbidden",http.StatusForbidden);return }
		read := isWorkspaceReadRequest(r)
		if !containsRole([]string{"owner","admin"},p.Role)&&!read {
			http.Error(w,"forbidden",http.StatusForbidden);return
		}
		next.ServeHTTP(w,r)
	}))
}

// AdminWorkspaceRoleAuth uses the role resolved with the authenticated
// immutable account ID, never a caller-provided identity or role header.
func AdminWorkspaceRoleAuth(db *gorm.DB,key string,allowed []string,next http.Handler) http.Handler {
	return AdminSessionAuth(db,key,http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		p,ok:=r.Context().Value(adminPrincipalKey{}).(adminPrincipal)
		if !ok||!containsRole(allowed,p.Role) { http.Error(w,"forbidden",http.StatusForbidden);return }
		next.ServeHTTP(w,r)
	}))
}

func containsRole(allowed []string, role string) bool {
	for _, value := range allowed {
		if value == role {
			return true
		}
	}
	return false
}

func (h *AdminSessionsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if len(r.Header.Values("x-admin-key")) > 1 || len(r.Header.Values("x-admin-session")) > 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodDelete {
		if err := RevokeAdminSession(h.DB.WithContext(r.Context()), r.Header.Get("x-admin-session")); err != nil {
			http.Error(w, "admin session revocation unavailable", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost || !secureKeyEqual(h.AdminKey, r.Header.Get("x-admin-key")) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	type sessionInput struct {
		Email  string `json:"email"`
		UserID string `json:"user_id"`
	}
	body := &sessionInput{}
	if r.Body != nil {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
		decoder.DisallowUnknownFields()
		err := decoder.Decode(&body)
		if err != io.EOF && (err != nil || body == nil || decoder.Decode(new(any)) != io.EOF) {
			http.Error(w, "invalid session request", http.StatusBadRequest)
			return
		}
	}
	body.Email=strings.TrimSpace(body.Email)
	body.UserID=strings.TrimSpace(body.UserID)
	token, hash := adminSessionToken()
	now := time.Now().Unix()
	session := model.AdminSession{ID: adminSessionID(), TokenHash: hash, CreatedAt: now, ExpiresAt: now + 8*60*60}
	err:=h.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB)error{
		if body.Email!="" || body.UserID!="" {
			var user model.AdminUser
			query:=tx.Clauses(clause.Locking{Strength:"UPDATE"}).Where("status = ?","active")
			if body.UserID!="" { query=query.Where("id = ?",body.UserID) }
			if body.Email!="" { query=query.Where("email = ?",body.Email) }
			if err:=query.First(&user).Error;err!=nil { return err }
			session.Email,session.UserID=user.Email,user.ID
		}
		return tx.Create(&session).Error
	})
	if errors.Is(err,gorm.ErrRecordNotFound) {
		http.Error(w,"active admin user not found",http.StatusForbidden);return
	}
	if err!=nil { http.Error(w,"admin session unavailable",http.StatusServiceUnavailable);return }
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"token": token, "expires_at": session.ExpiresAt, "email": session.Email})
}
