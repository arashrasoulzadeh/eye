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
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestDurableLiveSessionAcrossReplicas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "live.db")
	writer, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	reader, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	for _, db := range []*gorm.DB{writer, reader} {
		pool, err := db.DB()
		if err != nil { t.Fatal(err) }
		t.Cleanup(func() { _ = pool.Close() })
	}
	if err := writer.AutoMigrate(&model.Session{}); err != nil { t.Fatal(err) }
	session := model.Session{ID: "session-a", TenantID: "tenant-a", EventCount: 3, LastSeen: time.Now().UTC()}
	if err := writer.Create(&session).Error; err != nil { t.Fatal(err) }
	server := httptest.NewServer(&handler.LiveSessionHandler{DB: reader, PollInterval: 20*time.Millisecond})
	defer server.Close()
	client := &http.Client{Timeout: 5*time.Second}
	type snapshot struct {
		Count int64 `json:"event_count"`
		LastSeen time.Time `json:"last_seen"`
	}
	open := func(tenant string) (*http.Response, *bufio.Scanner) {
		t.Helper()
		response, err := client.Get(server.URL + "?session_id=session-a&tenant_id=" + tenant)
		if err != nil { t.Fatal(err) }
		if response.StatusCode != http.StatusOK { response.Body.Close(); t.Fatalf("status %d", response.StatusCode) }
		t.Cleanup(func(){ _ = response.Body.Close() })
		return response, bufio.NewScanner(response.Body)
	}
	next := func(scanner *bufio.Scanner) snapshot {
		t.Helper()
		for scanner.Scan() {
			if data, ok := strings.CutPrefix(scanner.Text(), "data: "); ok {
				var value snapshot
				if err := json.Unmarshal([]byte(data), &value); err != nil { t.Fatal(err) }
				return value
			}
		}
		t.Fatalf("stream ended: %v", scanner.Err())
		return snapshot{}
	}
	response, stream := open("tenant-a")
	defer response.Body.Close()
	if got := next(stream); got.Count != 3 || !got.LastSeen.Equal(session.LastSeen) { t.Fatalf("initial snapshot: %+v", got) }
	if err := writer.Model(&session).Update("event_count", 8).Error; err != nil { t.Fatal(err) }
	if got := next(stream); got.Count != 8 { t.Fatalf("cross-replica update: %+v", got) }
	response.Body.Close()

	// A replacement subscriber starts from committed state, not a local hub.
	reconnected, resumed := open("tenant-a")
	defer reconnected.Body.Close()
	if got := next(resumed); got.Count != 8 { t.Fatalf("reconnect: %+v", got) }

	other, isolated := open("tenant-b")
	defer other.Body.Close()
	if got := next(isolated); got.Count != 0 || !got.LastSeen.IsZero() { t.Fatalf("tenant leak: %+v", got) }
	other.Body.Close()
	if err := writer.Delete(&session).Error; err != nil { t.Fatal(err) }
	if got := next(resumed); got.Count != 0 || !got.LastSeen.IsZero() { t.Fatalf("erasure snapshot: %+v", got) }
}
