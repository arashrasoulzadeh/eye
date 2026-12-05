package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/arashrasoulzadeh/eye/internal/service"
)

type ReplayHandler struct{ Svc *service.ReplayService }

func (h *ReplayHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var b struct {
		TenantID string `json:"tenant_id"`
		FromTS   int64  `json:"from_ts"`
		ToTS     int64  `json:"to_ts"`
		OperationID string `json:"operation_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w,r.Body,16<<10)).Decode(&b); err != nil || b.TenantID == "" {
		http.Error(w, "tenant_id, from_ts, to_ts required", http.StatusBadRequest)
		return
	}
	result, err := h.Svc.ReplayContext(r.Context(),b.TenantID,b.FromTS,b.ToTS,b.OperationID)
	if err != nil {
		switch {
		case errors.Is(err,service.ErrReplayInvalidRange): http.Error(w,err.Error(),http.StatusBadRequest)
		case errors.Is(err,service.ErrReplayRangeTooLarge): http.Error(w,err.Error(),http.StatusUnprocessableEntity)
		default: http.Error(w,"replay selection failed",http.StatusInternalServerError)
		}
		return
	}
	json.NewEncoder(w).Encode(result)
}
