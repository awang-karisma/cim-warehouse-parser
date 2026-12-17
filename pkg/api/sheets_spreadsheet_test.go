package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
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

const (
	defaultSheet = "default-fixture-sheet-000000"
	chosenSheet  = "chosen-fixture-sheet-0000000"
	otherSheet   = "other-fixture-sheet-00000000"
	deniedSheet  = "denied-fixture-sheet-0000000"
	xlsxSheet    = "xlsx-fixture-sheet-000000000"
	noTabSheet   = "notab-fixture-sheet-00000000"
)

func sheetsRequest(t *testing.T, srv *api.Server, method, path, cookie, body string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Origin", "http://localhost") // the in-memory request's own origin
	req.Header.Set("X-Requested-With", "XmlHttpRequest")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.AddCookie(&http.Cookie{Name: "warehouse_session", Value: cookie})
	res, err := srv.App().Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, data
}

// sheetsConsent runs one popup consent: start, then complete with Google's code. extra holds
// additional JSON members for the completion body (for example `,"file_access":true`).
func sheetsConsent(t *testing.T, srv *api.Server, cookie, extra string) string {
	t.Helper()
	code, data := sheetsRequest(t, srv, "POST", "/api/v1/sheets-connection/start", cookie, "")
	var started struct {
		State string `json:"state"`
	}
	if code != 200 || json.Unmarshal(data, &started) != nil || started.State == "" {
		t.Fatalf("start: %d %s", code, data)
	}
	code, data = sheetsRequest(t, srv, "POST", "/api/v1/sheets-connection/complete", cookie, `{"state":"`+started.State+`","code":"c"`+extra+`}`)
	var done struct {
		Result string `json:"result"`
	}
	if code != 200 || json.Unmarshal(data, &done) != nil {
		t.Fatalf("complete: %d %s", code, data)
	}
	return done.Result
}

