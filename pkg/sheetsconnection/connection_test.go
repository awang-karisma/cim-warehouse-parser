package sheetsconnection

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/storage"
	"golang.org/x/oauth2"
)

func TestConsentAttemptIsolation(t *testing.T) {
	ctx := context.Background()
	opts := storage.Options{Driver: storage.SQLite, Path: filepath.Join(t.TempDir(), "test.db")}
	if _, _, err := storage.RunMigration(ctx, opts, "up", 0); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.UpsertUser(ctx, "operator@example.test", "Operator", ""); err != nil {
		t.Fatal(err)
	}
	cfg := Config{OAuth: oauth2.Config{ClientID: "client", RedirectURL: "http://localhost/api/v1/sheets-connection/callback", Endpoint: oauth2.Endpoint{AuthURL: "https://example.test/auth"}}, SpreadsheetID: "fixture"}
	c, err := New(ctx, cfg, store)
	if err != nil {
		t.Fatal(err)
	}
	op := Operator{Access: storage.AccessContext{Email: "operator@example.test", IsSuperadmin: func(string) bool { return true }}, ExpiresAt: time.Now().Add(time.Hour), SessionDigest: [32]byte{1}}
	if _, err := c.Start(ctx, op); err != nil {
		t.Fatal(err)
	}
	if got, err := c.Complete(ctx, op, "wrong", "code", ""); err != nil || got != InvalidAttempt {
		t.Fatalf("wrong state: %s %v", got, err)
	}
	if state, err := c.Status(ctx); err != nil || state != NotConnected {
		t.Fatalf("status: %s %v", state, err)
	}
	if err := c.Disconnect(ctx, op); err != nil {
		t.Fatal(err)
	}
}
