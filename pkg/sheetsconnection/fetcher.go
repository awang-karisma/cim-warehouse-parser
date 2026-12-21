package sheetsconnection

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/parser"
	"github.com/awang-karisma/warehouse-parser/pkg/worker"
	"golang.org/x/oauth2"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	"google.golang.org/api/sheets/v4"
)

func safeFetchError(err error) error {
	if err == nil {
		return nil
	}
	var tokenErr *oauth2.RetrieveError
	if errors.As(err, &tokenErr) && tokenErr.ErrorCode == "invalid_grant" {
		return errors.New("Google Sheets authorization is invalid; reconnect it in Settings")
	}
	var apiErr *googleapi.Error
	if errors.As(err, &apiErr) && (apiErr.Code == http.StatusUnauthorized || apiErr.Code == http.StatusForbidden) {
		return errors.New("Google Sheets access was denied; check spreadsheet sharing or reconnect in Settings")
	}
	return errors.New("Google Sheets fetch failed")
}

type safeFetcher struct{ fetcher *worker.SheetsFetcher }

func (f *safeFetcher) Fetch(ctx context.Context, aliases map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error) {
	items, orders, err := f.fetcher.Fetch(ctx, aliases)
	return items, orders, safeFetchError(err)
}
func (f *safeFetcher) FetchPurchaseOrders(ctx context.Context, aliases map[string]string) ([]model.PurchaseOrderItem, error) {
	items, err := f.fetcher.FetchPurchaseOrders(ctx, aliases)
	return items, safeFetchError(err)
}

type mappedFetcher struct {
	svc      *sheets.Service
	id, tab  string
	mapping  ImportMapping
	fallback *safeFetcher
}

func (f *mappedFetcher) Fetch(ctx context.Context, aliases map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error) {
	return parser.ParseMappedSheet(ctx, f.svc, f.id, f.tab, f.mapping.HeaderRow, f.mapping.Columns, aliases)
}
func (f *mappedFetcher) FetchPurchaseOrders(ctx context.Context, aliases map[string]string) ([]model.PurchaseOrderItem, error) {
	return f.fallback.FetchPurchaseOrders(ctx, aliases)
}

// clients are the Google API services for one grant. drive is nil unless the grant includes drive.file.
type clients struct {
	sheets *sheets.Service
	drive  *drive.Service
	source oauth2.TokenSource
}

var errInvalidGrant = errors.New("invalid grant")

func (c *Connection) newClients(source oauth2.TokenSource, fileAccess bool) (*clients, error) {
	client := &http.Client{Timeout: 60 * time.Second, Transport: &oauth2.Transport{Source: source, Base: http.DefaultTransport}}
	opts := append([]option.ClientOption{option.WithHTTPClient(client)}, c.options...)
	svc, err := sheets.NewService(c.ctx, opts...)
	if err != nil {
		return nil, err
	}
	cl := &clients{sheets: svc, source: source}
	if fileAccess {
		if cl.drive, err = drive.NewService(c.ctx, opts...); err != nil {
			return nil, err
		}
	}
	return cl, nil
}

// grantClients returns the cached clients for the raw sealed grant, building them when the grant changed.
func (c *Connection) grantClients(raw string) (*clients, error) {
	g, err := c.decodeGrant(raw)
	if err != nil {
		return nil, errInvalidGrant
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cached == nil || c.cachedGrant != raw {
		cl, err := c.newClients(c.cfg.OAuth.TokenSource(c.ctx, &oauth2.Token{RefreshToken: g.RefreshToken}), g.fileAccess())
		if err != nil {
			return nil, err
		}
		c.cached, c.cachedGrant = cl, raw
	}
	return c.cached, nil
}

// Fetcher resolves one source per sync run from the saved grant and the selected spreadsheet, read
// together. A native Google Sheet is read through the Sheets API; an Excel workbook stored in Drive
// is downloaded once and serves both the order and the purchase-order fetch.
func (c *Connection) Fetcher(ctx context.Context) (worker.Fetcher, error) {
	settings, err := c.store.GetAppSettings(ctx, []string{grantKey, spreadsheetKey, primaryTabSetting, purchaseOrderTabSetting, importerMappingKey})
	if err != nil {
		return nil, errors.New("Google Sheets fetch failed")
	}
	raw := settings[grantKey]
	if raw == "" {
		return nil, errors.New("Google Sheets is not connected; connect it in Settings")
	}
	cl, err := c.grantClients(raw)
	if errors.Is(err, errInvalidGrant) {
		return nil, errors.New("Google Sheets authorization is invalid; reconnect it in Settings")
	}
	if err != nil {
		return nil, errors.New("Google Sheets fetch failed")
	}
	id := c.effective(settings[spreadsheetKey])
	if id == "" {
		return nil, errors.New("spreadsheet source is not configured; select a spreadsheet in Settings")
	}
	primary, po := c.sheetNamesFromSettings(settings)
	if strings.TrimSpace(primary) == "" {
		return nil, errors.New("Google Sheets tab selection is incomplete; choose a tab in Settings")
	}
	if _, err = cl.sheets.Spreadsheets.Get(id).Fields("spreadsheetId").Context(ctx).Do(); err != nil {
		if !isOfficeFile(err) {
			return nil, safeFetchError(err)
		}
		if cl.drive == nil {
			return nil, errors.New("The selected spreadsheet is an Excel file; grant file access in Settings")
		}
		workbook, _, verdict := c.downloadWorkbook(ctx, cl.drive, id)
		switch verdict {
		case VerdictOK:
			return worker.NewWorkbookFetcher(workbook, primary, po), nil
		case VerdictExcelNeedsPick:
			return nil, errors.New("The Excel file is not shared with this app; select it again in Settings")
		case VerdictReconnectRequired:
			return nil, errors.New("Google Sheets authorization is invalid; reconnect it in Settings")
		default:
			return nil, errors.New("Excel file download failed")
		}
	}
	base := &safeFetcher{fetcher: worker.NewSheetsFetcher(cl.sheets, id, primary).WithPOSheetName(po)}
	if rawMapping := settings[importerMappingKey]; rawMapping != "" {
		var mapping ImportMapping
		if json.Unmarshal([]byte(rawMapping), &mapping) == nil && len(mapping.Columns) > 0 {
			return &mappedFetcher{svc: cl.sheets, id: id, tab: primary, mapping: mapping, fallback: base}, nil
		}
	}
	return base, nil
}
