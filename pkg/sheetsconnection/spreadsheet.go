package sheetsconnection

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/parser"
	"github.com/awang-karisma/warehouse-parser/pkg/storage"
	"golang.org/x/oauth2"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/sheets/v4"
)

// ErrInvalidSpreadsheet reports input that is neither a spreadsheet ID nor a Google Sheets URL.
var ErrInvalidSpreadsheet = errors.New("invalid spreadsheet URL or ID")

// ErrInvalidSheetSelection reports a missing or invalid order tab selection.
var ErrInvalidSheetSelection = errors.New("an order sheet tab must be selected")

var spreadsheetIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{20,128}$`)

// ParseSpreadsheetRef extracts a spreadsheet ID from a bare ID or a
// docs.google.com/spreadsheets/d/{id} URL. Published-to-web (/d/e/...) links are rejected.
func ParseSpreadsheetRef(input string) (string, error) {
	value := strings.TrimSpace(input)
	if spreadsheetIDPattern.MatchString(value) {
		return value, nil
	}
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.EqualFold(u.Hostname(), "docs.google.com") {
		return "", ErrInvalidSpreadsheet
	}
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segments) == 0 || segments[0] != "spreadsheets" {
		return "", ErrInvalidSpreadsheet
	}
	for i := 1; i+1 < len(segments); i++ {
		if segments[i] == "d" {
			if id := segments[i+1]; spreadsheetIDPattern.MatchString(id) {
				return id, nil
			}
			return "", ErrInvalidSpreadsheet
		}
	}
	return "", ErrInvalidSpreadsheet
}

// ValidSpreadsheetID reports whether id has the shape of a spreadsheet ID.
func ValidSpreadsheetID(id string) bool { return spreadsheetIDPattern.MatchString(id) }

// Verdict is the outcome of checking access to a spreadsheet.
type Verdict string

const (
	VerdictOK                Verdict = "ok"
	VerdictNotFound          Verdict = "not_found"
	VerdictAccessDenied      Verdict = "access_denied"
	VerdictUnsupportedFormat Verdict = "unsupported_format"
	// VerdictExcelNeedsAccess: the file is an Office/Excel file and the grant lacks drive.file.
	VerdictExcelNeedsAccess Verdict = "excel_requires_access"
	// VerdictExcelNeedsPick: the grant has drive.file, but this file was not picked for the app.
	VerdictExcelNeedsPick    Verdict = "excel_requires_pick"
	VerdictMissingTab        Verdict = "missing_tab"
	VerdictEmptyHeader       Verdict = "empty_header"
	VerdictUnavailable       Verdict = "unavailable"
	VerdictNotConnected      Verdict = "not_connected"
	VerdictReconnectRequired Verdict = "reconnect_required"
)

// Verification describes a spreadsheet access check. Title is set only when Google returned metadata.
type Verification struct {
	SpreadsheetID string  `json:"spreadsheet_id"`
	Title         string  `json:"title,omitempty"`
	Result        Verdict `json:"result"`
}

// SheetCatalog lists the tabs available in the selected spreadsheet and the tabs used by sync.
type SheetCatalog struct {
	SpreadsheetID      string   `json:"spreadsheet_id"`
	Title              string   `json:"title,omitempty"`
	Sheets             []string `json:"sheets"`
	PrimarySheet       string   `json:"primary_sheet"`
	PurchaseOrderSheet string   `json:"purchase_order_sheet"`
	Result             Verdict  `json:"result"`
}

const (
	primaryTabSetting       = "sheets_primary_tab"
	purchaseOrderTabSetting = "sheets_purchase_order_tab"
)

func (c *Connection) sheetNamesFromSettings(settings map[string]string) (string, string) {
	primary, po := c.sheetNames()
	if value := strings.TrimSpace(settings[primaryTabSetting]); value != "" {
		primary = value
	}
	if value := strings.TrimSpace(settings[purchaseOrderTabSetting]); value != "" {
		po = value
	}
	return primary, po
}

func metadataCatalog(id string, metadata *sheets.Spreadsheet, primary, po string) SheetCatalog {
	catalog := SheetCatalog{SpreadsheetID: id, PrimarySheet: primary, PurchaseOrderSheet: po, Result: VerdictOK}
	if metadata.Properties != nil {
		catalog.Title = metadata.Properties.Title
	}
	for _, tab := range metadata.Sheets {
		if tab != nil && tab.Properties != nil && tab.Properties.Title != "" {
			catalog.Sheets = append(catalog.Sheets, tab.Properties.Title)
		}
	}
	return catalog
}

func (c *Connection) sheetNames() (string, string) {
	primary, po := c.cfg.SheetName, c.cfg.POSheetName
	if primary == "" {
		primary = "PESANAN"
	}
	if po == "" {
		po = "PERMINTAAN PEMBELIAN"
	}
	return primary, po
}

// isOfficeFile reports the Sheets API's refusal to read an Office file stored in Drive
// (400 FAILED_PRECONDITION "This operation is not supported for this document").
func isOfficeFile(err error) bool {
	var apiErr *googleapi.Error
	if !errors.As(err, &apiErr) || apiErr.Code != http.StatusBadRequest {
		return false
	}
	if strings.Contains(strings.ToLower(apiErr.Message), "not supported for this document") {
		return true
	}
	for _, item := range apiErr.Errors {
		if item.Reason == "failedPrecondition" {
			return true
		}
	}
	return false
}

func verdictFor(err error) Verdict {
	var tokenErr *oauth2.RetrieveError
	if errors.As(err, &tokenErr) && tokenErr.ErrorCode == "invalid_grant" {
		return VerdictReconnectRequired
	}
	var apiErr *googleapi.Error
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case http.StatusNotFound:
			return VerdictNotFound
		case http.StatusUnauthorized, http.StatusForbidden:
			return VerdictAccessDenied
		}
	}
	return VerdictUnavailable
}

const xlsxMimeType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// downloadWorkbook reads an .xlsx file through Drive. With drive.file, a file never picked for the
// app is reported by Drive as not found, which maps to VerdictExcelNeedsPick.
func (c *Connection) downloadWorkbook(ctx context.Context, drv *drive.Service, id string) (*parser.Workbook, string, Verdict) {
	meta, err := drv.Files.Get(id).Fields("id,name,mimeType,size").SupportsAllDrives(true).Context(ctx).Do()
	if err != nil {
		if v := verdictFor(err); v != VerdictNotFound {
			return nil, "", v
		}
		return nil, "", VerdictExcelNeedsPick
	}
	if meta.MimeType != xlsxMimeType {
		return nil, meta.Name, VerdictUnsupportedFormat
	}
	if meta.Size > parser.MaxWorkbookBytes {
		return nil, meta.Name, VerdictUnsupportedFormat
	}
	res, err := drv.Files.Get(id).SupportsAllDrives(true).Context(ctx).Download()
	if err != nil {
		return nil, meta.Name, verdictFor(err)
	}
	defer res.Body.Close()
	workbook, err := parser.OpenWorkbook(res.Body)
	if err != nil {
		return nil, meta.Name, VerdictUnsupportedFormat
	}
	return workbook, meta.Name, VerdictOK
}

func (c *Connection) verifyWorkbookWithNames(ctx context.Context, cl *clients, id, primary, po string) Verification {
	v := Verification{SpreadsheetID: id}
	if cl.drive == nil {
		v.Result = VerdictExcelNeedsAccess
		return v
	}
	workbook, name, verdict := c.downloadWorkbook(ctx, cl.drive, id)
	v.Title, v.Result = name, verdict
	if verdict != VerdictOK {
		return v
	}
	if primary == "" || !workbook.HasSheet(primary) {
		v.Result = VerdictMissingTab
		return v
	}
	for _, tab := range []string{primary, po} {
		if tab != "" && (tab == primary || workbook.HasSheet(tab)) && !workbook.HasHeader(tab) {
			v.Result = VerdictEmptyHeader
			return v
		}
	}
	return v
}

func (c *Connection) verifyWithNames(ctx context.Context, cl *clients, id, primary, po string) Verification {
	v := Verification{SpreadsheetID: id}
	svc := cl.sheets
	metadata, err := svc.Spreadsheets.Get(id).Fields("spreadsheetId,properties(title),sheets(properties(title))").Context(ctx).Do()
	if err != nil {
		if isOfficeFile(err) {
			return c.verifyWorkbookWithNames(ctx, cl, id, primary, po)
		}
		v.Result = verdictFor(err)
		return v
	}
	if metadata.Properties != nil {
		v.Title = metadata.Properties.Title
	}
	found := map[string]bool{}
	for _, tab := range metadata.Sheets {
		if tab != nil && tab.Properties != nil {
			found[tab.Properties.Title] = true
		}
	}
	if primary == "" || !found[primary] {
		v.Result = VerdictMissingTab
		return v
	}
	titles := []string{primary}
	if po != "" && po != primary && found[po] {
		titles = append(titles, po)
	}
	ranges := make([]string, 0, len(titles))
	for _, title := range titles {
		ranges = append(ranges, "'"+strings.ReplaceAll(title, "'", "''")+"'!1:1")
	}
	headers, err := svc.Spreadsheets.Values.BatchGet(id).Ranges(ranges...).Context(ctx).Do()
	if err != nil {
		v.Result = verdictFor(err)
		return v
	}
	if len(headers.ValueRanges) != len(ranges) {
		v.Result = VerdictUnavailable
		return v
	}
	for _, r := range headers.ValueRanges {
		valid := false
		if r != nil && len(r.Values) > 0 {
			for _, cell := range r.Values[0] {
				if cell != nil && strings.TrimSpace(fmt.Sprint(cell)) != "" {
					valid = true
					break
				}
			}
		}
		if !valid {
			v.Result = VerdictEmptyHeader
			return v
		}
	}
	v.Result = VerdictOK
	return v
}

// verifySpreadsheetAccess confirms the grant can open the spreadsheet without requiring
// deployment-default tab names. Tab and header validation happens when staff select tabs.
func (c *Connection) verifySpreadsheetAccess(ctx context.Context, cl *clients, id string) Verdict {
	metadata, err := cl.sheets.Spreadsheets.Get(id).Fields("spreadsheetId").Context(ctx).Do()
	if err == nil && metadata != nil && metadata.SpreadsheetId == id {
		return VerdictOK
	}
	if err != nil && isOfficeFile(err) {
		if cl.drive == nil {
			return VerdictExcelNeedsAccess
		}
		_, _, verdict := c.downloadWorkbook(ctx, cl.drive, id)
		return verdict
	}
	return verdictFor(err)
}

// verify checks that the configured tabs of spreadsheet id are readable and each has a header row.
func (c *Connection) verify(ctx context.Context, cl *clients, id string) Verification {
	primary, po := c.sheetNames()
	return c.verifyWithNames(ctx, cl, id, primary, po)
}

// DefaultSpreadsheetID is the deployment-configured spreadsheet.
func (c *Connection) DefaultSpreadsheetID() string { return c.cfg.SpreadsheetID }

// stored converts an effective spreadsheet ID into its app_settings value: the deployment default is stored as "".
func (c *Connection) stored(id string) string {
	if id == c.cfg.SpreadsheetID {
		return ""
	}
	return id
}

func (c *Connection) effective(stored string) string {
	if stored != "" {
		return stored
	}
	return c.cfg.SpreadsheetID
}

// SpreadsheetID returns the spreadsheet the worker syncs: the operator selection or the deployment default.
func (c *Connection) SpreadsheetID(ctx context.Context) (string, error) {
	stored, err := c.store.ReadSheetsSpreadsheetID(ctx)
	if err != nil {
		return "", err
	}
	return c.effective(stored), nil
}

// savedClients returns clients for the stored grant with the raw grant they were built from, or a
// verdict explaining why no usable grant exists.
func (c *Connection) savedClients(ctx context.Context) (*clients, string, Verdict, error) {
	raw, err := c.store.ReadSheetsOAuthGrant(ctx)
	if err != nil {
		return nil, "", "", err
	}
	if raw == "" {
		return nil, "", VerdictNotConnected, nil
	}
	cl, err := c.grantClients(raw)
	if errors.Is(err, errInvalidGrant) {
		return nil, raw, VerdictReconnectRequired, nil
	}
	if err != nil {
		return nil, raw, "", err
	}
	return cl, raw, "", nil
}

// FileAccess reports whether the saved grant includes drive.file.
func (c *Connection) FileAccess(ctx context.Context) (bool, error) {
	raw, err := c.store.ReadSheetsOAuthGrant(ctx)
	if err != nil || raw == "" {
		return false, err
	}
	g, err := c.decodeGrant(raw)
	return err == nil && g.fileAccess(), nil
}

// ErrNoFileAccess reports that the saved grant cannot open Google's file picker.
var ErrNoFileAccess = errors.New("Google Drive file access is not granted")

// PickerSession carries what Google's file picker needs in the browser: a short-lived access
// token (never the refresh token), the Cloud project number, and an optional browser API key.
type PickerSession struct {
	AccessToken  string    `json:"access_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	AppID        string    `json:"app_id"`
	DeveloperKey string    `json:"developer_key,omitempty"`
}

