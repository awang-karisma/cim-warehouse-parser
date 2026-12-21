package main

import (
	"context"
	"strings"
	"testing"

	"github.com/awang-karisma/warehouse-parser/internal/teststorage"
)

func TestDatabaseSheetsFetcherRequiresSettings(t *testing.T) {
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_, err = (&databaseSheetsFetcher{store: store}).resolve(context.Background())
	if err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("expected first-run setup error, got %v", err)
	}
}
