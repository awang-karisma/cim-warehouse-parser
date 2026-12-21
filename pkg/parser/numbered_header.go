package parser

import (
	"context"

	"github.com/awang-karisma/warehouse-parser/pkg/model"
	gsheets "github.com/esome/google-sheets-parser"
	"google.golang.org/api/sheets/v4"
)

type numberedOrderRow struct {
	Tanggal            string `gsheets:"Tanggal"`
	Customer           string `gsheets:"Customer"`
	Area               string `gsheets:"Area"`
	NamaBarang         string `gsheets:"1"`
	Jumlah             string `gsheets:"Jumlah"`
	Satuan             string `gsheets:"Satuan"`
	TanggalPengiriman  string `gsheets:"Tanggal Pengiriman"`
	LeadTimePengiriman string `gsheets:"Lead Time Pengiriman"`
	JumlahTerkirim     string `gsheets:"Jumlah Terkirim"`
	BelumTerkirim      string `gsheets:"Belum Terkirim"`
	StatusOrder        string `gsheets:"Status Order"`
	StatusBarang       string `gsheets:"Status Barang"`
	Keterangan         string `gsheets:"Keterangan"`
	Catatan            string `gsheets:"Catatan"`
}

func parseNumberedRows(ctx context.Context, svc *sheets.Service, id, tab string) ([]model.RawOrderRow, error) {
	cfg := gsheets.MakeConfig(svc, id, gsheets.WithContext(ctx), gsheets.WithSheetName(tab), gsheets.WithAllowSkipColumns(true), gsheets.WithAllowSkipFields(true))
	rows, err := gsheets.ParseSheetIntoStructSlice[numberedOrderRow](cfg)
	if err != nil {
		return nil, err
	}
	out := make([]model.RawOrderRow, len(rows))
	for i, r := range rows {
		out[i] = model.RawOrderRow{RowIndex: i + 2, Tanggal: r.Tanggal, Customer: r.Customer, Area: r.Area, NamaBarang: r.NamaBarang, Jumlah: r.Jumlah, Satuan: r.Satuan, TanggalPengiriman: r.TanggalPengiriman, LeadTimePengiriman: r.LeadTimePengiriman, JumlahTerkirim: r.JumlahTerkirim, BelumTerkirim: r.BelumTerkirim, StatusOrder: r.StatusOrder, StatusBarang: r.StatusBarang, Keterangan: r.Keterangan, Catatan: r.Catatan}
	}
	return out, nil
}
