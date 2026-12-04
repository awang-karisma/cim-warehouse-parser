package storage

import (
	"path/filepath"
	"testing"
)

func openSQLiteFixture(t testing.TB, path string) (*Storage, error) {
	t.Helper()
	if path == "" {
		path = filepath.Join(t.TempDir(), "warehouse.db")
	}
	opts := Options{Driver: SQLite, Path: path}
	if _, _, err := RunMigration(t.Context(), opts, "up", 0); err != nil {
		return nil, err
	}
	return Open(t.Context(), opts)
}
