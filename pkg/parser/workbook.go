package parser

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/normalizer"
	"github.com/xuri/excelize/v2"
)

// MaxWorkbookBytes caps downloaded Excel workbooks and their uncompressed contents.
const MaxWorkbookBytes = 64 << 20

// Workbook holds the formatted cell values of an Excel (.xlsx) workbook, keyed by tab name.
type Workbook struct{ sheets map[string][][]string }

// OpenWorkbook reads an .xlsx workbook. Cells are read as displayed (number formats applied),
// matching the Sheets API's formatted values; Excel's locale-dependent short date renders as dd/mm/yyyy.
func OpenWorkbook(r io.Reader) (*Workbook, error) {
	short := "dd/mm/yyyy"
	f, err := excelize.OpenReader(io.LimitReader(r, MaxWorkbookBytes+1), excelize.Options{
		ShortDatePattern:  short,
		UnzipSizeLimit:    4 * MaxWorkbookBytes,
		UnzipXMLSizeLimit: 4 * MaxWorkbookBytes,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to open workbook: %w", err)
	}
	defer f.Close()
	wb := &Workbook{sheets: map[string][][]string{}}
	for _, name := range f.GetSheetList() {
		rows, err := f.GetRows(name)
		if err != nil {
			return nil, fmt.Errorf("failed to read workbook tab %q: %w", name, err)
		}
		wb.sheets[name] = rows
	}
	return wb, nil
}

// HasSheet reports whether the workbook contains the named tab.
func (w *Workbook) HasSheet(name string) bool { _, ok := w.sheets[name]; return ok }

// HasHeader reports whether the named tab has a non-blank first row.
func (w *Workbook) HasHeader(name string) bool {
	rows := w.sheets[name]
	if len(rows) == 0 {
		return false
	}
	for _, cell := range rows[0] {
		if strings.TrimSpace(cell) != "" {
			return true
		}
	}
	return false
}

// ErrWorkbookSheetMissing reports a configured tab that the workbook lacks.
var ErrWorkbookSheetMissing = errors.New("workbook tab not found")

// mapRows maps a header row plus data rows onto T's string fields by `gsheets` tag, mirroring
// the google-sheets-parser rules: exact caption match, headers end at the first blank caption,
// missing columns are skipped, and every data row yields one value so row numbers stay aligned.
func mapRows[T any](rows [][]string) []T {
	if len(rows) == 0 {
		return nil
	}
	columns := map[string]int{}
	for i, caption := range rows[0] {
		if caption == "" {
			break
		}
		columns[caption] = i // a repeated caption maps to its last column, as in google-sheets-parser
	}
	t := reflect.TypeFor[T]()
	type field struct{ index, column int }
	var fields []field
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("gsheets")
		if tag == "" || tag == "-" || f.Type.Kind() != reflect.String {
			continue
		}
		if col, ok := columns[tag]; ok {
			fields = append(fields, field{i, col})
		}
	}
	out := make([]T, 0, len(rows)-1)
	for _, row := range rows[1:] {
		var item T
		v := reflect.ValueOf(&item).Elem()
		for _, f := range fields {
			if f.column < len(row) {
				v.Field(f.index).SetString(row[f.column])
			}
		}
		out = append(out, item)
	}
	return out
}

// ParseWorkbookOrders normalizes the named order tab of a workbook, applies aliases, and groups orders.
func ParseWorkbookOrders(w *Workbook, sheetName string, aliases map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error) {
	if sheetName == "" {
		sheetName = "PESANAN"
	}
	rows, ok := w.sheets[sheetName]
	if !ok {
		return nil, nil, fmt.Errorf("%w: %q", ErrWorkbookSheetMissing, sheetName)
	}
	items := normalizer.NormalizeRows(mapRows[model.RawOrderRow](rows))
	items = applyCustomerAliases(items, aliases)
	return items, normalizer.GroupOrders(items), nil
}

// ParseWorkbookPurchaseOrders normalizes the named purchase order tab of a workbook.
func ParseWorkbookPurchaseOrders(w *Workbook, sheetName string, aliases map[string]string) ([]model.PurchaseOrderItem, error) {
	if sheetName == "" {
		sheetName = "PERMINTAAN PEMBELIAN"
	}
	rows, ok := w.sheets[sheetName]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrWorkbookSheetMissing, sheetName)
	}
	return normalizer.NormalizePurchaseOrderRows(mapRows[model.RawPurchaseOrderRow](rows), aliases), nil
}
