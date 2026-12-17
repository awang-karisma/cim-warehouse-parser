package api_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/awang-karisma/warehouse-parser/internal/teststorage"
	"github.com/awang-karisma/warehouse-parser/pkg/api"
	"github.com/awang-karisma/warehouse-parser/pkg/model"
)

// An unconfigured Sheets connection must explain itself to operators who can configure it,
// naming the missing variables (never values) and the source sync falls back to.
func TestSheetsStatusExplainsDisabledConnection(t *testing.T) {
	store, err := teststorage.OpenSQLite(t, filepath.Join(t.TempDir(), "disabled.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	grantDefaultUser(t, store, model.PermSheetsConnectionConfigure)
	cookie := fixtureIdentity(t, store, "operator@example.test", 2)

	cfg := fixtureConfig()
	cfg.SheetsPickerAPIKey = "picker-secret-value"
	srv := api.New(api.Config{Store: store, AppConfig: cfg, SheetsFallback: api.SheetsFallbackServiceAccount})
	code, body := sheetsRequest(t, srv, http.MethodGet, "/api/v1/sheets-connection", cookie, "")
	if code != http.StatusOK {
		t.Fatalf("status = %d: %s", code, body)
	}
	var got struct {
		State    string   `json:"state"`
		Missing  []string `json:"missing"`
		Fallback string   `json:"fallback"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	want := []string{"SHEETS_OAUTH_CLIENT_ID", "SHEETS_OAUTH_CLIENT_SECRET", "SHEETS_OAUTH_ENCRYPTION_KEY"}
	if got.State != "disabled" || !slices.Equal(got.Missing, want) || got.Fallback != api.SheetsFallbackServiceAccount {
		t.Fatalf("disabled status = %+v, want missing %v and fallback %q", got, want, api.SheetsFallbackServiceAccount)
	}
	if strings.Contains(string(body), "picker-secret-value") || strings.Contains(string(body), "fixture") {
		t.Fatalf("status leaked configured values: %s", body)
	}

	// Without a named fallback the status reports CSV, the legacy fetcher's last resort.
	srv = api.New(api.Config{Store: store, AppConfig: cfg})
	_, body = sheetsRequest(t, srv, http.MethodGet, "/api/v1/sheets-connection", cookie, "")
	if err := json.Unmarshal(body, &got); err != nil || got.Fallback != api.SheetsFallbackCSV {
		t.Fatalf("default fallback = %q (%v), want %q", got.Fallback, err, api.SheetsFallbackCSV)
	}

	// GOOGLE_CLIENT_ID is required alongside the OAuth client, so it is named when absent.
	cfg.GoogleClientID = ""
	if missing := api.SheetsMissingSettings(cfg); !slices.Contains(missing, "GOOGLE_CLIENT_ID") {
		t.Fatalf("missing = %v, want GOOGLE_CLIENT_ID", missing)
	}
}
