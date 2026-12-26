package service

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
)

func TestPageViewDetailsScopedDrilldown(t *testing.T) {
	db := newTestDB_dashboard_cache_test(t)
	events := []model.Event{
		{EventID: "1", TenantID: "a", EventName: "page_view", UserID: "u1", SessionID: "s1", ClientTS: 100, Dims: `{"path":"/p/123"}`},
		{EventID: "2", TenantID: "a", EventName: "page_view", UserID: "u1", SessionID: "s2", ClientTS: 101, Dims: `{"path":"/p/456"}`},
		{EventID: "3", TenantID: "a", EventName: "page_view", SessionID: "s1", ClientTS: 102, Dims: `{"path":"/p/123"}`},
		{EventID: "4", TenantID: "b", EventName: "page_view", UserID: "u2", SessionID: "s3", ClientTS: 103, Dims: `{"path":"/p/123"}`},
		{EventID: "5", TenantID: "a", EventName: "click", UserID: "u3", ClientTS: 103, Dims: `{"path":"/p/123"}`},
	}
	if err := db.Create(&events).Error; err != nil {
		t.Fatal(err)
	}
	q := &QueryService{DB: db}
	in := DimensionInput{Tenant: "a", From: 100, To: 103, Types: []string{"page_view"}, Group: "@smart_path", Operation: "count", FullRange: true, PageViewDetails: true}
	got, err := q.AnalyzeDimensions(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 1 || got.Rows[0].Group != "/p/:id" || got.Rows[0].Count != 3 || got.Rows[0].Users != 1 || got.Rows[0].Sessions != 2 || got.Execution != "page_view_stream" {
		t.Fatalf("%+v", got)
	}
	parent := "/p/:id"
	in.Group, in.PageViewParent = "@path", &parent
	got, err = q.AnalyzeDimensions(context.Background(), in)
	if err != nil || len(got.Rows) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	in.Tenant = ""
	if _, err = q.AnalyzeDimensions(context.Background(), in); err == nil {
		t.Fatal("missing tenant accepted")
	}
}

func TestPageViewDetailsNullableAndAuthorization(t *testing.T) {
	db := newTestDB_dashboard_cache_test(t)
	if err := db.Create(&model.Event{EventID: "nullable", TenantID: "a", EventName: "page_view", ClientTS: 100, Dims: `{"path":"/home"}`}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Event{}).Where("event_id = ?", "nullable").Updates(map[string]any{"user_id": nil, "session_id": nil}).Error; err != nil {
		t.Fatal(err)
	}
	q := &QueryService{DB: db}
	in := DimensionInput{Tenant: "a", From: 0, To: 200, Types: []string{"page_view"}, Group: "@path", Operation: "count", FullRange: true, PageViewDetails: true}
	got, err := q.AnalyzeDimensions(context.Background(), in)
	if err != nil || len(got.Rows) != 1 || got.Rows[0].Users != 0 || got.Rows[0].Sessions != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	q.SetTenantContext = func(*gorm.DB, string) error { return errors.New("denied") }
	if _, err = q.AnalyzeDimensions(context.Background(), in); err == nil {
		t.Fatal("tenant authorization bypassed")
	}
}

func TestPageViewDetailsCustomRoutesAndDrill(t *testing.T) {
	db := newTestDB_dashboard_cache_test(t)
	events := []model.Event{
		{EventID: "r1", TenantID: "a", EventName: "page_view", ClientTS: 100, Dims: `{"path":"/products/blue-shoes?ref=x"}`},
		{EventID: "r2", TenantID: "a", EventName: "page_view", ClientTS: 101, Dims: `{"path":"/products/red-shoes"}`},
		{EventID: "r3", TenantID: "b", EventName: "page_view", ClientTS: 101, Dims: `{"path":"/products/other"}`},
	}
	if err := db.Create(&events).Error; err != nil {
		t.Fatal(err)
	}
	q := &QueryService{DB: db}
	in := DimensionInput{Tenant: "a", From: 100, To: 101, Types: []string{"page_view"}, Group: "@smart_path", Operation: "count", FullRange: true, PageViewDetails: true, PageViewRoutes: []string{"/products/:product"}}
	got, err := q.AnalyzeDimensions(context.Background(), in)
	if err != nil || len(got.Rows) != 1 || got.Rows[0].Group != "/products/:product" || got.Rows[0].Count != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	parent := "/products/:product"
	in.Group, in.PageViewParent = "@path", &parent
	got, err = q.AnalyzeDimensions(context.Background(), in)
	if err != nil || len(got.Rows) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	in.PageViewRoutes = []string{"/products/:bad-name"}
	if _, err = q.AnalyzeDimensions(context.Background(), in); err == nil {
		t.Fatal("invalid route accepted")
	}
}
