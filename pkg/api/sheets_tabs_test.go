package api_test

import (
	"context"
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
	"github.com/awang-karisma/warehouse-parser/pkg/worker"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
)

func TestSheetsTabSelectionUsesSavedAuthorization(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store, err := teststorage.OpenSQLite(t, filepath.Join(t.TempDir(), "tabs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	grantDefaultUser(t, store, model.PermSheetsConnectionConfigure, model.PermSyncTrigger)
	cookie := fixtureIdentity(t, store, "operator@example.test", 2)
	var exchanges atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/token" {
			if r.FormValue("grant_type") == "authorization_code" {
				exchanges.Add(1)
			}
			fmt.Fprint(w, `{"access_token":"access","refresh_token":"refresh","token_type":"Bearer","expires_in":3600}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, ":batchGet") {
			fmt.Fprint(w, `{"valueRanges":[{"values":[["Tanggal"]]},{"values":[["Tanggal"]]}]}`)
			return
		}
		fmt.Fprint(w, `{"spreadsheetId":"tabs-fixture-sheet-000000","properties":{"title":"Tabs fixture"},"sheets":[{"properties":{"title":"Orders"}},{"properties":{"title":"Purchases"}},{"properties":{"title":"Archive"}}]}`)
	}))
	defer fake.Close()
	cfg := sheetsconnection.Config{
		OAuth:         oauth2.Config{ClientID: "client", ClientSecret: "secret", RedirectURL: "http://localhost/api/v1/sheets-connection/callback", Endpoint: oauth2.Endpoint{AuthURL: fake.URL + "/auth", TokenURL: fake.URL + "/token"}},
		SpreadsheetID: "tabs-fixture-sheet-000000", SheetName: "Orders", POSheetName: "Purchases",
	}
	manager, err := sheetsconnection.New(ctx, cfg, store, option.WithEndpoint(fake.URL+"/"))
	if err != nil {
		t.Fatal(err)
	}
	w, err := worker.New(worker.Config{Interval: time.Hour}, store, worker.FetcherFunc(func(context.Context, map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error) {
		return nil, nil, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	srv := api.New(api.Config{Store: store, Worker: w, AppConfig: fixtureConfig(), SheetsConnection: manager})
	if result := sheetsConsent(t, srv, cookie, ""); result != "connected" {
		t.Fatalf("connect: %s", result)
	}
	code, data := sheetsRequest(t, srv, "GET", "/api/v1/sheets-connection/sheets", cookie, "")
	if code != http.StatusOK || !strings.Contains(string(data), `"Orders"`) || !strings.Contains(string(data), `"Purchases"`) {
		t.Fatalf("tabs: %d %s", code, data)
	}
	code, data = sheetsRequest(t, srv, "PUT", "/api/v1/sheets-connection/sheets", cookie, `{"primary_sheet":"Archive","purchase_order_sheet":"Purchases"}`)
	if code != http.StatusOK || !strings.Contains(string(data), `"primary_sheet":"Archive"`) {
		t.Fatalf("save tabs: %d %s", code, data)
	}
	if exchanges.Load() != 1 {
		t.Fatalf("tab selection reauthenticated: %d authorization-code exchanges", exchanges.Load())
	}
	catalog, err := manager.AvailableSheets(ctx)
	if err != nil || catalog.PrimarySheet != "Archive" || catalog.PurchaseOrderSheet != "Purchases" {
		t.Fatalf("saved catalog: %+v %v", catalog, err)
	}
}
