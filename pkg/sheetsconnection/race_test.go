package sheetsconnection

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/storage"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
)

func TestConsentDisconnectWinsBlockedValidation(t *testing.T) {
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
	entered, release := make(chan struct{}), make(chan struct{})
	var revoked atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/revoke" {
			revoked.Add(1)
			return
		}
		if r.URL.Path == "/token" {
			fmt.Fprint(w, `{"access_token":"access","refresh_token":"refresh","token_type":"Bearer"}`)
			return
		}
		if r.URL.Path[len(r.URL.Path)-9:] == ":batchGet" {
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
	op := Operator{Access: storage.AccessContext{Email: "operator@example.test", IsSuperadmin: func(string) bool { return true }}, ExpiresAt: time.Now().Add(time.Hour), SessionDigest: [32]byte{1}}
	started, err := manager.Start(ctx, op)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan Result, 1)
	errs := make(chan error, 1)
	go func() {
		r, e := manager.Complete(ctx, op, CompleteInput{State: started.State, Code: "code", RedirectURI: "http://localhost"})
		result <- r
		errs <- e
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err = manager.Disconnect(ctx, op); err != nil {
		t.Fatal(err)
	}
	close(release)
	select {
	case r := <-result:
		if r != InvalidAttempt {
			t.Fatalf("result: %s", r)
		}
		if err = <-errs; err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if revoked.Load() != 1 {
		t.Fatalf("discarded refresh token revoked %d times", revoked.Load())
	}
	state, err := manager.Status(ctx)
	if err != nil || state != NotConnected {
		t.Fatalf("status: %s %v", state, err)
	}
}
