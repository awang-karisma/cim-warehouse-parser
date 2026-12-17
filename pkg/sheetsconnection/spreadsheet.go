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
)

// ErrInvalidSpreadsheet reports input that is neither a spreadsheet ID nor a Google Sheets URL.
var ErrInvalidSpreadsheet = errors.New("invalid spreadsheet URL or ID")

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

func (c *Connection) verifyWorkbook(ctx context.Context, cl *clients, id string) Verification {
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
	primary, po := c.sheetNames()
	if !workbook.HasSheet(primary) {
		v.Result = VerdictMissingTab
		return v
	}
	for _, tab := range []string{primary, po} {
		if (tab == primary || workbook.HasSheet(tab)) && !workbook.HasHeader(tab) {
			v.Result = VerdictEmptyHeader
			return v
		}
	}
	return v
}

// verify checks that the configured tabs of spreadsheet id are readable and each has a header row.
// Excel workbooks in Drive are checked through the Drive API when the grant allows it.
func (c *Connection) verify(ctx context.Context, cl *clients, id string) Verification {
	v := Verification{SpreadsheetID: id}
	svc := cl.sheets
	metadata, err := svc.Spreadsheets.Get(id).Fields("spreadsheetId,properties(title),sheets(properties(title))").Context(ctx).Do()
	if err != nil {
		if isOfficeFile(err) {
			return c.verifyWorkbook(ctx, cl, id)
		}
		v.Result = verdictFor(err)
		return v
	}
	if metadata.Properties != nil {
		v.Title = metadata.Properties.Title
	}
	primary, po := c.sheetNames()
	found := map[string]bool{}
	for _, s := range metadata.Sheets {
		if s != nil && s.Properties != nil {
			found[s.Properties.Title] = true
		}
	}
	if !found[primary] {
		v.Result = VerdictMissingTab
		return v
	}
	titles := []string{primary}
	if po != primary && found[po] {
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