// AvailableSheets returns the tabs visible in the currently selected spreadsheet using the saved grant.
// It never changes the selected spreadsheet or tab names.
func (c *Connection) AvailableSheets(ctx context.Context) (SheetCatalog, error) {
	settings, err := c.store.GetAppSettings(ctx, []string{spreadsheetKey, primaryTabSetting, purchaseOrderTabSetting})
	if err != nil {
		return SheetCatalog{}, err
	}
	id := c.effective(settings[spreadsheetKey])
	primary, po := c.sheetNamesFromSettings(settings)
	catalog := SheetCatalog{SpreadsheetID: id, PrimarySheet: primary, PurchaseOrderSheet: po, Sheets: []string{}, Result: VerdictOK}
	cl, _, verdict, err := c.savedClients(ctx)
	if err != nil {
		return catalog, err
	}
	if verdict != "" {
		catalog.Result = verdict
		return catalog, nil
	}
	metadata, err := cl.sheets.Spreadsheets.Get(id).Fields("spreadsheetId,properties(title),sheets(properties(title))").Context(ctx).Do()
	if err != nil {
		if isOfficeFile(err) {
			catalog.Result = VerdictUnsupportedFormat
			return catalog, nil
		}
		catalog.Result = verdictFor(err)
		return catalog, nil
	}
	catalog = metadataCatalog(id, metadata, primary, po)
	return catalog, nil
}

