package storage

import "context"

// SheetsSourceSettings is the operator-selected spreadsheet source used by all
// Google Sheets fetchers. Empty values mean the source is not configured yet.
type SheetsSourceSettings struct {
	SpreadsheetID      string
	PrimarySheet       string
	PurchaseOrderSheet string
}

// ReadSheetsSourceSettings reads the complete source selection from app_settings.
func (s *Storage) ReadSheetsSourceSettings(ctx context.Context) (SheetsSourceSettings, error) {
	values, err := s.GetAppSettings(ctx, []string{sheetsSpreadsheetKey, sheetsPrimaryTabKey, sheetsPurchaseOrderTabKey})
	if err != nil {
		return SheetsSourceSettings{}, err
	}
	return SheetsSourceSettings{
		SpreadsheetID:      values[sheetsSpreadsheetKey],
		PrimarySheet:       values[sheetsPrimaryTabKey],
		PurchaseOrderSheet: values[sheetsPurchaseOrderTabKey],
	}, nil
}
