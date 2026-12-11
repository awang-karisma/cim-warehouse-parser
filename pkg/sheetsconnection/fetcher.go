package sheetsconnection

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/worker"
	"golang.org/x/oauth2"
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
func (c *Connection) Fetcher(ctx context.Context) (worker.Fetcher, error) {
	raw, err := c.store.ReadSheetsOAuthGrant(ctx)
	if err != nil {
		return nil, errors.New("Google Sheets fetch failed")
	}
	if raw == "" {
		return nil, errors.New("Google Sheets is not connected; connect it in Settings")
	}
	g, err := c.decodeGrant(raw)
	if err != nil {
		return nil, errors.New("Google Sheets authorization is invalid; reconnect it in Settings")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cachedService == nil || c.cachedGrant != raw {
		source := c.cfg.OAuth.TokenSource(c.ctx, &oauth2.Token{RefreshToken: g.RefreshToken})
		client := &http.Client{Timeout: 15 * time.Second, Transport: &oauth2.Transport{Source: source, Base: http.DefaultTransport}}
		opts := append([]option.ClientOption{option.WithHTTPClient(client)}, c.options...)
		svc, err := sheets.NewService(c.ctx, opts...)
		if err != nil {
			return nil, errors.New("Google Sheets fetch failed")
		}
		c.cachedService, c.cachedGrant = svc, raw
	}
	return &safeFetcher{fetcher: worker.NewSheetsFetcher(c.cachedService, c.cfg.SpreadsheetID, c.cfg.SheetName).WithPOSheetName(c.cfg.POSheetName)}, nil
}