// SetSheetNames verifies both selected tabs with the saved grant and saves them without OAuth.
func (c *Connection) SetSheetNames(ctx context.Context, op Operator, primary, po string) (SheetCatalog, error) {
	primary, po = strings.TrimSpace(primary), strings.TrimSpace(po)
	if primary == "" {
		return SheetCatalog{}, ErrInvalidSheetSelection
	}
	settings, err := c.store.GetAppSettings(ctx, []string{spreadsheetKey, primaryTabSetting, purchaseOrderTabSetting})
	if err != nil {
		return SheetCatalog{}, err
	}
	id := c.effective(settings[spreadsheetKey])
	cl, raw, verdict, err := c.savedClients(ctx)
	if err != nil {
		return SheetCatalog{}, err
	}
	if verdict != "" {
		return SheetCatalog{SpreadsheetID: id, PrimarySheet: primary, PurchaseOrderSheet: po, Result: verdict}, nil
	}
	v := c.verifyWithNames(ctx, cl, id, primary, po)
	catalog, catalogErr := c.AvailableSheets(ctx)
	if catalogErr != nil {
		return SheetCatalog{}, catalogErr
	}
	if v.Result != VerdictOK {
		catalog.Result = v.Result
		return catalog, nil
	}
	if po != "" && po != primary {
		found := false
		for _, sheet := range catalog.Sheets {
			if sheet == po {
				found = true
				break
			}
		}
		if !found {
			catalog.Result = VerdictMissingTab
			return catalog, nil
		}
	}
	err = c.store.EditSheetsOAuthRecords(ctx, op.Access, op.ExpiresAt, true, func(r storage.SheetsOAuthRecords) (storage.SheetsOAuthRecords, error) {
		if r.Grant != raw || c.effective(r.Spreadsheet) != id {
			return r, errGrantChanged
		}
		r.PrimaryTab, r.PurchaseOrderTab = primary, po
		return r, nil
	})
	if errors.Is(err, errGrantChanged) {
		catalog.Result = VerdictUnavailable
		return catalog, nil
	}
	if err != nil {
		return SheetCatalog{}, err
	}
	catalog.PrimarySheet, catalog.PurchaseOrderSheet, catalog.Result = primary, po, VerdictOK
	return catalog, nil
}

