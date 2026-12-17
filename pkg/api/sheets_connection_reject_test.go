package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
)

func TestSheetsConnectionRejectsInvalidCallbacks(t *testing.T) {
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	grantDefaultUser(t, store, model.PermSheetsConnectionConfigure, model.PermSyncTrigger)
	first := fixtureIdentity(t, store, "first@example.test", 2)
	second := fixtureIdentity(t, store, "second@example.test", 2)
	var calls atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "sensitive token response", 400)
	}))
	defer fake.Close()
	manager, err := sheetsconnection.New(context.Background(), sheetsconnection.Config{OAuth: oauth2.Config{ClientID: "client", Endpoint: oauth2.Endpoint{AuthURL: fake.URL + "/auth", TokenURL: fake.URL + "/token"}}, SpreadsheetID: "private"}, store)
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
	send := func(method, path, cookie, origin, body string) (int, http.Header, []byte) {
		t.Helper()
		req, _ := http.NewRequest(method, path, strings.NewReader(body))
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: cookie})
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
			req.Header.Set("X-Requested-With", "XmlHttpRequest")
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, e := srv.App().Test(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		var data json.RawMessage
		_ = json.NewDecoder(res.Body).Decode(&data)
		return res.StatusCode, res.Header, data
	}
	const self = "http://localhost" // the in-memory test request's own scheme and host
	if status, _, _ := send("POST", "/api/v1/sheets-connection/start", first, "https://attacker.test", ""); status != 403 {
		t.Fatalf("origin: %d", status)
	}
	// Without the custom header a request is refused even from this origin.
	req, _ := http.NewRequest("POST", "/api/v1/sheets-connection/start", nil)
	req.Header.Set("Origin", self)
	req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: first})
	if res, _ := srv.App().Test(req); res.StatusCode != 403 {
		t.Fatalf("missing X-Requested-With: %d", res.StatusCode)
	}
	req, _ = http.NewRequest("POST", "/api/v1/sheets-connection/start", nil)
	req.Header.Set("Origin", self)
	req.Header.Set("X-Requested-With", "XmlHttpRequest")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: first})
	if res, _ := srv.App().Test(req); res.StatusCode != 403 {
		t.Fatalf("cross-site fetch metadata: %d", res.StatusCode)
	}
	status, _, body := send("POST", "/api/v1/sheets-connection/start", first, self, "")
	if status != 200 {
		t.Fatalf("start: %d %s", status, body)
	}
	var started sheetsconnection.Attempt
	if err = json.Unmarshal(body, &started); err != nil || started.State == "" || started.ClientID != "client" {
		t.Fatalf("attempt: %s %v", body, err)
	}
	complete := `{"state":"` + started.State + `","code":"x"}`
	if status, _, _ := send("GET", "/api/v1/sheets-connection/complete", first, self, ""); status != 405 && status != 404 {
		t.Fatalf("GET complete: %d", status)
	}
	if status, _, _ := send("POST", "/api/v1/sheets-connection/complete", first, self, `{"state":"x","code":"a","error":"b"}`); status != 400 {
		t.Fatalf("code and error: %d", status)
	}
	if status, _, _ := send("POST", "/api/v1/sheets-connection/complete", "", self, complete); status != 401 {
		t.Fatalf("missing cookie: %d", status)
	}
	if status, _, body := send("POST", "/api/v1/sheets-connection/complete", second, self, complete); status != 200 || !strings.Contains(string(body), "invalid_attempt") {
		t.Fatalf("foreign session: %d %s", status, body)
	}
	grantDefaultUser(t, store, model.PermSheetsConnectionConfigure)
	if status, _, _ := send("POST", "/api/v1/sheets-connection/complete", first, self, complete); status != 403 {
		t.Fatalf("revoked: %d", status)
	}
	if status, _, _ := send("POST", "/api/v1/sheets-connection/start", first, self, ""); status != 403 {
		t.Fatalf("configure only start: %d", status)
	}
	if status, _, _ := send("DELETE", "/api/v1/sheets-connection", first, self, ""); status != 204 {
		t.Fatalf("configure only disconnect: %d", status)
	}
	if calls.Load() != 0 {
		t.Fatalf("invalid completion reached provider %d times", calls.Load())
	}
}
