package main

import (
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSQLiteBool(t *testing.T) {
	tests := []struct {
		name  string
		input any
		want  any
	}{
		{"zero", int64(0), false},
		{"one", int64(1), true},
		{"bytes zero", []byte("0"), false},
		{"bytes one", []byte("1"), true},
		{"bool", true, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := sqliteBool(test.input)
			if err != nil || got != test.want {
				t.Fatalf("sqliteBool(%#v) = %#v, %v; want %#v", test.input, got, err, test.want)
			}
		})
	}
}

func TestSQLiteMigrationSourceIsReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.db")
	writer, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Exec("CREATE TABLE fixture (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err := writer.Exec("INSERT INTO fixture VALUES (1)").Error; err != nil {
		t.Fatal(err)
	}
	pool, err := writer.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	dsn, err := sqliteSourceDSN(path)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	readPool, err := reader.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer readPool.Close()
	var count int64
	if err := reader.Table("fixture").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("read fixture: count=%d error=%v", count, err)
	}
	if err := reader.Exec("INSERT INTO fixture VALUES (2)").Error; err == nil {
		t.Fatal("migration source unexpectedly permits writes")
	}
}
