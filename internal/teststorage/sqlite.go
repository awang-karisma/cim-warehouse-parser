package teststorage

import (
	"path/filepath"
	"testing"

	"github.com/awang-karisma/warehouse-parser/pkg/storage"
)

// OpenSQLite provisions and opens a SQLite database for a test.
func OpenSQLite(t testing.TB, path string) (*storage.Storage, error) {
	t.Helper()
	if path == "" {
		path = filepath.Join(t.TempDir(), "warehouse.db")
	}
	opts := storage.Options{Driver: storage.SQLite, Path: path}
	if _, _, err := storage.RunMigration(t.Context(), opts, "up", 0); err != nil {
		return nil, err
	}
	return storage.Open(t.Context(), opts)
}
