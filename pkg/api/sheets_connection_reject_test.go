package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	manager, err := sheetsconnection.New(context.Background(), sheetsconnection.Config{OAuth: oauth2.Config{ClientID: "client", RedirectURL: "http://localhost:3000/api/v1/sheets-connection/callback", Endpoint: oauth2.Endpoint{AuthURL: fake.URL + "/auth", TokenURL: fake.URL + "/token"}}, SpreadsheetID: "private"}, store)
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
	send := func(method, path, cookie, origin string) (int, http.Header, []byte) {
		t.Helper()
		req, _ := http.NewRequest(method, path, nil)
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: cookie})
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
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
	if status, _, _ := send("POST", "/api/v1/sheets-connection/start", first, "https://attacker.test"); status != 403 {
		t.Fatalf("origin: %d", status)
	}
	status, _, body := send("POST", "/api/v1/sheets-connection/start", first, "http://localhost:3000")
	if status != 200 {
		t.Fatalf("start: %d %s", status, body)
	}
	var started struct {
		URL string `json:"authorization_url"`
	}
	if err = json.Unmarshal(body, &started); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(started.URL)
	cb := "/api/v1/sheets-connection/callback?state=" + url.QueryEscape(u.Query().Get("state")) + "&code=x"
	if status, headers, _ := send("HEAD", cb, first, ""); status != 405 || headers.Get("Cache-Control") != "no-store" || headers.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("HEAD: %d %v", status, headers)
	}
	if status, _, _ := send("GET", cb, "", ""); status != 401 {
		t.Fatalf("missing cookie: %d", status)
	}
	if status, headers, _ := send("GET", cb, second, ""); status != 303 || !strings.HasSuffix(headers.Get("Location"), "invalid_attempt") {
		t.Fatalf("foreign session: %d %v", status, headers)
	}
	grantDefaultUser(t, store, model.PermSheetsConnectionConfigure)
	if status, _, _ := send("GET", cb, first, ""); status != 403 {
		t.Fatalf("revoked: %d", status)
	}
	if status, _, _ := send("POST", "/api/v1/sheets-connection/start", first, "http://localhost:3000"); status != 403 {
		t.Fatalf("configure only start: %d", status)
	}
	if status, _, _ := send("DELETE", "/api/v1/sheets-connection", first, "http://localhost:3000"); status != 204 {
		t.Fatalf("configure only disconnect: %d", status)
	}
	if calls.Load() != 0 {
		t.Fatalf("invalid callback reached provider %d times", calls.Load())
	}
}
