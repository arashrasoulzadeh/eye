package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const batchSize = 500

func main() {
	sourcePath := flag.String("sqlite", "/data/eye.db", "source SQLite database")
	databaseURL := flag.String("postgres", os.Getenv("DATABASE_URL"), "destination PostgreSQL URL")
	flag.Parse()
	if *databaseURL == "" {
		log.Fatal("-postgres or DATABASE_URL is required")
	}
	gormLogger := logger.New(log.New(io.Discard, "", 0), logger.Config{LogLevel: logger.Silent})
	sourceDSN, err := sqliteSourceDSN(*sourcePath)
	if err != nil {
		log.Fatal(err)
	}
	source, err := gorm.Open(sqlite.Open(sourceDSN), &gorm.Config{Logger: gormLogger})
	if err != nil {
		log.Fatal(err)
	}
	// Reject an empty or unrelated database before contacting PostgreSQL.
	for _, table := range []string{"tenants", "sessions", "events"} {
		if !source.Migrator().HasTable(table) {
			log.Fatalf("SQLite source lacks required Eye table: %s", table)
		}
	}
	destination, err := gorm.Open(postgres.Open(*databaseURL), &gorm.Config{Logger: gormLogger})
	if err != nil {
		log.Fatal(err)
	}
	if err := repository.New(destination).Migrate(); err != nil {
		log.Fatal(err)
	}
	// These two portable tables are provisioned separately at server startup.
	if err := destination.AutoMigrate(&service.MetricSample{}, &model.AnalyticsView{}); err != nil {
		log.Fatal(err)
	}
	if err := copyMigrationTables(source, destination); err != nil {
		log.Fatal(err)
	}
	log.Println("SQLite to PostgreSQL migration completed; SQLite source was preserved")
}

// Keep migration coverage aligned with the portable server schema instead
// of maintaining an independent, easily outdated list of copied tables.
func migrationModels() []any {
	return append(repository.SchemaModels(), &service.MetricSample{}, &model.AnalyticsView{})
}

func copyMigrationTables(source, destination *gorm.DB) error {
	for _, value := range migrationModels() {
		statement := &gorm.Statement{DB: destination}
		if err := statement.Parse(value); err != nil {
			return err
		}
		table := statement.Schema.Table
		if !source.Migrator().HasTable(table) {
			continue
		}
		if err := copyTable(source, destination, table); err != nil {
			return err
		}
	}
	return nil
}

// copyTable deliberately uses database rows instead of GORM's FindInBatches:
// the source and destination schemas are compatible but the migration must
// preserve every column (including columns added after this binary was built).
func copyTable(source, destination *gorm.DB, table string) error {
	// Keep explicit names for legacy SQLite databases. ColumnTypes is normally
	// enough, but older Postgres drivers can report an empty type before the
	// first row is inserted.
	boolColumns := map[string]bool{
		"enabled":       true,
		"is_aggregated": true,
	}
	if columnTypes, err := destination.Migrator().ColumnTypes(table); err == nil {
		for _, column := range columnTypes {
			databaseType := column.DatabaseTypeName()
			if strings.EqualFold(databaseType, "boolean") || strings.EqualFold(databaseType, "bool") {
				name := column.Name()
				boolColumns[name] = true
			}
		}
	}
	rows, err := source.Table(table).Rows()
	if err != nil {
		return fmt.Errorf("read %s: %w", table, err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return fmt.Errorf("columns %s: %w", table, err)
	}
	for batch := 1; ; batch++ {
		records := make([]map[string]any, 0, batchSize)
		for len(records) < batchSize && rows.Next() {
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range values {
				pointers[i] = &values[i]
			}
			if err := rows.Scan(pointers...); err != nil {
				return fmt.Errorf("scan %s: %w", table, err)
			}
			record := make(map[string]any, len(columns))
			for i, column := range columns {
				// SQLite drivers may return []byte backed by a reused buffer.
				if boolColumns[column] {
					converted, err := sqliteBool(values[i])
					if err != nil {
						return fmt.Errorf("convert %s.%s to boolean: %w", table, column, err)
					}
					record[column] = converted
				} else if bytes, ok := values[i].([]byte); ok {
					record[column] = append([]byte(nil), bytes...)
				} else {
					record[column] = values[i]
				}
			}
			records = append(records, record)
		}
		if len(records) == 0 {
			break
		}
		// A conflict can indicate a divergent or partially migrated destination.
		// Never report success after silently discarding source rows. Roll back
		// the entire affected batch, without overwriting existing destination data.
		if err := destination.Transaction(func(tx *gorm.DB) error {
			result := tx.Table(table).Clauses(clause.OnConflict{DoNothing: true}).Create(&records)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != int64(len(records)) {
				return fmt.Errorf("destination conflict or incomplete insert: copied %d of %d rows; reconcile destination before retrying", result.RowsAffected, len(records))
			}
			return nil
		}); err != nil {
			return fmt.Errorf("copy %s batch %d: %w", table, batch, err)
		}
		log.Printf("migrated %s batch %d (%d rows)", table, batch, len(records))
	}
	return rows.Err()
}

func sqliteBool(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	switch typed := value.(type) {
	case bool:
		return typed, nil
	case int64:
		return typed != 0, nil
	case int:
		return typed != 0, nil
	case []byte:
		return sqliteBool(string(typed))
	case string:
		parsed, err := strconv.ParseBool(typed)
		if err == nil {
			return parsed, nil
		}
		integer, integerErr := strconv.ParseInt(typed, 10, 64)
		if integerErr == nil {
			return integer != 0, nil
		}
		return nil, fmt.Errorf("invalid value %q", typed)
	default:
		return nil, fmt.Errorf("unsupported value type %T", value)
	}
}
