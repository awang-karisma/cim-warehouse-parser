package sheetsconnection

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

func (c *Connection) PreviewImport(ctx context.Context, mapping ImportMapping) (ImportPreview, error) {
	if mapping.HeaderRow < 1 {
		return ImportPreview{}, ErrInvalidImportMapping
	}
	settings, err := c.store.GetAppSettings(ctx, []string{grantKey, spreadsheetKey, primaryTabSetting})
	if err != nil {
		return ImportPreview{}, err
	}
	if settings[grantKey] == "" || settings[spreadsheetKey] == "" {
		return ImportPreview{}, fmt.Errorf("spreadsheet source is not configured")
	}
	cl, err := c.grantClients(settings[grantKey])
	if err != nil {
		return ImportPreview{}, err
	}
	rangeName := fmt.Sprintf("'%s'!%d:%d", strings.ReplaceAll(settings[primaryTabSetting], "'", "''"), mapping.HeaderRow, mapping.HeaderRow+6)
	values, err := cl.sheets.Spreadsheets.Values.Get(settings[spreadsheetKey], rangeName).ValueRenderOption("FORMATTED_VALUE").Context(ctx).Do()
	if err != nil {
		return ImportPreview{}, err
	}
	if len(values.Values) == 0 {
		return ImportPreview{}, fmt.Errorf("selected tab has no data")
	}
	headers := make([]string, len(values.Values[0]))
	for i, value := range values.Values[0] {
		headers[i] = fmt.Sprint(value)
	}
	result := ImportPreview{HeaderRow: mapping.HeaderRow, Columns: headers, TotalRows: len(values.Values) - 1}
	for _, row := range values.Values[1:] {
		cells := make([]string, len(headers))
		for i := range headers {
			if i < len(row) {
				cells[i] = fmt.Sprint(row[i])
			}
		}
		result.Rows = append(result.Rows, cells)
	}
	_ = strconv.Itoa(mapping.HeaderRow)
	return result, nil
}
