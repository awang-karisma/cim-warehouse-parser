package parser

import (
	"bytes"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func TestWorkbookDatesAndMapping(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	_ = f.SetSheetName("Sheet1", "PESANAN")
	header := []any{"Tanggal", "Customer", "Nama Barang", "Jumlah", "Unmapped"}
	_ = f.SetSheetRow("PESANAN", "A1", &header)
	_ = f.SetCellValue("PESANAN", "A2", time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	builtinShortDate, _ := f.NewStyle(&excelize.Style{NumFmt: 14})
	_ = f.SetCellStyle("PESANAN", "A2", "A2", builtinShortDate)
	row := []any{"RS Satu", "Widget", 3}
	_ = f.SetSheetRow("PESANAN", "B2", &row)
	// Row 3 is blank; row 4 still maps to sheet row 4.
	row = []any{"RS Dua", "Gadget", 1}
	_ = f.SetSheetRow("PESANAN", "B4", &row)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	wb, err := OpenWorkbook(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if !wb.HasSheet("PESANAN") || !wb.HasHeader("PESANAN") || wb.HasSheet("OTHER") {
		t.Fatal("sheet detection")
	}
	items, _, err := ParseWorkbookOrders(wb, "PESANAN", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Customer != "RS Satu" || items[0].Jumlah != "3" || items[1].RowIndex != 4 {
		t.Fatalf("items: %+v", items)
	}
	if got := items[0].Tanggal.Format("2006-01-02"); got != "2026-01-02" {
		t.Fatalf("date: %s (raw %q)", got, wb.sheets["PESANAN"][1][0])
	}
	if _, _, err := ParseWorkbookOrders(wb, "MISSING", nil); err == nil {
		t.Fatal("missing tab accepted")
	}
}
