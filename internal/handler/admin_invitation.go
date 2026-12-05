package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type AdminInvitationHandler struct{ DB *gorm.DB }

func (h *AdminInvitationHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	decoder:=json.NewDecoder(http.MaxBytesReader(w,r.Body,4096))
	if decoder.Decode(&body)!=nil || decoder.Decode(new(any))!=io.EOF {
		http.Error(w,"invalid invitation request",http.StatusBadRequest)
		return
	}
	token:=strings.TrimSpace(body.Token)
	decoded,err:=hex.DecodeString(token)
	if err!=nil||len(decoded)!=32 {
		http.Error(w,"invitation is invalid or expired",http.StatusUnauthorized)
		return
	}
	hash:=sha256.Sum256([]byte(token))
	now:=time.Now().Unix()
	var user model.AdminUser
	// A single conditional UPDATE both claims the token and returns the
	// current account. No stale full-row Save can revive a suspended or
	// deleted account, or overwrite its role after a concurrent edit.
	result:=h.DB.WithContext(r.Context()).Session(&gorm.Session{Logger:logger.Default.LogMode(logger.Silent)}).
		Model(&user).Clauses(clause.Returning{}).
		Where("invite_token_hash = ? AND invite_expires_at > ? AND status = ?",hex.EncodeToString(hash[:]),now,"invited").
		Updates(map[string]any{"status":"active","invite_token_hash":"","invite_expires_at":0,"updated_at":now})
	if result.Error!=nil {
		http.Error(w,"invitation acceptance unavailable",http.StatusServiceUnavailable)
		return
	}
	if result.RowsAffected!=1 {
		http.Error(w,"invitation is invalid or expired",http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type","application/json")
	json.NewEncoder(w).Encode(user)
}
