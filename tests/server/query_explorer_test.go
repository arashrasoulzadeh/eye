package test

import (
 "context"
 "os"
 "testing"
 "time"
 "github.com/arashrasoulzadeh/eye/internal/config"
 "github.com/arashrasoulzadeh/eye/internal/storage"
 "github.com/google/uuid"
 "github.com/arashrasoulzadeh/eye/internal/service"
 "github.com/arashrasoulzadeh/eye/internal/model"
 "gorm.io/driver/sqlite"
 "gorm.io/gorm"
)

func TestQueryExplorer(t *testing.T) {
 db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
 if err != nil { t.Fatal(err) }
 if err := db.AutoMigrate(&model.Event{}); err != nil { t.Fatal(err) }
 for _, e := range []model.Event{
 {EventID:"a",TenantID:"one",EventName:"answer",Payload:`{"streak":3}`,Dims:"{}"},
 {EventID:"b",TenantID:"two",EventName:"answer",Payload:`{"streak":9}`,Dims:"{}"},
 {EventID:"c",TenantID:"one",EventName:"answer",Payload:`{"streak":1}`,Dims:"{}"},
 } { if err := db.Create(&e).Error; err != nil { t.Fatal(err) } }
 q := &service.QueryService{DB:db}
 result, err := q.Explore(context.Background(), "one", "SELECT event_id, streak FROM events WHERE events.type = 'answer' AND event.streak > 1",0,0)
 if err != nil { t.Fatal(err) }
 if len(result.Rows)!=1 || result.Rows[0][0]!="a" { t.Fatalf("unexpected rows: %#v",result.Rows) }
 for _, sql := range []string{
 "SELECT a.event_id FROM events AS a JOIN events AS b ON a.event_id = b.event_id WHERE a.streak > 1",
 "SELECT event_id FROM events WHERE event_id IN (SELECT event_id FROM events WHERE streak > 1)",
 } { result,err:=q.Explore(context.Background(),"one",sql,0,0);if err!=nil {t.Fatal(err)};if len(result.Rows)!=1||result.Rows[0][0]!="a"{t.Fatalf("unexpected scoped result: %#v",result.Rows)} }
 for _, sql := range []string{"DELETE FROM events","SELECT * FROM tenants","SELECT * FROM events; DELETE FROM events","SELECT * FROM events UNION SELECT * FROM tenants","SELECT pg_sleep(10) FROM events","SELECT * FROM events WHERE event_id IN (SELECT id FROM tenants)","SELECT * FROM events JOIN tenants ON 1 = 1"} {
 if _,err := q.Explore(context.Background(),"one",sql,0,0); err == nil { t.Errorf("accepted %q",sql) }
 }
}

func TestPostgresQueryExplorer(t *testing.T) {
 ownerURL, appURL := os.Getenv("DATABASE_URL"), os.Getenv("RLS_DATABASE_URL")
 if ownerURL == "" || appURL == "" {
  t.Skip("DATABASE_URL and RLS_DATABASE_URL are required")
 }
 owner, err := storage.OpenDatabase(&config.Config{DBDriver: "postgres", DatabaseURL: ownerURL})
 if err != nil { t.Fatal(err) }
 ownerPool, err := owner.DB()
 if err != nil { t.Fatal(err) }
 defer ownerPool.Close()
 app, err := storage.OpenDatabase(&config.Config{DBDriver: "postgres", DatabaseURL: appURL})
 if err != nil { t.Fatal(err) }
 appPool, err := app.DB()
 if err != nil { t.Fatal(err) }
 defer appPool.Close()
 prefix := uuid.NewString()
 tenantA, tenantB := prefix+"-a", prefix+"-b"
 now := time.Now()
 fixtures := []model.Event{
  {EventID: prefix+"-1", TenantID: tenantA, EventName: "click", ClientTS: 100, IngestTS: now, Payload: `{"streak":3}`, Dims: "{}"},
  {EventID: prefix+"-2", TenantID: tenantA, EventName: "click", ClientTS: 200, IngestTS: now, Payload: `{"streak":1}`, Dims: "{}"},
  {EventID: prefix+"-3", TenantID: tenantB, EventName: "click", ClientTS: 100, IngestTS: now, Payload: `{"streak":9}`, Dims: "{}"},
 }
 ids := []string{fixtures[0].EventID, fixtures[1].EventID, fixtures[2].EventID}
 defer func() {
  if err := owner.Where("event_id IN ?", ids).Delete(&model.Event{}).Error; err != nil { t.Errorf("cleanup: %v", err) }
 }()
 if err := owner.Create(&fixtures).Error; err != nil { t.Fatal(err) }
 q := &service.QueryService{DB: app, SetTenantContext: storage.SetTenantContext}
 for _, sql := range []string{
  `SELECT events.event_id FROM events WHERE events.type = "click" AND event.streak > 1`,
  `SELECT events.event_id FROM events WHERE events.type = 'click' AND event.streak > 1`,
  `SELECT a.event_id FROM events AS a JOIN events AS b ON a.event_id = b.event_id WHERE a.streak > 1`,
  `SELECT event_id FROM events WHERE event_id IN (SELECT event_id FROM events WHERE streak > 1)`,
 } {
  result, err := q.Explore(context.Background(), tenantA, sql, 0, 0)
  if err != nil { t.Fatalf("%s: %v", sql, err) }
  if len(result.Rows) != 1 || result.Rows[0][0] != ids[0] { t.Fatalf("%s: unexpected scoped result %#v", sql, result.Rows) }
 }
 result, err := q.Explore(context.Background(), tenantA, "SELECT count(*) FROM events ORDER BY timestamp DESC", 50, 150)
 if err != nil { t.Fatal(err) }
 if len(result.Rows) != 1 || result.Rows[0][0] != int64(1) { t.Fatalf("unexpected time-scoped count: %#v", result.Rows) }
 result, err = q.Explore(context.Background(), tenantA, "SELECT event_id FROM events WHERE tenant_id = '"+tenantB+"'", 0, 0)
 if err != nil { t.Fatal(err) }
 if len(result.Rows) != 0 { t.Fatalf("cross-tenant query returned rows: %#v", result.Rows) }
}
