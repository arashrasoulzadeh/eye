package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// Compare the legacy dimension scan with the dedicated page-view aggregation.
// Both read the same fixture and scope. The dedicated path additionally counts
// distinct users and sessions. This is a local SQLite microbenchmark.
func BenchmarkPageViewReport(b *testing.B) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		b.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		b.Fatal(err)
	}
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	if err = db.AutoMigrate(&model.Event{}); err != nil {
		b.Fatal(err)
	}
	events := make([]model.Event, 10000)
	for i := range events {
		events[i] = model.Event{EventID: fmt.Sprintf("e%d", i), TenantID: "tenant", EventName: "page_view",
			UserID: fmt.Sprintf("u%d", i%1000), SessionID: fmt.Sprintf("s%d", i%2000), ClientTS: int64(i + 1),
			Dims: fmt.Sprintf(`{"path":"/products/%d","title":"Product","device":"web","country":"IR","campaign":"spring"}`, i%100)}
	}
	if err = db.CreateInBatches(&events, 100).Error; err != nil {
		b.Fatal(err)
	}
	q := &QueryService{DB: db}
	for _, details := range []bool{false, true} {
		name := "dimension_scan"
		if details {
			name = "page_view_stream"
		}
		b.Run(name, func(b *testing.B) {
			input := DimensionInput{Tenant: "tenant", From: 0, To: 10000, Types: []string{"page_view"}, Group: "@smart_path", Operation: "count", FullRange: true, PageViewDetails: details}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result, err := q.AnalyzeDimensions(context.Background(), input)
				if err != nil || result.Matched != 10000 {
					b.Fatalf("matched %d: %v", result.Matched, err)
				}
			}
		})
	}
}
