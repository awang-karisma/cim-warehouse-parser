package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/model"
)

const sheetsOAuthGrantKey = "sheets_oauth_grant"
const sheetsOAuthAttemptKey = "sheets_oauth_attempt"
const sheetsSpreadsheetKey = "sheets_spreadsheet_id"
const sheetsPrimaryTabKey = "sheets_primary_tab"
const sheetsPurchaseOrderTabKey = "sheets_purchase_order_tab"
const sheetsImportMappingKey = "sheets_import_mapping"

// SheetsOAuthRecords holds the shared Sheets connection settings.
type SheetsOAuthRecords struct {
	Grant, Attempt, Spreadsheet, PrimaryTab, PurchaseOrderTab, ImportMapping string
}

func (s *Storage) ReadSheetsOAuthGrant(ctx context.Context) (string, error) {
	return s.GetAppSetting(ctx, sheetsOAuthGrantKey)
}

// ReadSheetsSpreadsheetID returns the operator-selected spreadsheet ID, or "" for the deployment default.
func (s *Storage) ReadSheetsSpreadsheetID(ctx context.Context) (string, error) {
	return s.GetAppSetting(ctx, sheetsSpreadsheetKey)
}

func (s *Storage) EditSheetsOAuthRecords(ctx context.Context, access AccessContext, expiresAt time.Time, requireTrigger bool, edit func(SheetsOAuthRecords) (SheetsOAuthRecords, error)) error {
	if access.AuthDisabled || !time.Now().Before(expiresAt) {
		return ErrUnauthenticated
	}
	tx, err := s.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	actor, err := resolvePrincipal(ctx, tx, access)
	if err != nil {
		return err
	}
	if actor == nil || !time.Now().Before(expiresAt) {
		return ErrUnauthenticated
	}
	if !actor.Can(model.PermSheetsConnectionConfigure) || (requireTrigger && !actor.Can(model.PermSyncTrigger)) {
		return ErrForbidden
	}
	var current SheetsOAuthRecords
	for _, item := range []struct {
		key    string
		target *string
	}{
		{sheetsOAuthGrantKey, &current.Grant},
		{sheetsOAuthAttemptKey, &current.Attempt},
		{sheetsSpreadsheetKey, &current.Spreadsheet},
		{sheetsPrimaryTabKey, &current.PrimaryTab},
		{sheetsImportMappingKey, &current.ImportMapping},
	} {
		err = tx.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, item.key).Scan(item.target)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	next, err := edit(current)
	if err != nil {
		return err
	}
	for _, item := range []struct{ key, old, value string }{
		{sheetsOAuthGrantKey, current.Grant, next.Grant},
		{sheetsOAuthAttemptKey, current.Attempt, next.Attempt},
		{sheetsImportMappingKey, current.ImportMapping, next.ImportMapping},
		{sheetsSpreadsheetKey, current.Spreadsheet, next.Spreadsheet},
		{sheetsPrimaryTabKey, current.PrimaryTab, next.PrimaryTab},
		{sheetsPurchaseOrderTabKey, current.PurchaseOrderTab, next.PurchaseOrderTab},
	} {
		if item.old == item.value {
			continue
		}
		if item.value == "" {
			_, err = tx.ExecContext(ctx, `DELETE FROM app_settings WHERE key = ?`, item.key)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, item.key, item.value, time.Now().UTC())
		}
		if err != nil {
			return err
		}
	}
	if !time.Now().Before(expiresAt) {
		return ErrUnauthenticated
	}
	return tx.Commit()
}
