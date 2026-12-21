package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/awang-karisma/warehouse-parser/internal/teststorage"
	"github.com/awang-karisma/warehouse-parser/pkg/api"
	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/sheetsconnection"
	"github.com/awang-karisma/warehouse-parser/pkg/storage"
	"github.com/awang-karisma/warehouse-parser/pkg/worker"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
)

func TestSheetsConnectionFlow(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dbPath := filepath.Join(t.TempDir(), "private.db")
	store, err := teststorage.OpenSQLite(t, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	grantDefaultUser(t, store, model.PermSheetsConnectionConfigure, model.PermSyncTrigger, model.PermItemRead, model.PermPurchaseOrderRead)
	cookie := fixtureIdentity(t, store, "operator@example.test", 2)
	var revoked atomic.Int32
	var exchanges, refreshes atomic.Int32
	var invalidGrant atomic.Bool
	var blankHeaders atomic.Bool
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/revoke" {
			revoked.Add(1)
			return
		}
		if r.URL.Path == "/token" {
			_ = r.ParseForm()
			if r.Form.Get("grant_type") == "authorization_code" {
				exchanges.Add(1)
				if r.Form.Get("redirect_uri") != "http://localhost" || r.Form.Get("code_verifier") != "" {
					http.Error(w, "popup codes are exchanged with the page origin", 400)
					return
				}
				fmt.Fprint(w, `{"access_token":"access","refresh_token":"fixture-refresh-secret","token_type":"Bearer","expires_in":3600}`)
				return
			}
			refreshes.Add(1)
			if invalidGrant.Load() {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error":"invalid_grant","error_description":"sensitive-provider-response"}`)
				return
			}
			fmt.Fprint(w, `{"access_token":"refreshed","token_type":"Bearer","expires_in":3600}`)
			return
		}
		if !strings.Contains(r.URL.Path, "private-fixture-sheet") {
			http.Error(w, "wrong sheet", 400)
			return
		}
		if strings.HasSuffix(r.URL.Path, ":batchGet") {
			if blankHeaders.Load() {
				fmt.Fprint(w, `{"valueRanges":[{"values":[[" "]]},{"values":[["Tanggal"]]}]}`)
				return
			}
			fmt.Fprint(w, `{"valueRanges":[{"values":[["Tanggal"]]},{"values":[["Tanggal"]]}]}`)
			return
		}
		if strings.Contains(r.URL.Path, "/values/") {
			if strings.Contains(strings.ToUpper(r.URL.Path), "PEMBELIAN") {
				fmt.Fprint(w, `{"values":[["Tanggal","Pemasok","Kode Barang","NIE","Nama Barang","Jumlah","Satuan","Status Order","Keterangan","Catatan"],["02/01/2026","Vendor","","","Private PO Widget","2","box","","",""]]}`)
				return
			}
			fmt.Fprint(w, `{"values":[["Tanggal","Customer","Area","Nama Barang","Jumlah","Satuan","Tanggal Pengiriman","Lead Time Pengiriman","Jumlah Terkirim","Belum Terkirim","Status Order","Status Barang","Keterangan","Catatan"],["02/01/2026","RS Narmada","Lombok Barat","Yellowtip","6","SAK","07/01/2026","5","6","0","SELESAI","DONE","",""]]}`)
			return
		}
		fmt.Fprint(w, `{"spreadsheetId":"private-fixture-sheet","sheets":[{"properties":{"title":"PESANAN"}},{"properties":{"title":"PERMINTAAN PEMBELIAN"}}]}`)
	}))
	defer fake.Close()
	cfg := sheetsconnection.Config{OAuth: oauth2.Config{ClientID: "client", ClientSecret: "secret", Endpoint: oauth2.Endpoint{AuthURL: fake.URL + "/auth", TokenURL: fake.URL + "/token"}}, SpreadsheetID: "private-fixture-sheet", RevokeURL: fake.URL + "/revoke"}
	manager, err := sheetsconnection.New(ctx, cfg, store, option.WithEndpoint(fake.URL+"/"))
	if err != nil {
		t.Fatal(err)
	}
	bypass := false
	w, err := worker.NewWithFetcherSource(worker.Config{Interval: time.Hour, WorkHoursStart: "00:00", WorkHoursEnd: "00:00", BypassWorkHoursOnFirstSync: &bypass}, store, manager.Fetcher)
	if err != nil {
		t.Fatal(err)
	}
	srv := api.New(api.Config{Store: store, Worker: w, AppConfig: fixtureConfig(), SheetsConnection: manager})
	events := w.Subscribe()
	defer w.Unsubscribe(events)
	workerCtx, stopWorker := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); w.Start(workerCtx) }()
	code, data := sheetsRequest(t, srv, "POST", "/api/v1/sheets-connection/start", cookie, "")
	var started sheetsconnection.Attempt
	if code != 200 || json.Unmarshal(data, &started) != nil {
		t.Fatalf("start: %d %s", code, data)
	}
	completion := `{"state":"` + started.State + `","code":"test"}`
	if code, data = sheetsRequest(t, srv, "POST", "/api/v1/sheets-connection/complete", cookie, completion); code != 200 || !strings.Contains(string(data), `"connected"`) {
		t.Fatalf("complete: %d %s", code, data)
	}
	for {
		select {
		case evt := <-events:
			if evt.Status == string(model.SyncSuccess) {
				goto synced
			}
			if evt.Status == string(model.SyncError) {
				t.Fatalf("sync failed: %s", evt.Error)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
synced:
	items, _, err := store.GetItems(ctx, storage.ItemFilter{})
	if err != nil || len(items) != 1 || items[0].NamaBarang != "Yellowtip" {
		t.Fatalf("items: %+v %v", items, err)
	}
	po, err := store.GetPurchaseOrderItems(ctx, model.PurchaseOrderFilter{})
	if err != nil || len(po.Items) != 1 || po.Items[0].NamaBarang != "Private PO Widget" {
		t.Fatalf("PO: %+v %v", po, err)
	}
	if payload := requestRBAC(t, srv, "GET", "/api/v1/items", cookie, "", 200); !strings.Contains(string(payload), "Yellowtip") {
		t.Fatalf("items API: %s", payload)
	}
	if payload := requestRBAC(t, srv, "GET", "/api/v1/purchase-orders", cookie, "", 200); !strings.Contains(string(payload), "Private PO Widget") {
		t.Fatalf("purchase orders API: %s", payload)
	}
	if exchanges.Load() != 1 || refreshes.Load() != 1 {
		t.Fatalf("token calls: exchanges %d refreshes %d", exchanges.Load(), refreshes.Load())
	}
	raw, err := store.ReadSheetsOAuthGrant(ctx)
	if err != nil || strings.Contains(raw, "fixture-refresh-secret") || raw == "" {
		t.Fatalf("invalid encrypted grant: %v", err)
	}
	if code, data = sheetsRequest(t, srv, "POST", "/api/v1/sheets-connection/complete", cookie, completion); code != 200 || !strings.Contains(string(data), "invalid_attempt") {
		t.Fatalf("replay: %d %s", code, data)
	}
	if exchanges.Load() != 1 {
		t.Fatal("replay reached Google")
	}
	blankHeaders.Store(true)
	if result := sheetsConsent(t, srv, cookie, ""); result != "connected" {
		t.Fatalf("consent should not require deployment tab headers: %s", result)
	}
	after, err := store.ReadSheetsOAuthGrant(ctx)
	if err != nil || after == "" || after == raw {
		t.Fatalf("successful reconnect did not install new grant: %v", err)
	}
	blankHeaders.Store(false)
	stopWorker()
	<-done
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.Open(ctx, storage.Options{Driver: storage.SQLite, Path: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager, err = sheetsconnection.New(ctx, cfg, store, option.WithEndpoint(fake.URL+"/"))
	if err != nil {
		t.Fatal(err)
	}
	w, err = worker.NewWithFetcherSource(worker.Config{}, store, manager.Fetcher)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.RunOnce(ctx, true); err != nil {
		t.Fatalf("restart sync: %v", err)
	}
	if exchanges.Load() != 2 || refreshes.Load() != 3 {
		t.Fatalf("restart token calls: %d / %d", exchanges.Load(), refreshes.Load())
	}
	badCfg := cfg
	badCfg.EncryptionKey[0] = 1
	badManager, err := sheetsconnection.New(ctx, badCfg, store, option.WithEndpoint(fake.URL+"/"))
	if err != nil {
		t.Fatal(err)
	}
	if status, err := badManager.Status(ctx); err != nil || status != sheetsconnection.ReconnectRequired {
		t.Fatalf("wrong key status: %s %v", status, err)
	}
	invalidGrant.Store(true)
	manager, err = sheetsconnection.New(ctx, cfg, store, option.WithEndpoint(fake.URL+"/"))
	if err != nil {
		t.Fatal(err)
	}
	w, err = worker.NewWithFetcherSource(worker.Config{}, store, manager.Fetcher)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.RunOnce(ctx, true); err == nil || !strings.Contains(err.Error(), "authorization is invalid") || strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("invalid grant error: %v", err)
	}
	items, _, err = store.GetItems(ctx, storage.ItemFilter{})
	if err != nil || len(items) != 1 || items[0].NamaBarang != "Yellowtip" {
		t.Fatalf("mirror after invalid grant: %+v %v", items, err)
	}
	po, err = store.GetPurchaseOrderItems(ctx, model.PurchaseOrderFilter{})
	if err != nil || len(po.Items) != 1 || po.Items[0].NamaBarang != "Private PO Widget" {
		t.Fatalf("PO after invalid grant: %+v %v", po, err)
	}
	srv = api.New(api.Config{Store: store, Worker: w, AppConfig: fixtureConfig(), SheetsConnection: manager})
	if code, _ = sheetsRequest(t, srv, "DELETE", "/api/v1/sheets-connection", cookie, ""); code != 204 {
		t.Fatalf("disconnect: %d", code)
	}
	if revoked.Load() != 1 {
		t.Fatalf("disconnect revoked %d times", revoked.Load())
	}
	if err = w.RunOnce(ctx, true); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("disconnected sync: %v", err)
	}
	items, _, err = store.GetItems(ctx, storage.ItemFilter{})
	if err != nil || len(items) != 1 || items[0].NamaBarang != "Yellowtip" {
		t.Fatalf("mirror after disconnect: %+v %v", items, err)
	}
}
