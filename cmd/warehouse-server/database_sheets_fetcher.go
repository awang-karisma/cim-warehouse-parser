package main

import (
	"context"
	"errors"

	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/storage"
	"github.com/awang-karisma/warehouse-parser/pkg/worker"
	"google.golang.org/api/sheets/v4"
)

type databaseSheetsFetcher struct {
	store *storage.Storage
	svc   *sheets.Service
}

func (f *databaseSheetsFetcher) resolve(ctx context.Context) (*worker.SheetsFetcher, error) {
	settings, err := f.store.ReadSheetsSourceSettings(ctx)
	if err != nil {
		return nil, errors.New("spreadsheet source configuration could not be read")
	}
	if settings.SpreadsheetID == "" || settings.PrimarySheet == "" {
		return nil, errors.New("spreadsheet source is not configured; select a spreadsheet and order tab in Settings")
	}
	return worker.NewSheetsFetcher(f.svc, settings.SpreadsheetID, settings.PrimarySheet).
		WithPOSheetName(settings.PurchaseOrderSheet), nil
}

func (f *databaseSheetsFetcher) Fetch(ctx context.Context, aliases map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error) {
	fetcher, err := f.resolve(ctx)
	if err != nil {
		return nil, nil, err
	}
	return fetcher.Fetch(ctx, aliases)
}

func (f *databaseSheetsFetcher) FetchPurchaseOrders(ctx context.Context, aliases map[string]string) ([]model.PurchaseOrderItem, error) {
	fetcher, err := f.resolve(ctx)
	if err != nil {
		return nil, err
	}
	return fetcher.FetchPurchaseOrders(ctx, aliases)
}
