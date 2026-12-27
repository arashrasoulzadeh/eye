package service

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// BenchmarkAnalyticsScale uses an isolated SQLite fixture. It measures cold
// service paths, including decoding, and does not establish production SLOs.
func BenchmarkAnalyticsScale(b *testing.B) {
	size := 100000
	if raw := os.Getenv("EYE_BENCH_ANALYTICS_EVENTS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 1000000 {
			b.Fatal("event count must be between 1 and 1000000")
		}
		size = n
	}
	db, err := gorm.Open(sqlite.Open("file:analytics-scale?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		b.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		b.Fatal(err)
	}
	defer pool.Close()
	if err := db.AutoMigrate(&model.Event{}); err != nil {
		b.Fatal(err)
	}
	for start := 0; start < size; start += 1000 {
		end := start + 1000
		if end > size {
			end = size
		}
		rows := make([]model.Event, end-start)
		for j := range rows {
			i := start + j
			rows[j] = model.Event{EventID: fmt.Sprintf("e%d", i), TenantID: "tenant", EventName: []string{"view", "cart", "purchase"}[i%3],
				SessionID: fmt.Sprintf("s%d", i/3), UserID: fmt.Sprintf("u%d", (i/3)%10000), ClientTS: int64(i + 1),
				Dims: fmt.Sprintf(`{"country":"IR","path":"/p/%d"}`, (i/3)%100)}
		}
		if err := db.CreateInBatches(&rows, 100).Error; err != nil {
			b.Fatal(err)
		}
	}
	q := &QueryService{DB: db}
	from, to := int64(0), int64(size+1)
	b.Run("dimensions", func(b *testing.B) {
		input := DimensionInput{Tenant: "tenant", From: from, To: to, Group: "country", Operation: "count", FullRange: true}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			result, err := q.AnalyzeDimensions(context.Background(), input)
			if err != nil || result.Matched != size {
				b.Fatalf("matched=%d err=%v", result.Matched, err)
			}
		}
	})
	b.Run("cohort_preview", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			n, err := q.PreviewCohort(context.Background(), "tenant", from, to, "all", []CohortCondition{{Event: "view", MinCount: 1}, {Event: "purchase", MinCount: 1}})
			if err != nil || n != int64(size/3) {
				b.Fatalf("sessions=%d err=%v", n, err)
			}
		}
	})
	b.Run("funnel", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			a := &AnalyticsService{DB: db}
			result, err := a.Funnel("tenant", []string{"view", "cart", "purchase"}, &from, &to)
			if err != nil || len(result) != 3 || result[2].Sessions != size/3 {
				b.Fatalf("result=%+v err=%v", result, err)
			}
		}
	})
	b.Run("aggregate_count", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			var n int64
			err := db.Model(&model.Event{}).Where("tenant_id = ? AND client_ts >= ? AND client_ts <= ?", "tenant", from, to).Count(&n).Error
			if err != nil || n != int64(size) {
				b.Fatalf("count=%d err=%v", n, err)
			}
		}
	})
}
