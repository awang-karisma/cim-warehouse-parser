package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/model"
)

func TestSheetsConnectionStorageContract(t *testing.T) {
	for _, driver := range []Driver{SQLite, Postgres} {
		t.Run(string(driver), func(t *testing.T) {
			ctx := context.Background()
			var store *Storage
			var err error
			if driver == SQLite {
				store, err = openSQLiteFixture(t, filepath.Join(t.TempDir(), "test.db"))
			} else {
				db, dsn := postgresFixture(t)
				provider, e := postgresProvider(db)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = provider.Up(ctx); e != nil {
					t.Fatal(e)
				}
				store, err = Open(ctx, Options{Driver: Postgres, DSN: dsn})
			}
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			if _, err = store.UpsertUser(ctx, "operator@example.test", "operator", ""); err != nil {
				t.Fatal(err)
			}
			if err = store.AssignUserRole(ctx, AccessContext{AuthDisabled: true}, "operator@example.test", 2); err != nil {
				t.Fatal(err)
			}
			if _, err = store.UpdateRole(ctx, AccessContext{AuthDisabled: true}, 2, RoleInput{Name: "user", Permissions: []string{string(model.PermSheetsConnectionConfigure)}}); err != nil {
				t.Fatal(err)
			}
			if err = store.SetAppSettings(ctx, map[string]string{sheetsOAuthGrantKey: "grant", sheetsOAuthAttemptKey: "attempt"}); err != nil {
				t.Fatal(err)
			}
			access := AccessContext{Email: "operator@example.test"}
			expiry := time.Now().Add(time.Hour)
			edit := func(r SheetsOAuthRecords) (SheetsOAuthRecords, error) { return SheetsOAuthRecords{}, nil }
			if err = store.EditSheetsOAuthRecords(ctx, access, expiry, true, edit); !errors.Is(err, ErrForbidden) {
				t.Fatalf("trigger-required edit: %v", err)
			}
			vals, err := store.GetAppSettings(ctx, []string{sheetsOAuthGrantKey, sheetsOAuthAttemptKey})
			if err != nil || vals[sheetsOAuthGrantKey] != "grant" || vals[sheetsOAuthAttemptKey] != "attempt" {
				t.Fatalf("records changed: %v %v", vals, err)
			}
			if err = store.EditSheetsOAuthRecords(ctx, access, expiry, false, edit); err != nil {
				t.Fatal(err)
			}
			vals, err = store.GetAppSettings(ctx, []string{sheetsOAuthGrantKey, sheetsOAuthAttemptKey})
			if err != nil || vals[sheetsOAuthGrantKey] != "" || vals[sheetsOAuthAttemptKey] != "" {
				t.Fatalf("records not cleared: %v %v", vals, err)
			}
		})
	}
}