// PickerSession issues a picker session from the saved grant. The caller must reauthorize the operator.
func (c *Connection) PickerSession(ctx context.Context) (PickerSession, error) {
	cl, _, verdict, err := c.savedClients(ctx)
	if err != nil {
		return PickerSession{}, err
	}
	if verdict != "" || cl.drive == nil {
		return PickerSession{}, ErrNoFileAccess
	}
	token, err := cl.source.Token()
	if err != nil || token.AccessToken == "" {
		return PickerSession{}, ErrNoFileAccess
	}
	return PickerSession{AccessToken: token.AccessToken, ExpiresAt: token.Expiry, AppID: c.AppID(), DeveloperKey: c.cfg.PickerAPIKey}, nil
}

// AppID is the Cloud project number, the numeric prefix of a Google OAuth client ID.
func (c *Connection) AppID() string {
	prefix, _, _ := strings.Cut(c.cfg.OAuth.ClientID, "-")
	for _, r := range prefix {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return prefix
}

// Check verifies access to a spreadsheet with the saved grant without changing any settings.
func (c *Connection) Check(ctx context.Context, input string) (Verification, error) {
	id, err := ParseSpreadsheetRef(input)
	if err != nil {
		return Verification{}, err
	}
	cl, _, verdict, err := c.savedClients(ctx)
	if err != nil || verdict != "" {
		return Verification{SpreadsheetID: id, Result: verdict}, err
	}
	return c.verify(ctx, cl, id), nil
}

var errGrantChanged = errors.New("grant changed during verification")

// SetSpreadsheet verifies access to a spreadsheet with the saved grant and, only when it is usable,
// saves it as the sync source. The write reauthorizes the operator, including sync:trigger.
func (c *Connection) SetSpreadsheet(ctx context.Context, op Operator, input string) (Verification, error) {
	id, err := ParseSpreadsheetRef(input)
	if err != nil {
		return Verification{}, err
	}
	cl, raw, verdict, err := c.savedClients(ctx)
	if err != nil || verdict != "" {
		return Verification{SpreadsheetID: id, Result: verdict}, err
	}
	v := c.verify(ctx, cl, id)
	if v.Result != VerdictOK {
		return v, nil
	}
	err = c.store.EditSheetsOAuthRecords(ctx, op.Access, op.ExpiresAt, true, func(r storage.SheetsOAuthRecords) (storage.SheetsOAuthRecords, error) {
		if r.Grant != raw {
			return r, errGrantChanged
		}
		r.Spreadsheet = c.stored(id)
		r.PrimaryTab, r.PurchaseOrderTab = "", ""
		return r, nil
	})
	if errors.Is(err, errGrantChanged) {
		v.Result = VerdictUnavailable
		return v, nil
	}
	if err != nil {
		return Verification{}, err
	}
	return v, nil
}
