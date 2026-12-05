package test

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestCommittedCounterSnapshotsAcrossConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "counters.db")
	writer, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	reader, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	for _, db := range []*gorm.DB{writer, reader} {
		pool, err := db.DB()
		if err != nil { t.Fatal(err) }
		t.Cleanup(func(){ _ = pool.Close() })
	}
	if err := writer.AutoMigrate(&model.Event{}); err != nil { t.Fatal(err) }
	for _, event := range []model.Event{{EventID:"a", TenantID:"tenant-a"}, {EventID:"b", TenantID:"tenant-b"}} {
		if err := writer.Create(&event).Error; err != nil { t.Fatal(err) }
	}
	hub := service.NewLiveCounterHub()
	server := httptest.NewServer(&handler.LiveCountersHandler{
		Hub: hub, Query: &service.QueryService{DB:reader}, PollInterval:20*time.Millisecond,
	})
	defer server.Close()
	client := &http.Client{Timeout:5*time.Second}
	open := func(mode string) (*http.Response, *bufio.Scanner) {
		t.Helper()
		response, err := client.Get(server.URL+"?tenant_id=tenant-a"+mode)
		if err != nil { t.Fatal(err) }
		if response.StatusCode != http.StatusOK { response.Body.Close(); t.Fatalf("status %d",response.StatusCode) }
		t.Cleanup(func(){ _ = response.Body.Close() })
		return response, bufio.NewScanner(response.Body)
	}
	next := func(scanner *bufio.Scanner) int64 {
		t.Helper()
		for scanner.Scan() {
			if data, ok := strings.CutPrefix(scanner.Text(), "data: "); ok {
				var value struct { Count int64 `json:"count"` }
				if err := json.Unmarshal([]byte(data), &value); err != nil { t.Fatal(err) }
				return value.Count
			}
		}
		t.Fatalf("stream ended: %v", scanner.Err())
		return -1
	}
	response, stream := open("&mode=committed")
	defer response.Body.Close()
	if response.Header.Get("X-Eye-Live-Mode") != "committed-count-v1" { t.Fatal("missing mode acknowledgement") }
	if got := next(stream); got != 1 { t.Fatalf("snapshot: %d",got) }
	// Another process commits a new event; the local hub stays unchanged.
	if err := writer.Create(&model.Event{EventID:"c", TenantID:"tenant-a"}).Error; err != nil { t.Fatal(err) }
	if got := next(stream); got != 2 { t.Fatalf("update: %d",got) }
	response.Body.Close()
	reconnected, resumed := open("&mode=committed")
	defer reconnected.Body.Close()
	if got := next(resumed); got != 2 { t.Fatalf("reconnect: %d",got) }
	if err := writer.Delete(&model.Event{}, "tenant_id = ?", "tenant-a").Error; err != nil { t.Fatal(err) }
	if got := next(resumed); got != 0 { t.Fatalf("erasure: %d",got) }
	legacy, old := open("")
	defer legacy.Body.Close()
	if got := next(old); got != 0 { t.Fatalf("legacy initial: %d",got) }
	hub.Increment("tenant-a")
	if got := next(old); got != 1 { t.Fatalf("legacy update: %d",got) }
}

func TestCommittedCounterUnavailableDoesNotInventZero(t *testing.T) {
	h := &handler.LiveCountersHandler{Hub:service.NewLiveCounterHub()}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/live-counters?tenant_id=a&mode=committed", nil))
	if w.Code != http.StatusServiceUnavailable { t.Fatalf("status %d", w.Code) }
}
