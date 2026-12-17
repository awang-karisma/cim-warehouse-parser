package sheetsconnection

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/storage"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
)

func TestConsentRevocationPreventsReplacement(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	opts := storage.Options{Driver: storage.SQLite, Path: filepath.Join(t.TempDir(), "test.db")}
	if _, _, err := storage.RunMigration(ctx, opts, "up", 0); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err = store.UpsertUser(ctx, "operator@example.test", "operator", ""); err != nil {
		t.Fatal(err)
	}
	if err = store.AssignUserRole(ctx, storage.AccessContext{AuthDisabled: true}, "operator@example.test", 2); err != nil {
		t.Fatal(err)
	}
	setGrants := func(grants ...string) {
		t.Helper()
		if _, err := store.UpdateRole(ctx, storage.AccessContext{AuthDisabled: true}, 2, storage.RoleInput{Name: "user", Permissions: grants}); err != nil {
			t.Fatal(err)
		}
	}
	setGrants(string(model.PermSheetsConnectionConfigure), string(model.PermSyncTrigger))
	entered, release := make(chan struct{}), make(chan struct{})
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/revoke" {
			t.Error("revoked while a saved grant exists")
			return
		}
		if r.URL.Path == "/token" {
			fmt.Fprint(w, `{"access_token":"access","refresh_token":"new-refresh","token_type":"Bearer"}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, ":batchGet") {
			fmt.Fprint(w, `{"valueRanges":[{"values":[["Tanggal"]]}]}`)
			return
		}
		close(entered)
		<-release
		fmt.Fprint(w, `{"sheets":[{"properties":{"title":"PESANAN"}}]}`)
	}))
	defer fake.Close()
	cfg := Config{OAuth: oauth2.Config{ClientID: "client", Endpoint: oauth2.Endpoint{AuthURL: fake.URL + "/auth", TokenURL: fake.URL + "/token"}}, SpreadsheetID: "test", RevokeURL: fake.URL + "/revoke"}
	manager, err := New(ctx, cfg, store, option.WithEndpoint(fake.URL+"/"))
	if err != nil {
		t.Fatal(err)
	}
	op := Operator{Access: storage.AccessContext{Email: "operator@example.test"}, ExpiresAt: time.Now().Add(time.Hour), SessionDigest: [32]byte{1}}
	old, err := manager.seal(grantKey, grant{RefreshToken: "old-refresh", ClientID: "client", SpreadsheetID: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.EditSheetsOAuthRecords(ctx, op.Access, op.ExpiresAt, true, func(r storage.SheetsOAuthRecords) (storage.SheetsOAuthRecords, error) { r.Grant = old; return r, nil }); err != nil {
		t.Fatal(err)
	}
	started, err := manager.Start(ctx, op)
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 1)
	go func() {
		_, e := manager.Complete(ctx, op, CompleteInput{State: started.State, Code: "code", RedirectURI: "http://localhost"})
		errs <- e
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	setGrants(string(model.PermSheetsConnectionConfigure))
	close(release)
	select {
	case err = <-errs:
		if !errors.Is(err, storage.ErrForbidden) {
			t.Fatalf("expected forbidden, got %v", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	saved, err := store.ReadSheetsOAuthGrant(ctx)
	if err != nil || saved != old {
		t.Fatalf("grant replaced: %v", err)
	}
}
