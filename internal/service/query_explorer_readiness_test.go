package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestExplorerReadBudget(t *testing.T) {
	q := &QueryService{}
	ctx := context.Background()
	releases := make([]func(), 0, 4)
	defer func() {
		for _, release := range releases {
			release()
		}
	}()
	for i := 0; i < 4; i++ {
		release, err := q.acquireExplorerRead(ctx, "tenant-a")
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, release)
	}
	if release, err := q.acquireExplorerRead(ctx, "tenant-a"); err == nil {
		release()
		t.Fatal("tenant limit was bypassed")
	}
	if _, err := q.CountContext(ctx, EventFilter{TenantID: "tenant-a"}); err == nil || err.Error() != "tenant query limit reached" {
		t.Fatalf("standard query did not share the explorer tenant limit: %v", err)
	}
	release, err := q.acquireExplorerRead(ctx, "tenant-b")
	if err != nil {
		t.Fatal(err)
	}
	release()
	releases[0]()
	releases = releases[1:]
	release, err = q.acquireExplorerRead(ctx, "tenant-a")
	if err != nil {
		t.Fatal("capacity not released:", err)
	}
	release()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if release, err := q.acquireExplorerRead(cancelled, "tenant-b"); !errors.Is(err, context.Canceled) {
		if release != nil {
			release()
		}
		t.Fatalf("cancelled read: %v", err)
	}
}

func TestExplorerTenantTimeIsolation(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(1)
	if err := db.Exec(`CREATE TABLE events (
		event_id TEXT, tenant_id TEXT, session_id TEXT, user_id TEXT,
		event_name TEXT, client_ts INTEGER, ingest_ts INTEGER, payload TEXT,
		dims TEXT, source TEXT, is_aggregated BOOLEAN, aggregation_id TEXT,
		experiment_id TEXT, variant TEXT
	)`).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		id, tenant, event, dims string
		ts int64
	}{
		{"a1", "a", "click", "{\"country\":\"NL\"}", 100},
		{"a2", "a", "click", "{}", 200},
		{"a3", "a", "view", "{}", 150},
		{"b1", "b", "click", "{\"secret\":true}", 100},
	} {
		if err := db.Exec("INSERT INTO events (event_id,tenant_id,event_name,client_ts,payload,dims) VALUES (?,?,?,?,?,?)",
			row.id, row.tenant, row.event, row.ts, "{}", row.dims).Error; err != nil {
			t.Fatal(err)
		}
	}
	q := &QueryService{DB: db}
	ctx := context.Background()
	for _, query := range []string{
		`SELECT count(*) FROM events WHERE type = "click"`,
		`SELECT count(*) FROM events WHERE type = 'click'`,
		`SELECT count(*) FROM events AS a JOIN events AS b ON a.event_id = b.event_id WHERE a.type = "click"`,
	} {
		result, err := q.Explore(ctx, "a", query, 90, 150)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		if len(result.Rows) != 1 || len(result.Rows[0]) != 1 || fmt.Sprint(result.Rows[0][0]) != "1" {
			t.Fatalf("%s: unexpected result: %+v", query, result)
		}
	}
	keys, err := q.ExplorerProperties(ctx, "a")
	if err != nil || strings.Join(keys, ",") != "dims.country" {
		t.Fatalf("property isolation: %v, %v", keys, err)
	}
	if _, err := q.Explore(ctx, "", "SELECT count(*) FROM events", 0, 0); err == nil {
		t.Fatal("empty tenant accepted")
	}
	if _, err := q.Explore(ctx, "a", "SELECT count(*) FROM events", 200, 100); err == nil {
		t.Fatal("inverted time range accepted")
	}
}
