package handler

import (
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

type AdminUsersHandler struct{ DB *gorm.DB }

type adminUserBody struct {
	Email  string `json:"email"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Status string `json:"status"`
}

func adminUserID() string { b := make([]byte, 12); _, _ = rand.Read(b); return hex.EncodeToString(b) }

func invitationToken() (string, string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token := hex.EncodeToString(b)
	hash := sha256.Sum256([]byte(token))
	return token, hex.EncodeToString(hash[:])
}

// Account mutations and session issuance serialize on the same account row.
// A suspended or deleted account's existing tokens must not revive later.
func revokeAccountSessions(tx *gorm.DB,id string) error {
	return tx.Model(&model.AdminSession{}).Where("user_id = ? AND revoked_at = 0",id).Update("revoked_at",time.Now().Unix()).Error
}

// readAdminUserBody bounds both account mutation routes and rejects
// trailing values and null before any account or session state can change.
func readAdminUserBody(w http.ResponseWriter, r *http.Request) (*adminUserBody, bool) {
	if r.Body == nil {
		http.Error(w, "invalid admin account body", http.StatusBadRequest)
		return nil, false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		var oversized *http.MaxBytesError
		if errors.As(err, &oversized) {
			http.Error(w, "admin account body too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "invalid admin account body", http.StatusBadRequest)
		}
		return nil, false
	}
	var body *adminUserBody
	if json.Unmarshal(raw, &body) != nil || body == nil {
		http.Error(w, "invalid admin account body", http.StatusBadRequest)
		return nil, false
	}
	return body, true
}

func (h *AdminUsersHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	db := h.DB.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).WithContext(r.Context())
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/admin-users"), "/")
	if id != "" {
		if r.Method == http.MethodDelete {
			if err := db.Transaction(func(tx *gorm.DB)error{
				var user model.AdminUser
				err:=tx.Clauses(clause.Locking{Strength:"UPDATE"}).First(&user,"id = ?",id).Error
				if errors.Is(err,gorm.ErrRecordNotFound) { return nil }
				if err!=nil { return err }
				if err:=revokeAccountSessions(tx,id);err!=nil { return err }
				return tx.Delete(&user).Error
			}); err != nil {
				http.Error(w, "admin account deletion failed", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPut {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		body, ok := readAdminUserBody(w, r)
		if !ok { return }
		var user model.AdminUser
		var replacementToken string
		err:=db.Transaction(func(tx *gorm.DB)error{
			if err:=tx.Clauses(clause.Locking{Strength:"UPDATE"}).First(&user,"id = ?",id).Error;err!=nil { return err }
			previousEmail,previousRole,previousStatus:=user.Email,user.Role,user.Status
			user.Email=strings.TrimSpace(body.Email)
			user.Name=strings.TrimSpace(body.Name)
			user.Role=body.Role
			user.Status=body.Status
			user.UpdatedAt=time.Now().Unix()
			changed:=user.Email!=previousEmail || user.Role!=previousRole || user.Status!=previousStatus
			// A token issued to an earlier identity/role must never be usable
			// after that account changes. Reissue only for invited accounts.
			if user.Status!="invited" {
				user.InviteTokenHash=""
				user.InviteExpiresAt=0
			} else if changed||user.InviteTokenHash==""||user.InviteExpiresAt<=user.UpdatedAt {
				replacementToken,user.InviteTokenHash=invitationToken()
				user.InviteExpiresAt=user.UpdatedAt+7*24*60*60
			}
			if err:=tx.Save(&user).Error;err!=nil { return err }
			if changed {
				return revokeAccountSessions(tx,id)
			}
			return nil
		})
		if errors.Is(err,gorm.ErrRecordNotFound) { http.Error(w,"not found",404);return }
		if err!=nil { http.Error(w,"admin account update failed",400);return }
		w.Header().Set("Cache-Control","no-store")
		if replacementToken!="" {
			json.NewEncoder(w).Encode(struct{
				model.AdminUser
				InvitationToken string `json:"invitation_token"`
			}{AdminUser:user,InvitationToken:replacementToken})
		} else { json.NewEncoder(w).Encode(user) }
		return
	}
	switch r.Method {
	case http.MethodGet:
		var users []model.AdminUser
		sortColumn := "created_at"
		switch r.URL.Query().Get("sort") {
		case "email":
			sortColumn = "email"
		case "name":
			sortColumn = "name"
		case "role":
			sortColumn = "role"
		case "status":
			sortColumn = "status"
		}
		direction := "desc"
		if strings.EqualFold(r.URL.Query().Get("dir"), "asc") {
			direction = "asc"
		}
		q := db.Order(sortColumn + " " + direction)
		if filter := strings.TrimSpace(r.URL.Query().Get("filter")); filter != "" {
			like := "%" + filter + "%"
			q = q.Where("email LIKE ? OR name LIKE ? OR role LIKE ? OR status LIKE ?", like, like, like, like)
		}
		if r.URL.Query().Get("page") == "true" {
			var total int64
			countQuery := db.Model(&model.AdminUser{})
			if filter := strings.TrimSpace(r.URL.Query().Get("filter")); filter != "" {
				like := "%" + filter + "%"
				countQuery = countQuery.Where("email LIKE ? OR name LIKE ? OR role LIKE ? OR status LIKE ?", like, like, like, like)
			}
			if err := countQuery.Count(&total).Error; err != nil {
				http.Error(w, "admin account list unavailable", http.StatusInternalServerError)
				return
			}
			limit := queryInt(r, "limit", 25)
			offset := queryInt(r, "offset", 0)
			if limit < 1 {
				limit = 25
			}
			if limit > 100 {
				limit = 100
			}
			if offset < 0 {
				offset = 0
			}
			q = q.Limit(limit).Offset(offset)
			if err := q.Find(&users).Error; err != nil {
				http.Error(w, "admin account list unavailable", http.StatusInternalServerError)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"items": users, "total": total, "limit": limit, "offset": offset})
			return
		}
		if err := q.Find(&users).Error; err != nil {
			http.Error(w, "admin account list unavailable", http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(users)
	case http.MethodPost:
		body, ok := readAdminUserBody(w, r)
		if !ok { return }
		if strings.TrimSpace(body.Email) == "" {
			http.Error(w, "email is required", 400)
			return
		}
		if body.Role == "" {
			body.Role = "viewer"
		}
		if body.Status == "" {
			body.Status = "invited"
		}
		now := time.Now().Unix()
		user := model.AdminUser{ID: adminUserID(), Email: strings.TrimSpace(body.Email), Name: strings.TrimSpace(body.Name), Role: body.Role, Status: body.Status, CreatedAt: now, UpdatedAt: now}
		var token string
		if user.Status == "invited" {
			token, user.InviteTokenHash = invitationToken()
			user.InviteExpiresAt = now + 7*24*60*60
		}
		if err := db.Create(&user).Error; err != nil {
			http.Error(w, "admin account creation failed", http.StatusBadRequest)
			return
		}
		w.Header().Set("Cache-Control","no-store")
		w.WriteHeader(http.StatusCreated)
		if token != "" {
			json.NewEncoder(w).Encode(struct {
				model.AdminUser
				InvitationToken string `json:"invitation_token"`
			}{AdminUser: user, InvitationToken: token})
			return
		}
		json.NewEncoder(w).Encode(user)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
