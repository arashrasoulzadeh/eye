package service

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

const maxEventSearchWindow = int64(31 * 86400000)

func ValidateEventTextSearch(f EventFilter) error {
	if f.SearchText == "" {
		return nil
	}
	if strings.TrimSpace(f.TenantID) == "" || f.FromTS == nil || f.ToTS == nil ||
		*f.FromTS < 0 || *f.ToTS < *f.FromTS || *f.ToTS-*f.FromTS > maxEventSearchWindow ||
		len(f.SearchText) > 256 || strings.TrimSpace(f.SearchText) == "" {
		return errors.New("text search requires one tenant, a range of at most 31 days and a nonblank term of at most 256 bytes")
	}
	return nil
}

func eventTextPattern(term string) string {
	return "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(term) + "%"
}

func applyEventTextSearch(db *gorm.DB, f EventFilter) *gorm.DB {
	if f.SearchText == "" {
		return db
	}
	pattern := eventTextPattern(f.SearchText)
	return db.Where("(LOWER(event_name) LIKE LOWER(?) ESCAPE '!' OR LOWER(payload) LIKE LOWER(?) ESCAPE '!' OR LOWER(dims) LIKE LOWER(?) ESCAPE '!')", pattern, pattern, pattern)
}
