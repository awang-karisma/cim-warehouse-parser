package parser

import (
	"context"
	"fmt"
	"strings"

	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/normalizer"
	"google.golang.org/api/sheets/v4"
)

// ParseMappedSheet reads a sheet using a persisted header row and semantic column map.
func ParseMappedSheet(ctx context.Context, svc *sheets.Service, id, tab string, headerRow int, columns map[string]string, aliases map[string]model.CustomerAlias) ([]model.NormalizedItem, []model.Order, error) {
	if headerRow < 1 || id == "" || tab == "" {
		return nil, nil, fmt.Errorf("invalid mapped sheet configuration")
	}
	values, err := svc.Spreadsheets.Values.Get(id, fmt.Sprintf("'%s'!%d:%d", strings.ReplaceAll(tab, "'", "''"), headerRow, headerRow+10000)).ValueRenderOption("FORMATTED_VALUE").Context(ctx).Do()
	if err != nil {
		return nil, nil, err
	}
	if len(values.Values) == 0 {
		return nil, nil, fmt.Errorf("mapped sheet has no header row")
	}
	headers := map[string]int{}
	for i, v := range values.Values[0] {
		headers[strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))] = i
	}
	col := func(field string) int { return headers[strings.ToLower(strings.TrimSpace(columns[field]))] }
	rows := make([]model.RawOrderRow, 0, len(values.Values)-1)
	for i, raw := range values.Values[1:] {
		get := func(field string) string {
			n := col(field)
			if n < 0 || n >= len(raw) {
				return ""
			}
			return fmt.Sprint(raw[n])
		}
		rows = append(rows, model.RawOrderRow{RowIndex: headerRow + i + 1, Tanggal: get("Tanggal"), Customer: get("Customer"), Area: get("Area"), NamaBarang: get("Nama Barang"), Jumlah: get("Jumlah"), Satuan: get("Satuan"), TanggalPengiriman: get("Tanggal Pengiriman"), LeadTimePengiriman: get("Lead Time Pengiriman"), JumlahTerkirim: get("Jumlah Terkirim"), BelumTerkirim: get("Belum Terkirim"), StatusOrder: get("Status Order"), StatusBarang: get("Status Barang"), Keterangan: get("Keterangan"), Catatan: get("Catatan")})
	}
	items := normalizer.NormalizeRows(rows)
	items = applyCustomerAliases(items, aliases)
	return items, normalizer.GroupOrders(items), nil
}
