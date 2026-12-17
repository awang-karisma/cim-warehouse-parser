package api_test

import (
	"bytes"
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
	"github.com/xuri/excelize/v2"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
)

func fixtureWorkbook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetName("Sheet1", "PESANAN"); err != nil {
		t.Fatal(err)
	}
	rows := [][]any{
		{"Tanggal", "Customer", "Area", "Nama Barang", "Jumlah", "Satuan", "Tanggal Pengiriman", "Lead Time Pengiriman", "Jumlah Terkirim", "Belum Terkirim", "Status Order", "Status Barang", "Keterangan", "Catatan"},
		{"02/01/2026", "RS Excel", "Lombok Barat", "Excel Widget", "4", "BOX", "", "", "0", "4", "", "", "", ""},
	}
	for i, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := f.SetSheetRow("PESANAN", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.NewSheet("PERMINTAAN PEMBELIAN"); err != nil {
		t.Fatal(err)
	}
	po := []any{"Tanggal", "Pemasok", "Kode Barang", "NIE", "Nama Barang", "Jumlah", "Satuan", "Status Order", "Keterangan", "Catatan"}
	if err := f.SetSheetRow("PERMINTAAN PEMBELIAN", "A1", &po); err != nil {
		t.Fatal(err)
	}
	po = []any{"03/01/2026", "Vendor", "", "", "Excel PO", "1", "box", "", "", ""}
	if err := f.SetSheetRow("PERMINTAAN PEMBELIAN", "A2", &po); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSheetsExcelFileAccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store, err := teststorage.OpenSQLite(t, filepath.Join(t.TempDir(), "excel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	grantDefaultUser(t, store, model.PermSheetsConnectionConfigure, model.PermSyncTrigger)
	cookie := fixtureIdentity(t, store, "operator@example.test", 2)
	workbook := fixtureWorkbook(t)
	const native, excel = "native-fixture-sheet-0000000", "excel-fixture-workbook-00000"
	const sheetsScope, driveScope = "https://www.googleapis.com/auth/spreadsheets.readonly", "https://www.googleapis.com/auth/drive.file"
	var grantedScope atomic.Value
	grantedScope.Store(sheetsScope)
	var picked, issueRefresh atomic.Bool
	var revoked atomic.Int32
	issueRefresh.Store(true)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/revoke":
			revoked.Add(1)
		case r.URL.Path == "/token":
			_ = r.ParseForm()
			if r.Form.Get("grant_type") == "authorization_code" && r.Form.Get("redirect_uri") != "http://localhost" {
				http.Error(w, "redirect_uri must be the page origin", 400)
				return
			}
			refresh := "" // Google returns a refresh token only for a first-time code exchange
			if r.Form.Get("grant_type") == "authorization_code" && issueRefresh.Load() {
				refresh = `"refresh_token":"refresh",`
			}
			fmt.Fprintf(w, `{"access_token":"access",%s"token_type":"Bearer","expires_in":3600,"scope":%q}`, refresh, grantedScope.Load())
		case strings.HasPrefix(r.URL.Path, "/files/"+excel):
			if !picked.Load() {
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, `{"error":{"code":404,"message":"File not found."}}`)
				return
			}
			if r.URL.Query().Get("alt") == "media" {
				w.Header().Set("Content-Type", "application/octet-stream")
				_, _ = w.Write(workbook)
				return
			}
			fmt.Fprintf(w, `{"id":%q,"name":"Orders.xlsx","mimeType":"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet","size":"%d"}`, excel, len(workbook))
		case strings.Contains(r.URL.Path, excel):
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"code":400,"message":"This operation is not supported for this document","status":"FAILED_PRECONDITION"}}`)
		case strings.HasSuffix(r.URL.Path, ":batchGet"):
			fmt.Fprint(w, `{"valueRanges":[{"values":[["Tanggal"]]},{"values":[["Tanggal"]]}]}`)
		case strings.Contains(r.URL.Path, native):
			fmt.Fprintf(w, `{"spreadsheetId":%q,"properties":{"title":"Native"},"sheets":[{"properties":{"title":"PESANAN"}},{"properties":{"title":"PERMINTAAN PEMBELIAN"}}]}`, native)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()
	cfg := sheetsconnection.Config{OAuth: oauth2.Config{ClientID: "123456789012-abc.apps.googleusercontent.com", ClientSecret: "secret", Endpoint: oauth2.Endpoint{AuthURL: fake.URL + "/auth", TokenURL: fake.URL + "/token"}}, SpreadsheetID: native, RevokeURL: fake.URL + "/revoke"}
	manager, err := sheetsconnection.New(ctx, cfg, store, option.WithEndpoint(fake.URL+"/"))
	if err != nil {
		t.Fatal(err)
	}
	w, err := worker.NewWithFetcherSource(worker.Config{}, store, manager.Fetcher)
	if err != nil {
		t.Fatal(err)
	}
	srv := api.New(api.Config{Store: store, Worker: w, AppConfig: fixtureConfig(), SheetsConnection: manager})

	consent := func(extra string) string { t.Helper(); return sheetsConsent(t, srv, cookie, extra) }
	check := func(input string) sheetsconnection.Verdict {
		t.Helper()
		code, data := sheetsRequest(t, srv, "POST", "/api/v1/sheets-connection/spreadsheet/check", cookie, `{"spreadsheet":"`+input+`"}`)
		var v sheetsconnection.Verification
		if code != 200 || json.Unmarshal(data, &v) != nil {
			t.Fatalf("check: %d %s", code, data)
		}
		return v.Result
	}

	// Connecting with an Excel link installs nothing and asks for file access.
	if result := consent(`,"spreadsheet":"https://docs.google.com/spreadsheets/d/` + excel + `/edit?gid=1"`); result != "excel_file" {
		t.Fatalf("excel connect: %s", result)
	}
	if raw, _ := store.ReadSheetsOAuthGrant(ctx); raw != "" || revoked.Load() != 1 {
		t.Fatalf("excel connect installed a grant or kept the token (revoked %d)", revoked.Load())
	}
	// A plain Sheets connection never requests drive.file.
	if result := consent(""); result != "connected" {
		t.Fatalf("connect: %s", result)
	}
	if v := check(excel); v != sheetsconnection.VerdictExcelNeedsAccess {
		t.Fatalf("before file access: %s", v)
	}
	if code, _ := sheetsRequest(t, srv, "POST", "/api/v1/sheets-connection/picker-session", cookie, ""); code != 409 {
		t.Fatalf("picker without scope: %d", code)
	}
	// Declining the extra scope on Google's screen changes nothing.
	// Google returns no new refresh token for an account that already consented: the saved one is
	// reused only after refreshing it proves the requested scope.
	issueRefresh.Store(false)
	if result := consent(`,"file_access":true`); result != "file_access_denied" {
		t.Fatalf("declined: %s", result)
	}
	grantedScope.Store(sheetsScope + " " + driveScope)
	if result := consent(`,"file_access":true`); result != "file_access_granted" {
		t.Fatalf("file access: %s", result)
	}
	if revoked.Load() != 1 {
		t.Fatalf("revoked a token while a grant was saved: %d", revoked.Load())
	}
	if id, _ := manager.SpreadsheetID(ctx); id != native {
		t.Fatalf("file access changed spreadsheet: %s", id)
	}
	code, data := sheetsRequest(t, srv, "POST", "/api/v1/sheets-connection/picker-session", cookie, "")
	var session sheetsconnection.PickerSession
	if code != 200 || json.Unmarshal(data, &session) != nil || session.AccessToken != "access" || session.AppID != "123456789012" || strings.Contains(string(data), "refresh") {
		t.Fatalf("picker session: %d %s", code, data)
	}
	if v := check(excel); v != sheetsconnection.VerdictExcelNeedsPick {
		t.Fatalf("before pick: %s", v)
	}
	picked.Store(true)
	if v := check(excel); v != sheetsconnection.VerdictOK {
		t.Fatalf("after pick: %s", v)
	}
	if code, data = sheetsRequest(t, srv, "PUT", "/api/v1/sheets-connection/spreadsheet", cookie, `{"spreadsheet":"`+excel+`"}`); code != 200 || !strings.Contains(string(data), `"ok"`) || !strings.Contains(string(data), "Orders.xlsx") {
		t.Fatalf("save: %d %s", code, data)
	}
	if err = w.RunOnce(ctx, true); err != nil {
		t.Fatalf("sync: %v", err)
	}
	items, _, err := store.GetItems(ctx, storage.ItemFilter{})
	if err != nil || len(items) != 1 || items[0].NamaBarang != "Excel Widget" || items[0].Customer != "RS Excel" {
		t.Fatalf("items: %+v %v", items, err)
	}
	po, err := store.GetPurchaseOrderItems(ctx, model.PurchaseOrderFilter{})
	if err != nil || len(po.Items) != 1 || po.Items[0].NamaBarang != "Excel PO" {
		t.Fatalf("PO: %+v %v", po, err)
	}
	// A file un-shared from the app fails the sync with an actionable message.
	picked.Store(false)
	if err = w.RunOnce(ctx, true); err == nil || !strings.Contains(err.Error(), "select it again") {
		t.Fatalf("unpicked sync: %v", err)
	}
}
