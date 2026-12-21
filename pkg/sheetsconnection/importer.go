package sheetsconnection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/awang-karisma/warehouse-parser/pkg/storage"
)

const importerMappingKey = "sheets_import_mapping"

type ImportMapping struct {
	HeaderRow int               `json:"header_row"`
	Columns   map[string]string `json:"columns"`
}

type ImportPreview struct {
	HeaderRow int        `json:"header_row"`
	Columns   []string   `json:"columns"`
	Rows      [][]string `json:"rows"`
	TotalRows int        `json:"total_rows"`
}

var ErrInvalidImportMapping = errors.New("invalid spreadsheet import mapping")

func (c *Connection) ImportMapping(ctx context.Context) (ImportMapping, error) {
	values, err := c.store.GetAppSettings(ctx, []string{importerMappingKey})
	if err != nil {
		return ImportMapping{}, err
	}
	var mapping ImportMapping
	if values[importerMappingKey] == "" {
		return mapping, nil
	}
	if err := json.Unmarshal([]byte(values[importerMappingKey]), &mapping); err != nil {
		return ImportMapping{}, fmt.Errorf("decode importer mapping: %w", err)
	}
	return mapping, nil
}

func (c *Connection) SaveImportMapping(ctx context.Context, op Operator, mapping ImportMapping) error {
	if mapping.HeaderRow < 1 || len(mapping.Columns) == 0 {
		return ErrInvalidImportMapping
	}
	for field, column := range mapping.Columns {
		if strings.TrimSpace(field) == "" || strings.TrimSpace(column) == "" {
			return ErrInvalidImportMapping
		}
	}
	encoded, err := json.Marshal(mapping)
	if err != nil {
		return err
	}
	return c.store.EditSheetsOAuthRecords(ctx, op.Access, op.ExpiresAt, true, func(r storage.SheetsOAuthRecords) (storage.SheetsOAuthRecords, error) {
		if r.Grant == "" {
			return r, errors.New("Google Sheets is not connected")
		}
		r.ImportMapping = string(encoded)
		return r, nil
	})
}
