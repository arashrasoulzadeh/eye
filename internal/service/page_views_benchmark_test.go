package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Compare the legacy dimension scan with the dedicated page-view aggregation.
// Both read the same fixture and scope. The dedicated path additionally counts
// distinct users and sessions. This is a local SQLite microbenchmark.
func BenchmarkPageViewReport(b *testing.B) {
	db, err := gorm.Open(sqlite.Open("file:pageviewbench?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		b.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		b.Fatal(err)
	}
	defer pool.Close()
	pool.SetMaxOpenConns(2)
	// Keep the shared in-memory database alive if a timed-out query discards its connection.
	anchor, err := pool.Conn(context.Background())
	if err != nil {
		b.Fatal(err)
	}
	defer anchor.Close()
	if err = db.AutoMigrate(&model.Event{}); err != nil {
		b.Fatal(err)
	}
	size := 10000
	if raw := os.Getenv("EYE_BENCH_PAGE_VIEWS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 1000000 {
			b.Fatal("EYE_BENCH_PAGE_VIEWS must be between 1 and 1000000")
		}
		size = n
	}
	// Seed in bounded batches so large fixtures do not allocate a million Go objects.
	for start := 0; start < size; start += 1000 {
		end := start + 1000
		if end > size {
			end = size
		}
		events := make([]model.Event, end-start)
		for j := range events {
			i := start + j
			events[j] = model.Event{EventID: fmt.Sprintf("e%d", i), TenantID: "tenant", EventName: "page_view",
				UserID: fmt.Sprintf("u%d", i%1000), SessionID: fmt.Sprintf("s%d", i%2000), ClientTS: int64(i + 1),
				Dims: fmt.Sprintf(`{"path":"/products/%d","title":"Product","device":"web","country":"IR","campaign":"spring"}`, i%100)}
		}
		if err = db.CreateInBatches(&events, 100).Error; err != nil {
			b.Fatal(err)
		}
	}
	q := &QueryService{DB: db}
	for _, details := range []bool{false, true} {
		name := "dimension_scan"
		if details {
			name = "page_view_stream"
		}
		b.Run(name, func(b *testing.B) {
			input := DimensionInput{Tenant: "tenant", From: 0, To: int64(size), Types: []string{"page_view"}, Group: "@smart_path", Operation: "count", FullRange: true, PageViewDetails: details}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result, err := q.AnalyzeDimensions(context.Background(), input)
				if !details && errors.Is(err, context.DeadlineExceeded) {
					b.Skip("legacy dimension scan exceeded the service query deadline")
				}
				if err != nil || result.Matched != size {
					b.Fatalf("matched %d: %v", result.Matched, err)
				}
			}
		})
	}
}
