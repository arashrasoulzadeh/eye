package main

import (
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestCopyTableRejectsConflictingDestinationBatch(t *testing.T) {
	open := func(name string) *gorm.DB {
		t.Helper()
		db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), name+".db")), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		pool, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Close() })
		if err := db.Exec("CREATE TABLE fixture (id TEXT PRIMARY KEY, payload TEXT NOT NULL)").Error; err != nil {
			t.Fatal(err)
		}
		return db
	}
	for _, conflict := range []bool{false, true} {
		name := "empty destination"
		if conflict {
			name = "conflicting destination"
		}
		t.Run(name, func(t *testing.T) {
			source, destination := open("source"), open("destination")
			if err := source.Exec("INSERT INTO fixture VALUES ('a','source-a'),('b','source-b')").Error; err != nil {
				t.Fatal(err)
			}
			if conflict {
				if err := destination.Exec("INSERT INTO fixture VALUES ('a','existing-a')").Error; err != nil {
					t.Fatal(err)
				}
			}
			err := copyTable(source, destination, "fixture")
			if (err != nil) != conflict {
				t.Fatalf("copy error=%v, conflict=%v", err, conflict)
			}
			var rows []struct { ID, Payload string }
			if err := destination.Table("fixture").Order("id").Find(&rows).Error; err != nil {
				t.Fatal(err)
			}
			if conflict {
				if len(rows) != 1 || rows[0].ID != "a" || rows[0].Payload != "existing-a" {
					t.Fatal("conflicting batch altered existing data or left a partial insert")
				}
			} else if len(rows) != 2 || rows[0].Payload != "source-a" || rows[1].Payload != "source-b" {
				t.Fatal("nonconflicting batch did not copy exactly")
			}
		})
	}
}