func TestSheetsSpreadsheetSelection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store, err := teststorage.OpenSQLite(t, filepath.Join(t.TempDir(), "spreadsheet.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	grantDefaultUser(t, store, model.PermSheetsConnectionConfigure, model.PermSyncTrigger, model.PermSystemRead)
	cookie := fixtureIdentity(t, store, "operator@example.test", 2)
	viewer := fixtureIdentity(t, store, "viewer@example.test", 1)
	fetched := make(chan string, 8)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/revoke" {
			return
		}
		if r.URL.Path == "/token" {
			fmt.Fprint(w, `{"access_token":"access","refresh_token":"refresh","token_type":"Bearer","expires_in":3600}`)
			return
		}
		var sheet string
		for _, candidate := range []string{defaultSheet, chosenSheet, otherSheet, deniedSheet, xlsxSheet, noTabSheet} {
			if strings.Contains(r.URL.Path, candidate) {
				sheet = candidate
			}
		}
		switch {
		case sheet == "":
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":{"code":404,"message":"Requested entity was not found.","status":"NOT_FOUND"}}`)
		case sheet == deniedSheet:
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"error":{"code":403,"message":"The caller does not have permission","status":"PERMISSION_DENIED"}}`)
		case sheet == xlsxSheet:
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"code":400,"message":"This operation is not supported for this document","status":"FAILED_PRECONDITION"}}`)
		case strings.HasSuffix(r.URL.Path, ":batchGet"):
			fmt.Fprint(w, `{"valueRanges":[{"values":[["Tanggal"]]}]}`)
		case strings.Contains(r.URL.Path, "/values/"):
			fetched <- sheet
			fmt.Fprint(w, `{"values":[["Tanggal","Customer","Area","Nama Barang","Jumlah","Satuan","Tanggal Pengiriman","Lead Time Pengiriman","Jumlah Terkirim","Belum Terkirim","Status Order","Status Barang","Keterangan","Catatan"]]}`)
		case sheet == noTabSheet:
			fmt.Fprint(w, `{"spreadsheetId":"x","properties":{"title":"No tab"},"sheets":[{"properties":{"title":"Sheet1"}}]}`)
		default:
			fmt.Fprintf(w, `{"spreadsheetId":%q,"properties":{"title":"Title %s"},"sheets":[{"properties":{"title":"PESANAN"}}]}`, sheet, sheet)
		}
	}))
	defer fake.Close()
	cfg := sheetsconnection.Config{OAuth: oauth2.Config{ClientID: "client", ClientSecret: "secret", Endpoint: oauth2.Endpoint{AuthURL: fake.URL + "/auth", TokenURL: fake.URL + "/token"}}, SpreadsheetID: defaultSheet, RevokeURL: fake.URL + "/revoke"}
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

	status := func() map[string]any {
		code, data := sheetsRequest(t, srv, "GET", "/api/v1/sheets-connection", cookie, "")
		var out map[string]any
		if code != 200 || json.Unmarshal(data, &out) != nil {
			t.Fatalf("status: %d %s", code, data)
		}
		return out
	}
	if s := status(); s["state"] != "not_connected" || s["spreadsheet_id"] != defaultSheet || s["spreadsheet_is_default"] != true {
		t.Fatalf("initial status: %v", s)
	}
	check := func(input string) sheetsconnection.Verification {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"spreadsheet": input})
		code, data := sheetsRequest(t, srv, "POST", "/api/v1/sheets-connection/spreadsheet/check", cookie, string(body))
		var v sheetsconnection.Verification
		if code != 200 || json.Unmarshal(data, &v) != nil {
			t.Fatalf("check %s: %d %s", input, code, data)
		}
		return v
	}
	if v := check(otherSheet); v.Result != sheetsconnection.VerdictNotConnected {
		t.Fatalf("check without grant: %+v", v)
	}
	if code, _ := sheetsRequest(t, srv, "POST", "/api/v1/sheets-connection/spreadsheet/check", cookie, `{"spreadsheet":"nope"}`); code != 400 {
		t.Fatalf("invalid input: %d", code)
	}
	if code, _ := sheetsRequest(t, srv, "POST", "/api/v1/sheets-connection/complete", cookie, `{"state":"x","code":"c","spreadsheet":"nope"}`); code != 400 {
		t.Fatalf("invalid completion input: %d", code)
	}

	// Connecting with a pasted URL verifies and saves that spreadsheet with the grant.
	if result := sheetsConsent(t, srv, cookie, `,"spreadsheet":"https://docs.google.com/spreadsheets/d/`+chosenSheet+`/edit#gid=0"`); result != "connected" {
		t.Fatalf("connect: %s", result)
	}
	if s := status(); s["state"] != "connected" || s["spreadsheet_id"] != chosenSheet || s["spreadsheet_is_default"] != false {
		t.Fatalf("connected status: %v", s)
	}

	for input, want := range map[string]sheetsconnection.Verdict{
		otherSheet: sheetsconnection.VerdictOK, deniedSheet: sheetsconnection.VerdictAccessDenied,
		xlsxSheet: sheetsconnection.VerdictExcelNeedsAccess, noTabSheet: sheetsconnection.VerdictMissingTab,
		"missing-fixture-sheet-000000": sheetsconnection.VerdictNotFound,
	} {
		if v := check(input); v.Result != want {
			t.Errorf("check %s: %+v, want %s", input, v, want)
		}
	}
	if v := check(otherSheet); v.Title != "Title "+otherSheet {
		t.Fatalf("title: %+v", v)
	}
	if s := status(); s["spreadsheet_id"] != chosenSheet {
		t.Fatalf("check must not save: %v", s)
	}

	// Saving an inaccessible spreadsheet keeps the current one.
	code, data := sheetsRequest(t, srv, "PUT", "/api/v1/sheets-connection/spreadsheet", cookie, `{"spreadsheet":"`+deniedSheet+`"}`)
	if code != 200 || !strings.Contains(string(data), `"access_denied"`) {
		t.Fatalf("save denied: %d %s", code, data)
	}
	if s := status(); s["spreadsheet_id"] != chosenSheet {
		t.Fatalf("denied save changed source: %v", s)
	}
	if code, _ = sheetsRequest(t, srv, "PUT", "/api/v1/sheets-connection/spreadsheet", viewer, `{"spreadsheet":"`+otherSheet+`"}`); code != 403 {
		t.Fatalf("viewer save: %d", code)
	}
	code, data = sheetsRequest(t, srv, "PUT", "/api/v1/sheets-connection/spreadsheet", cookie, `{"spreadsheet":"https://docs.google.com/spreadsheets/d/`+otherSheet+`/edit"}`)
	if code != 200 || !strings.Contains(string(data), `"ok"`) {
		t.Fatalf("save: %d %s", code, data)
	}
	if s := status(); s["spreadsheet_id"] != otherSheet {
		t.Fatalf("saved status: %v", s)
	}
	if code, data = sheetsRequest(t, srv, "GET", "/api/v1/config", cookie, ""); code != 200 || !strings.Contains(string(data), otherSheet) {
		t.Fatalf("config: %d %s", code, data)
	}
	if err = w.RunOnce(ctx, true); err != nil {
		t.Fatal(err)
	}
	if got := <-fetched; got != otherSheet {
		t.Fatalf("sync fetched %s", got)
	}

	// Disconnect and ClearData keep the selection.
	if code, _ = sheetsRequest(t, srv, "DELETE", "/api/v1/sheets-connection", cookie, ""); code != 204 {
		t.Fatalf("disconnect: %d", code)
	}
	if s := status(); s["state"] != "not_connected" || s["spreadsheet_id"] != otherSheet {
		t.Fatalf("after disconnect: %v", s)
	}
	if id, _ := store.ReadSheetsSpreadsheetID(ctx); id != otherSheet {
		t.Fatalf("stored: %s", id)
	}
	if err = store.ClearData(ctx); err != nil {
		t.Fatal(err)
	}
	if id, _ := store.ReadSheetsSpreadsheetID(ctx); id != otherSheet {
		t.Fatalf("stored after clear: %s", id)
	}
}
