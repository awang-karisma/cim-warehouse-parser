package normalizer_test

import (
	"testing"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/normalizer"
)

func TestNormalizeRows_ForwardFilling(t *testing.T) {
	rawRows := []model.RawOrderRow{
		{
			Tanggal:    "02/01/2026",
			Customer:   "RS Narmada",
			Area:       "Lombok Barat",
			NamaBarang: "Yellowtip",
			Jumlah:     "6",
			Satuan:     "SAK",
		},
		{
			// Empty Tanggal: should inherit "02/01/2026"
			Customer:   "RS Patuh Karya",
			Area:       "Lombok Tengah",
			NamaBarang: "BC-5D Control",
			Jumlah:     "1",
			Satuan:     "SET",
		},
		{
			// New customer with no area: area should be reset to ""
			Customer:   "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
			Area:       "",
			NamaBarang: "Mindray BS-230 Control",
			Jumlah:     "1",
			Satuan:     "VIAL",
		},
		{
			// Empty customer and empty area: should inherit EP customer and empty area
			NamaBarang: "Clinchem Multicontrol Level 1",
			Jumlah:     "1",
			Satuan:     "VIAL",
		},
		{
			// Same customer, but area provided: should update area for subsequent rows
			Area:       "Lombok Timur",
			NamaBarang: "Mindray Diff Lyse",
			Jumlah:     "1",
			Satuan:     "BOTOL",
		},
		{
			// Same customer: should retain updated area "Lombok Timur"
			NamaBarang: "Mindray LH Lyse",
			Jumlah:     "1",
			Satuan:     "BOTOL",
		},
		{
			// New date starts: updates Tanggal, new customer
			Tanggal:    "03/01/2026",
			Customer:   "RS Gerung",
			NamaBarang: "Povidone 1L",
			Jumlah:     "7",
			Satuan:     "BOTOL",
		},
	}

	items := normalizer.NormalizeRows(rawRows)

	if len(items) != 7 {
		t.Fatalf("expected 7 normalized items, got %d", len(items))
	}

	expected := []struct {
		rowIndex int
		tanggal  string
		customer string
		area     string
		barang   string
		orderNum string
	}{
		{2, "02/01/2026", "RS Narmada", "Lombok Barat", "Yellowtip", ""},
		{3, "02/01/2026", "RS Patuh Karya", "Lombok Tengah", "BC-5D Control", ""},
		{4, "02/01/2026", "RS Patuh Karya", "Lombok Tengah", "Mindray BS-230 Control", "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2"},
		{5, "02/01/2026", "RS Patuh Karya", "Lombok Tengah", "Clinchem Multicontrol Level 1", "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2"},
		{6, "02/01/2026", "RS Patuh Karya", "Lombok Timur", "Mindray Diff Lyse", "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2"},
		{7, "02/01/2026", "RS Patuh Karya", "Lombok Timur", "Mindray LH Lyse", "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2"},
		{8, "03/01/2026", "RS Gerung", "", "Povidone 1L", ""},
	}
	for i, exp := range expected {
		got := items[i]
		if got.RowIndex != exp.rowIndex {
			t.Errorf("[%d] expected RowIndex %d, got %d", i, exp.rowIndex, got.RowIndex)
		}
		if !got.Tanggal.Equal(normalizer.ParseDate(exp.tanggal)) {
			t.Errorf("[%d] expected Tanggal %q, got %v", i, exp.tanggal, got.Tanggal)
		}
		if got.Customer != exp.customer {
			t.Errorf("[%d] expected Customer %q, got %q", i, exp.customer, got.Customer)
		}
		if got.Area != exp.area {
			t.Errorf("[%d] expected Area %q, got %q", i, exp.area, got.Area)
		}
		if got.NamaBarang != exp.barang {
			t.Errorf("[%d] expected NamaBarang %q, got %q", i, exp.barang, got.NamaBarang)
		}
		if got.OrderNumber != exp.orderNum {
			t.Errorf("[%d] expected OrderNumber %q, got %q", i, exp.orderNum, got.OrderNumber)
		}
		if got.EcatalogNumber != exp.orderNum {
			t.Errorf("[%d] expected EcatalogNumber %q, got %q", i, exp.orderNum, got.EcatalogNumber)
		}
	}
}

func TestNormalizeRows_SkipEmptyNamaBarang(t *testing.T) {
	rawRows := []model.RawOrderRow{
		{
			Tanggal:    "02/01/2026",
			Customer:   "RS Narmada",
			Area:       "Lombok Barat",
			NamaBarang: "Yellowtip",
		},
		{
			// Spacer / blank row with empty NamaBarang
			NamaBarang: "   ",
		},
		{
			// Blank row with date transition but empty NamaBarang
			Tanggal:    "03/01/2026",
			Customer:   "RS Patuh Karya",
			NamaBarang: "",
		},
		{
			// Item following the spacer row; should inherit the updated Tanggal and Customer
			NamaBarang: "BC-5D Control",
		},
	}

	items := normalizer.NormalizeRows(rawRows)

	if len(items) != 2 {
		t.Fatalf("expected 2 items after skipping empty NamaBarang rows, got %d", len(items))
	}

	// First item is row 2
	if items[0].RowIndex != 2 || items[0].NamaBarang != "Yellowtip" {
		t.Errorf("item 0 unexpected: %+v", items[0])
	}

	// Second item is row 5 (original index 3 -> i+2 = 5)
	if items[1].RowIndex != 5 || items[1].NamaBarang != "BC-5D Control" {
		t.Errorf("item 1 unexpected: %+v", items[1])
	}
	if !items[1].Tanggal.Equal(normalizer.ParseDate("03/01/2026")) {
		t.Errorf("expected inherited Tanggal 03/01/2026, got %v", items[1].Tanggal)
	}
	if items[1].Customer != "RS Patuh Karya" {
		t.Errorf("expected inherited Customer RS Patuh Karya, got %q", items[1].Customer)
	}
}

func TestGroupOrders(t *testing.T) {
	items := []model.NormalizedItem{
		{
			RowIndex:   2,
			Tanggal:    normalizer.ParseDate("02/01/2026"),
			Customer:   "RS Narmada",
			Area:       "Lombok Barat",
			NamaBarang: "Yellowtip",
			Jumlah:     "6",
			Satuan:     "SAK",
		},
		{
			RowIndex:   3,
			Tanggal:    normalizer.ParseDate("02/01/2026"),
			Customer:   "RS Patuh Karya",
			Area:       "Lombok Tengah",
			NamaBarang: "BC-5D Control",
			Jumlah:     "1",
			Satuan:     "SET",
		},
		{
			RowIndex:   4,
			Tanggal:    normalizer.ParseDate("02/01/2026"),
			Customer:   "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
			Area:       "",
			NamaBarang: "Mindray BS-230 Control",
			Jumlah:     "1",
			Satuan:     "VIAL",
		},
		{
			RowIndex:   5,
			Tanggal:    normalizer.ParseDate("02/01/2026"),
			Customer:   "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
			Area:       "",
			NamaBarang: "Clinchem Multicontrol Level 1",
			Jumlah:     "1",
			Satuan:     "VIAL",
		},
		{
			RowIndex:   6,
			Tanggal:    normalizer.ParseDate("03/01/2026"),
			Customer:   "RS Gerung",
			Area:       "",
			NamaBarang: "Povidone 1L",
			Jumlah:     "7",
			Satuan:     "BOTOL",
		},
		{
			// Same customer RS Gerung, but new date -> separate order
			RowIndex:   7,
			Tanggal:    normalizer.ParseDate("04/01/2026"),
			Customer:   "RS Gerung",
			Area:       "",
			NamaBarang: "Spinocan 25G",
			Jumlah:     "2",
			Satuan:     "BOX",
		},
	}

	orders := normalizer.GroupOrders(items)

	if len(orders) != 5 {
		t.Fatalf("expected 5 grouped orders, got %d", len(orders))
	}

	expectedOrders := []struct {
		id        string
		tanggal   string
		customer  string
		itemCount int
	}{
		{"ORD-0001", "02/01/2026", "RS Narmada", 1},
		{"ORD-0002", "02/01/2026", "RS Patuh Karya", 1},
		{"ORD-0003", "02/01/2026", "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2", 2},
		{"ORD-0004", "03/01/2026", "RS Gerung", 1},
		{"ORD-0005", "04/01/2026", "RS Gerung", 1},
	}

	for i, exp := range expectedOrders {
		got := orders[i]
		if got.ID != exp.id {
			t.Errorf("[%d] expected ID %q, got %q", i, exp.id, got.ID)
		}
		if !got.Tanggal.Equal(normalizer.ParseDate(exp.tanggal)) {
			t.Errorf("[%d] expected Tanggal %q, got %v", i, exp.tanggal, got.Tanggal)
		}
		if got.Customer != exp.customer {
			t.Errorf("[%d] expected Customer %q, got %q", i, exp.customer, got.Customer)
		}
		if len(got.Items) != exp.itemCount {
			t.Errorf("[%d] expected %d items, got %d", i, exp.itemCount, len(got.Items))
		}
	}
}

func TestGroupOrders_Empty(t *testing.T) {
	orders := normalizer.GroupOrders(nil)
	if len(orders) != 0 {
		t.Errorf("expected 0 orders for nil input, got %d", len(orders))
	}

	orders = normalizer.GroupOrders([]model.NormalizedItem{})
	if len(orders) != 0 {
		t.Errorf("expected 0 orders for empty slice, got %d", len(orders))
	}
}

func TestNormalizeRows_CaseA_StandaloneCustomer(t *testing.T) {
	rawRows := []model.RawOrderRow{
		{
			Tanggal:    "02/01/2026",
			Customer:   "RS Patuh Karya",
			Area:       "Lombok Tengah",
			NamaBarang: "Spuit 3cc",
		},
		{
			Customer:   "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
			NamaBarang: "Needle 23G",
		},
		{
			NamaBarang: "Infus Set",
		},
	}

	items := normalizer.NormalizeRows(rawRows)
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}

	// Item 0: Customer is RS Patuh Karya, no EP code yet
	if items[0].Customer != "RS Patuh Karya" || items[0].Area != "Lombok Tengah" {
		t.Errorf("item 0 customer/area unexpected: %+v", items[0])
	}
	if items[0].OrderNumber != "" || items[0].EcatalogNumber != "" {
		t.Errorf("item 0 order numbers unexpected: %+v", items[0])
	}

	// Item 1: Inherited RS Patuh Karya, set EP code
	if items[1].Customer != "RS Patuh Karya" || items[1].Area != "Lombok Tengah" {
		t.Errorf("item 1 customer/area unexpected: %+v", items[1])
	}
	if items[1].OrderNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" || items[1].EcatalogNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" {
		t.Errorf("item 1 order numbers unexpected: %+v", items[1])
	}

	// Item 2: Forward-filled RS Patuh Karya and EP code
	if items[2].Customer != "RS Patuh Karya" || items[2].Area != "Lombok Tengah" {
		t.Errorf("item 2 customer/area unexpected: %+v", items[2])
	}
	if items[2].OrderNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" || items[2].EcatalogNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" {
		t.Errorf("item 2 order numbers unexpected: %+v", items[2])
	}
}

func TestNormalizeRows_CaseB_CustomerWithEP(t *testing.T) {
	rawRows := []model.RawOrderRow{
		{
			Tanggal:    "02/01/2026",
			Customer:   "LABKES LOTENG (EP-01KRX23FMPP4JB35R8B0723SQQ)",
			NamaBarang: "Yellowtip",
		},
		{
			Tanggal:    "02/01/2026",
			Customer:   "PKM SENGKOL\nEP-01KQV695JP6ZCR2X0WKPMK2E54",
			NamaBarang: "Bluetip",
		},
		{
			Tanggal:    "02/01/2026",
			Customer:   "PKM SENGKOL\n(EP-01KQV695JP6ZCR2X0WKPMK2E54)",
			NamaBarang: "Spuit 5cc",
		},
		{
			Tanggal:    "02/01/2026",
			Customer:   "UPTD BLUD LABKESDA (DIKES LOTENG)\n(EP-01KRX23FMPP4JB35R8B0723SQQ)",
			NamaBarang: "Spuit 10cc",
		},
	}

	items := normalizer.NormalizeRows(rawRows)
	if len(items) != 4 {
		t.Fatalf("expected 4 items, got %d", len(items))
	}

	expected := []struct {
		customer string
		epCode   string
	}{
		{"LABKES LOTENG", "EP-01KRX23FMPP4JB35R8B0723SQQ"},
		{"PKM SENGKOL", "EP-01KQV695JP6ZCR2X0WKPMK2E54"},
		{"PKM SENGKOL", "EP-01KQV695JP6ZCR2X0WKPMK2E54"},
		{"UPTD BLUD LABKESDA (DIKES LOTENG)", "EP-01KRX23FMPP4JB35R8B0723SQQ"},
	}

	for i, exp := range expected {
		if items[i].Customer != exp.customer {
			t.Errorf("[%d] expected customer %q, got %q", i, exp.customer, items[i].Customer)
		}
		if items[i].OrderNumber != exp.epCode {
			t.Errorf("[%d] expected OrderNumber %q, got %q", i, exp.epCode, items[i].OrderNumber)
		}
		if items[i].EcatalogNumber != exp.epCode {
			t.Errorf("[%d] expected EcatalogNumber %q, got %q", i, exp.epCode, items[i].EcatalogNumber)
		}
	}
}

func TestNormalizeRows_CaseC_EPInKeteranganOrCatatan(t *testing.T) {
	rawRows := []model.RawOrderRow{
		{
			Tanggal:    "02/01/2026",
			Customer:   "RS Patuh Karya",
			NamaBarang: "Item 1",
			Keterangan: "jadi SP e-cat (EP-01KWB2FZ878RP17NMK5KEX1NQ1)",
		},
		{
			Tanggal:    "02/01/2026",
			Customer:   "RS Gerung",
			NamaBarang: "Item 2",
			Catatan:    "E-Purchasing EP-01KRX23FMPP4JB35R8B0723SQQ selesai",
		},
	}

	items := normalizer.NormalizeRows(rawRows)
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}

	if items[0].Customer != "RS Patuh Karya" {
		t.Errorf("item 0 customer unexpected: %q", items[0].Customer)
	}
	if items[0].OrderNumber != "EP-01KWB2FZ878RP17NMK5KEX1NQ1" || items[0].EcatalogNumber != "EP-01KWB2FZ878RP17NMK5KEX1NQ1" {
		t.Errorf("item 0 order numbers unexpected: %+v", items[0])
	}

	if items[1].Customer != "RS Gerung" {
		t.Errorf("item 1 customer unexpected: %q", items[1].Customer)
	}
	if items[1].OrderNumber != "EP-01KRX23FMPP4JB35R8B0723SQQ" || items[1].EcatalogNumber != "EP-01KRX23FMPP4JB35R8B0723SQQ" {
		t.Errorf("item 1 order numbers unexpected: %+v", items[1])
	}
}

func TestGroupOrders_OrderNumberPropagation(t *testing.T) {
	items := []model.NormalizedItem{
		{
			RowIndex:       2,
			Tanggal:        normalizer.ParseDate("02/01/2026"),
			Customer:       "RS Patuh Karya",
			NamaBarang:     "Spuit 3cc",
			OrderNumber:    "",
			EcatalogNumber: "",
		},
		{
			RowIndex:       3,
			Tanggal:        normalizer.ParseDate("02/01/2026"),
			Customer:       "RS Patuh Karya",
			NamaBarang:     "Needle 23G",
			OrderNumber:    "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
			EcatalogNumber: "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
		},
	}

	orders := normalizer.GroupOrders(items)
	if len(orders) != 1 {
		t.Fatalf("expected 1 order, got %d", len(orders))
	}

	ord := orders[0]
	expectedEP := "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2"
	if ord.OrderNumber != expectedEP || ord.EcatalogNumber != expectedEP {
		t.Errorf("expected order EP %q, got order_number=%q, ecatalog_number=%q", expectedEP, ord.OrderNumber, ord.EcatalogNumber)
	}
	if len(ord.Items) != 2 {
		t.Fatalf("expected 2 items in order, got %d", len(ord.Items))
	}
	for i, item := range ord.Items {
		if item.OrderNumber != expectedEP || item.EcatalogNumber != expectedEP {
			t.Errorf("item %d expected EP %q, got order_number=%q, ecatalog_number=%q", i, expectedEP, item.OrderNumber, item.EcatalogNumber)
		}
	}
}

func TestNormalizeArea(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		// User request exact cases: Lombok Timur variations
		{"Lombok Timur canonical", "Lombok Timur", "Lombok Timur"},
		{"Lombok TIMUR mixed upper", "Lombok TIMUR", "Lombok Timur"},
		{"Lombok Timur leading trailing spaces", "  Lombok Timur  ", "Lombok Timur"},
		{"LOMBOK   TIMUR all caps multiple spaces", "LOMBOK   TIMUR", "Lombok Timur"},
		{"Lombok newline Timur", "Lombok\nTimur", "Lombok Timur"},
		{"lombok timur all lower", "lombok timur", "Lombok Timur"},

		// User request exact cases: Bima variations
		{"Bima canonical", "Bima", "Bima"},
		{"BIMA all caps", "BIMA", "Bima"},
		{"bima all lower", "bima", "Bima"},
		{"BIMA with spaces", "  BIMA  ", "Bima"},

		// Empty and dash variations
		{"empty string", "", ""},
		{"only spaces", "    ", ""},
		{"tabs and newlines", "\t \n \r ", ""},
		{"single dash", "-", ""},
		{"dash with spaces", "  -  ", ""},
		{"multiple dashes", "--", ""},
		{"multiple dashes with spaces", " - - ", ""},

		// Other NTB regions from sample CSV & standard list
		{"Dompu with trailing space", "Dompu ", "Dompu"},
		{"dompu lower", "dompu", "Dompu"},
		{"DOMPU upper", "DOMPU", "Dompu"},
		{"Ampenan", "Ampenan", "Ampenan"},
		{"ampenan lower", "ampenan", "Ampenan"},
		{"Mataram", "Mataram", "Mataram"},
		{"MATARAM upper", "MATARAM", "Mataram"},
		{"mataram lower", "mataram", "Mataram"},
		{"Kota Mataram", "Kota Mataram", "Kota Mataram"},
		{"KOTA MATARAM", "KOTA MATARAM", "Kota Mataram"},
		{"kota mataram lower", "kota mataram", "Kota Mataram"},
		{"Lombok Barat", "Lombok Barat", "Lombok Barat"},
		{"lombok barat lower", "lombok barat", "Lombok Barat"},
		{"LOMBOK BARAT upper", "LOMBOK BARAT", "Lombok Barat"},
		{"Lombok Tengah", "Lombok Tengah", "Lombok Tengah"},
		{"LOMBOK TENGAH", "LOMBOK TENGAH", "Lombok Tengah"},
		{"Lombok Utara", "Lombok Utara", "Lombok Utara"},
		{"LOMBOK UTARA", "LOMBOK UTARA", "Lombok Utara"},
		{"Sumbawa", "Sumbawa", "Sumbawa"},
		{"SUMBAWA", "SUMBAWA", "Sumbawa"},
		{"Sumbawa Barat", "Sumbawa Barat", "Sumbawa Barat"},
		{"sumbawa barat lower", "sumbawa barat", "Sumbawa Barat"},
		{"Sumbawa Besar", "Sumbawa Besar", "Sumbawa Besar"},
		{"Kota Bima", "Kota Bima", "Kota Bima"},
		{"KOTA BIMA", "KOTA BIMA", "Kota Bima"},

		// Colloquial abbreviations and prefixes
		{"Lotim abbreviation", "lotim", "Lombok Timur"},
		{"Lobar abbreviation", "Lobar", "Lombok Barat"},
		{"Loteng abbreviation", "LOTENG", "Lombok Tengah"},
		{"Lotara abbreviation", "Lotara", "Lombok Utara"},
		{"KSB abbreviation", "ksb", "Sumbawa Barat"},
		{"Kab. Lombok Timur", "kab. lombok timur", "Lombok Timur"},
		{"Kabupaten Bima", "kabupaten bima", "Bima"},
		{"Kab. Dompu", "Kab. Dompu", "Dompu"},

		// Fallback title casing for non-NTB regions
		{"Jakarta Selatan", "jakarta selatan", "Jakarta Selatan"},
		{"JAKARTA PUSAT", "JAKARTA PUSAT", "Jakarta Pusat"},
		{"Denpasar", "denpasar", "Denpasar"},
		{"Mataram NTB acronym preserved", "MATARAM NTB", "Mataram NTB"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			actual := normalizer.NormalizeArea(tc.input)
			if actual != tc.expected {
				t.Errorf("NormalizeArea(%q) = %q; expected %q", tc.input, actual, tc.expected)
			}
		})
	}
}

func TestNormalizeRows_AreaNormalization(t *testing.T) {
	rawRows := []model.RawOrderRow{
		{
			Tanggal:    "02/01/2026",
			Customer:   "RS Selong",
			Area:       "LOMBOK TIMUR",
			NamaBarang: "Spuit 5cc",
		},
		{
			// Inherits area from previous row
			NamaBarang: "Needle 21G",
		},
		{
			// New customer with unnormalized area and extra spaces
			Customer:   "RS Bima",
			Area:       "  BIMA  ",
			NamaBarang: "Infus Set",
		},
		{
			// Same customer, dash area should be ignored and keep previous area or reset
			Customer:   "Klinik Mataram",
			Area:       "-",
			NamaBarang: "Kasa Steril",
		},
	}

	items := normalizer.NormalizeRows(rawRows)
	if len(items) != 4 {
		t.Fatalf("expected 4 items, got %d", len(items))
	}

	if items[0].Area != "Lombok Timur" {
		t.Errorf("expected item 0 Area 'Lombok Timur', got %q", items[0].Area)
	}
	if items[1].Area != "Lombok Timur" {
		t.Errorf("expected item 1 forward-filled Area 'Lombok Timur', got %q", items[1].Area)
	}
	if items[2].Area != "Bima" {
		t.Errorf("expected item 2 Area 'Bima', got %q", items[2].Area)
	}
	if items[3].Area != "" {
		t.Errorf("expected item 3 Area '', got %q", items[3].Area)
	}
}

func TestGroupOrders_AreaNormalization(t *testing.T) {
	items := []model.NormalizedItem{
		{
			RowIndex:   2,
			Tanggal:    normalizer.ParseDate("02/01/2026"),
			Customer:   "RS Narmada",
			Area:       "lombok barat",
			NamaBarang: "Item 1",
		},
		{
			RowIndex:   3,
			Tanggal:    normalizer.ParseDate("02/01/2026"),
			Customer:   "RS Narmada",
			Area:       "LOMBOK BARAT",
			NamaBarang: "Item 2",
		},
	}

	orders := normalizer.GroupOrders(items)
	if len(orders) != 1 {
		t.Fatalf("expected 1 order, got %d", len(orders))
	}
	if orders[0].Area != "Lombok Barat" {
		t.Errorf("expected order Area 'Lombok Barat', got %q", orders[0].Area)
	}
}

func TestParseDeliveryEntries(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		expected []normalizer.DeliveryEntry
	}{
		{
			name:     "empty string",
			raw:      "",
			expected: []normalizer.DeliveryEntry{},
		},
		{
			name:     "whitespace string",
			raw:      "   ",
			expected: []normalizer.DeliveryEntry{},
		},
		{
			name: "single plain date",
			raw:  "07/01/2026",
			expected: []normalizer.DeliveryEntry{
				{Date: "2026-01-07", Quantity: ""},
			},
		},
		{
			name: "single date with quantity",
			raw:  "07/01/2026 (4)",
			expected: []normalizer.DeliveryEntry{
				{Date: "2026-01-07", Quantity: "4"},
			},
		},
		{
			name: "multiple dates with quantities",
			raw:  "07/01/2026 (3), 03/02/2026 (1)",
			expected: []normalizer.DeliveryEntry{
				{Date: "2026-01-07", Quantity: "3"},
				{Date: "2026-02-03", Quantity: "1"},
			},
		},
		{
			name: "multiple dates with decimal quantities",
			raw:  "07/01/2026 (2,5), 03/02/2026 (1.5)",
			expected: []normalizer.DeliveryEntry{
				{Date: "2026-01-07", Quantity: "2.5"},
				{Date: "2026-02-03", Quantity: "1.5"},
			},
		},
		{
			name: "multiple dates with units in parens",
			raw:  "08/07/2026 (39 pack) 24/07/2026 (45 pack) 03/08/2026 (8 pack) 11/08/2026 (90 pack)",
			expected: []normalizer.DeliveryEntry{
				{Date: "2026-07-08", Quantity: "39"},
				{Date: "2026-07-24", Quantity: "45"},
				{Date: "2026-08-03", Quantity: "8"},
				{Date: "2026-08-11", Quantity: "90"},
			},
		},
		{
			name: "no space before paren and pcs unit",
			raw:  "07/10/2026(900pcs) 15/10/2026(1000pcs)",
			expected: []normalizer.DeliveryEntry{
				{Date: "2026-10-07", Quantity: "900"},
				{Date: "2026-10-15", Quantity: "1000"},
			},
		},
		{
			name: "single date with vial unit",
			raw:  "05/10/2026 (1 vial)",
			expected: []normalizer.DeliveryEntry{
				{Date: "2026-10-05", Quantity: "1"},
			},
		},
		{
			name: "uppercase unit comma separated",
			raw:  "13/04/2026 (1VIAL), 16/04/2026 (5VIAL)",
			expected: []normalizer.DeliveryEntry{
				{Date: "2026-04-13", Quantity: "1"},
				{Date: "2026-04-16", Quantity: "5"},
			},
		},
		{
			name: "newline separated entries",
			raw:  "08/07/2026 (39 pack)\n24/07/2026 (45 pack)",
			expected: []normalizer.DeliveryEntry{
				{Date: "2026-07-08", Quantity: "39"},
				{Date: "2026-07-24", Quantity: "45"},
			},
		},
		{
			name: "malformed text without pattern",
			raw:  "Pengiriman via ekspedisi",
			expected: []normalizer.DeliveryEntry{
				{Date: "Pengiriman via ekspedisi", Quantity: ""},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizer.ParseDeliveryEntries(tc.raw)
			if len(got) != len(tc.expected) {
				t.Fatalf("expected %d entries, got %d (%+v)", len(tc.expected), len(got), got)
			}
			for i := range got {
				if got[i].Date != tc.expected[i].Date || got[i].Quantity != tc.expected[i].Quantity {
					t.Errorf("entry %d: expected %+v, got %+v", i, tc.expected[i], got[i])
				}
			}
		})
	}
}

func TestParseDate_Regression(t *testing.T) {
	// Valid DD/MM/YYYY
	d1 := normalizer.ParseDate("02/01/2026")
	expected1 := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	if !d1.Equal(expected1) {
		t.Errorf("expected %v, got %v", expected1, d1)
	}

	// Valid ISO YYYY-MM-DD
	d2 := normalizer.ParseDate("2026-10-17")
	expected2 := time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)
	if !d2.Equal(expected2) {
		t.Errorf("expected %v, got %v", expected2, d2)
	}

	// Blank input returns zero time
	d3 := normalizer.ParseDate("   ")
	if !d3.IsZero() {
		t.Errorf("expected zero time for blank input, got %v", d3)
	}

	// Invalid input does not panic and returns zero time
	d4 := normalizer.ParseDate("not-a-date")
	if !d4.IsZero() {
		t.Errorf("expected zero time for invalid input, got %v", d4)
	}

	d5 := normalizer.ParseDate("32/13/2026")
	if !d5.IsZero() {
		t.Errorf("expected zero time for out-of-range date, got %v", d5)
	}
}

func TestGroupOrders_CalendarDateGrouping(t *testing.T) {
	t1 := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)

	items := []model.NormalizedItem{
		{
			RowIndex:   2,
			Tanggal:    t1,
			Customer:   "RS Narmada",
			NamaBarang: "Item 1",
		},
		{
			RowIndex:   3,
			Tanggal:    t1,
			Customer:   "RS Narmada",
			NamaBarang: "Item 2",
		},
		{
			RowIndex:   4,
			Tanggal:    t2,
			Customer:   "RS Narmada",
			NamaBarang: "Item 3",
		},
	}

	orders := normalizer.GroupOrders(items)
	if len(orders) != 2 {
		t.Fatalf("expected 2 orders, got %d", len(orders))
	}
	if !orders[0].Tanggal.Equal(t1) || len(orders[0].Items) != 2 {
		t.Errorf("unexpected order 0: %+v", orders[0])
	}
	if !orders[1].Tanggal.Equal(t2) || len(orders[1].Items) != 1 {
		t.Errorf("unexpected order 1: %+v", orders[1])
	}
}
func TestNormalizeRows_InheritCustomerAreaAcrossOrders(t *testing.T) {
	rawRows := []model.RawOrderRow{
		{
			Tanggal:    "02/01/2026",
			Customer:   "RS Narmada",
			Area:       "Lombok Barat",
			NamaBarang: "Yellowtip",
		},
		{
			Tanggal:    "02/01/2026",
			Customer:   "RS Patuh Karya",
			Area:       "Lombok Tengah",
			NamaBarang: "BC-5D",
		},
		{
			Tanggal:    "03/01/2026",
			Customer:   "RS Narmada",
			Area:       "",
			NamaBarang: "Plesterin",
		},
	}

	items := normalizer.NormalizeRows(rawRows)
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}

	if items[0].Area != "Lombok Barat" {
		t.Errorf("order 1 expected area 'Lombok Barat', got %q", items[0].Area)
	}
	if items[1].Area != "Lombok Tengah" {
		t.Errorf("order 2 expected area 'Lombok Tengah', got %q", items[1].Area)
	}
	if items[2].Area != "Lombok Barat" {
		t.Errorf("order 3 expected inherited area 'Lombok Barat', got %q", items[2].Area)
	}
}

func TestNormalizeRows_BackwardCustomerAreaInheritance(t *testing.T) {
	rawRows := []model.RawOrderRow{
		{
			Tanggal:    "02/01/2026",
			Customer:   "Klinik Harapan",
			Area:       "",
			NamaBarang: "Spuit 3cc",
		},
		{
			Tanggal:    "03/01/2026",
			Customer:   "Klinik Harapan",
			Area:       "Lombok Timur",
			NamaBarang: "Infus RL",
		},
	}

	items := normalizer.NormalizeRows(rawRows)
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}

	if items[0].Area != "Lombok Timur" {
		t.Errorf("order 1 expected backward inherited area 'Lombok Timur', got %q", items[0].Area)
	}
	if items[1].Area != "Lombok Timur" {
		t.Errorf("order 2 expected area 'Lombok Timur', got %q", items[1].Area)
	}
}

func TestGroupOrders_InheritCustomerAreaAcrossOrders(t *testing.T) {
	t1 := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)

	items := []model.NormalizedItem{
		{
			RowIndex:   2,
			Tanggal:    t1,
			Customer:   "RS Narmada",
			Area:       "",
			NamaBarang: "Item 1",
		},
		{
			RowIndex:   3,
			Tanggal:    t2,
			Customer:   "RS Narmada",
			Area:       "Lombok Barat",
			NamaBarang: "Item 2",
		},
	}

	orders := normalizer.GroupOrders(items)
	if len(orders) != 2 {
		t.Fatalf("expected 2 orders, got %d", len(orders))
	}
	for i, ord := range orders {
		if ord.Area != "Lombok Barat" {
			t.Errorf("order %d (%s) expected Area 'Lombok Barat', got %q", i, ord.ID, ord.Area)
		}
		for j, it := range ord.Items {
			if it.Area != "Lombok Barat" {
				t.Errorf("order %d item %d expected Area 'Lombok Barat', got %q", i, j, it.Area)
			}
		}
	}
}

func TestNormalizeStatusOrder(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"empty", "", "BELUM SELESAI"},
		{"whitespace only", "   ", "BELUM SELESAI"},
		{"hyphen", "-", "BELUM SELESAI"},
		{"hyphen with spaces", "  -  ", "BELUM SELESAI"},
		{"multiple hyphens", "--", "BELUM SELESAI"},
		{"selesai", "SELESAI", "SELESAI"},
		{"selesai mixed case", "Selesai", "Selesai"},
		{"proses", "PROSES", "PROSES"},
		{"pending", "PENDING", "PENDING"},
		{"batal", "BATAL", "BATAL"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizer.NormalizeStatusOrder(tc.input)
			if got != tc.expected {
				t.Errorf("NormalizeStatusOrder(%q) = %q, expected %q", tc.input, got, tc.expected)
			}
		})
	}
}

func TestNormalizeRows_StatusOrderNormalization(t *testing.T) {
	rawRows := []model.RawOrderRow{
		{
			Tanggal:     "02/01/2026",
			Customer:    "RS Narmada",
			NamaBarang:  "Item 1",
			StatusOrder: "",
		},
		{
			NamaBarang:  "Item 2",
			StatusOrder: "-",
		},
		{
			NamaBarang:  "Item 3",
			StatusOrder: "  -  ",
		},
		{
			NamaBarang:  "Item 4",
			StatusOrder: "SELESAI",
		},
	}

	items := normalizer.NormalizeRows(rawRows)
	if len(items) != 4 {
		t.Fatalf("expected 4 normalized items, got %d", len(items))
	}

	if items[0].StatusOrder != "BELUM SELESAI" {
		t.Errorf("item 0 status order expected 'BELUM SELESAI', got %q", items[0].StatusOrder)
	}
	if items[1].StatusOrder != "BELUM SELESAI" {
		t.Errorf("item 1 status order expected 'BELUM SELESAI', got %q", items[1].StatusOrder)
	}
	if items[2].StatusOrder != "BELUM SELESAI" {
		t.Errorf("item 2 status order expected 'BELUM SELESAI', got %q", items[2].StatusOrder)
	}
	if items[3].StatusOrder != "SELESAI" {
		t.Errorf("item 3 status order expected 'SELESAI', got %q", items[3].StatusOrder)
	}

	orders := normalizer.GroupOrders(items)
	if len(orders) != 1 {
		t.Fatalf("expected 1 grouped order, got %d", len(orders))
	}
	if orders[0].Items[0].StatusOrder != "BELUM SELESAI" {
		t.Errorf("order item 0 status order expected 'BELUM SELESAI', got %q", orders[0].Items[0].StatusOrder)
	}
	if orders[0].Items[1].StatusOrder != "BELUM SELESAI" {
		t.Errorf("order item 1 status order expected 'BELUM SELESAI', got %q", orders[0].Items[1].StatusOrder)
	}
	if orders[0].Items[2].StatusOrder != "BELUM SELESAI" {
		t.Errorf("order item 2 status order expected 'BELUM SELESAI', got %q", orders[0].Items[2].StatusOrder)
	}
	if orders[0].Items[3].StatusOrder != "SELESAI" {
		t.Errorf("order item 3 status order expected 'SELESAI', got %q", orders[0].Items[3].StatusOrder)
	}
}

func TestCalculateLeadTime_ValidityBoundaries(t *testing.T) {
	orderDate := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC) // Monday

	tests := []struct {
		name         string
		orderDate    time.Time
		deliveryText string
		orderedText  string
		sentText     string
		status       string
		expected     string
	}{
		{
			name:         "non-SELESAI status BELUM SELESAI",
			orderDate:    orderDate,
			deliveryText: "06/01/2026",
			orderedText:  "10",
			sentText:     "10",
			status:       "BELUM SELESAI",
			expected:     "",
		},
		{
			name:         "non-SELESAI status PENDING",
			orderDate:    orderDate,
			deliveryText: "06/01/2026",
			orderedText:  "10",
			sentText:     "10",
			status:       "PENDING",
			expected:     "",
		},
		{
			name:         "empty status",
			orderDate:    orderDate,
			deliveryText: "06/01/2026",
			orderedText:  "10",
			sentText:     "10",
			status:       "",
			expected:     "",
		},
		{
			name:         "case-insensitive and trimmed SELESAI status",
			orderDate:    orderDate,
			deliveryText: "06/01/2026",
			orderedText:  "10",
			sentText:     "10",
			status:       "  selesai  ",
			expected:     "1",
		},
		{
			name:         "unparseable ordered quantity",
			orderDate:    orderDate,
			deliveryText: "06/01/2026",
			orderedText:  "abc",
			sentText:     "10",
			status:       "SELESAI",
			expected:     "",
		},
		{
			name:         "unparseable sent quantity",
			orderDate:    orderDate,
			deliveryText: "06/01/2026",
			orderedText:  "10",
			sentText:     "xyz",
			status:       "SELESAI",
			expected:     "",
		},
		{
			name:         "sent less than ordered",
			orderDate:    orderDate,
			deliveryText: "06/01/2026",
			orderedText:  "10",
			sentText:     "8",
			status:       "SELESAI",
			expected:     "",
		},
		{
			name:         "sent greater than ordered",
			orderDate:    orderDate,
			deliveryText: "06/01/2026",
			orderedText:  "10",
			sentText:     "12",
			status:       "SELESAI",
			expected:     "1",
		},
		{
			name:         "zero order date",
			orderDate:    time.Time{},
			deliveryText: "06/01/2026",
			orderedText:  "10",
			sentText:     "10",
			status:       "SELESAI",
			expected:     "",
		},
		{
			name:         "empty delivery text",
			orderDate:    orderDate,
			deliveryText: "",
			orderedText:  "10",
			sentText:     "10",
			status:       "SELESAI",
			expected:     "",
		},
		{
			name:         "non-date delivery text",
			orderDate:    orderDate,
			deliveryText: "Pengiriman via ekspedisi",
			orderedText:  "10",
			sentText:     "10",
			status:       "SELESAI",
			expected:     "",
		},
		{
			name:         "delivery date before order date",
			orderDate:    orderDate,
			deliveryText: "04/01/2026",
			orderedText:  "10",
			sentText:     "10",
			status:       "SELESAI",
			expected:     "",
		},
		{
			name:         "same-day completed delivery",
			orderDate:    orderDate,
			deliveryText: "05/01/2026",
			orderedText:  "10",
			sentText:     "10",
			status:       "SELESAI",
			expected:     "0",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizer.CalculateLeadTime(tc.orderDate, tc.deliveryText, tc.orderedText, tc.sentText, tc.status, nil)
			if got != tc.expected {
				t.Errorf("CalculateLeadTime(...) = %q, expected %q", got, tc.expected)
			}
		})
	}
}

func TestCalculateLeadTime_WorkdayIntervalAndPolicies(t *testing.T) {
	monSatPolicy := []model.WorkdayPolicy{
		{
			EffectiveFrom: "0001-01-01",
			WorkDays:      normalizer.BaselineWorkDays, // Mon - Sat
		},
	}
	monFriPolicy := []model.WorkdayPolicy{
		{
			EffectiveFrom: "0001-01-01",
			WorkDays:      []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday"},
		},
	}

	// Monday 2026-01-05 to next Monday 2026-01-12
	orderDate := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)

	// Mon-Sat week: Tue, Wed, Thu, Fri, Sat, Mon = 6 days
	gotMonSat := normalizer.CalculateLeadTime(orderDate, "12/01/2026", "1", "1", "SELESAI", monSatPolicy)
	if gotMonSat != "6" {
		t.Errorf("Mon-Sat policy expected 6 days, got %q", gotMonSat)
	}

	// Mon-Fri week: Tue, Wed, Thu, Fri, Mon = 5 days (Saturday excluded)
	gotMonFri := normalizer.CalculateLeadTime(orderDate, "12/01/2026", "1", "1", "SELESAI", monFriPolicy)
	if gotMonFri != "5" {
		t.Errorf("Mon-Fri policy expected 5 days, got %q", gotMonFri)
	}

	// Policy selection scenario:
	// Baseline Mon-Sat from 0001-01-01
	// Policy changes to Mon-Fri on 2026-01-06
	policyHistory := []model.WorkdayPolicy{
		{
			EffectiveFrom: "0001-01-01",
			WorkDays:      normalizer.BaselineWorkDays,
		},
		{
			EffectiveFrom: "2026-01-06",
			WorkDays:      []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday"},
		},
	}

	// Order on 2026-01-05 (before policy change) delivered 2026-01-12:
	// Must select 0001-01-01 policy (Mon-Sat) for the full interval, even though policy changed on 2026-01-06.
	// Expected: 6 workdays
	gotBeforeChange := normalizer.CalculateLeadTime(time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), "12/01/2026", "1", "1", "SELESAI", policyHistory)
	if gotBeforeChange != "6" {
		t.Errorf("order on 2026-01-05 before policy change expected 6 workdays, got %q", gotBeforeChange)
	}

	// Order on 2026-01-06 (on policy change date) delivered 2026-01-13 (next Tuesday):
	// Must select 2026-01-06 policy (Mon-Fri).
	// Days in (2026-01-06, 2026-01-13]: Wed, Thu, Fri, Mon, Tue = 5 workdays.
	// Expected: 5 workdays
	gotOnDateChange := normalizer.CalculateLeadTime(time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC), "13/01/2026", "1", "1", "SELESAI", policyHistory)
	if gotOnDateChange != "5" {
		t.Errorf("order on 2026-01-06 on policy change date expected 5 workdays, got %q", gotOnDateChange)
	}
}

func TestCalculateLeadTime_RepeatedDatesAndFractionalDivision(t *testing.T) {
	orderDate := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC) // Monday

	// Repeated shipment dates:
	// Order date 2026-01-05, deliveries 07/01/2026 (1), 07/01/2026 (1)
	// Workdays in (2026-01-05, 2026-01-07]: Tue, Wed = 2 workdays.
	// 2 delivery entries -> 2 / 2 = 1.
	gotRepeated := normalizer.CalculateLeadTime(orderDate, "07/01/2026 (1), 07/01/2026 (1)", "2", "2", "SELESAI", nil)
	if gotRepeated != "1" {
		t.Errorf("repeated dates expected 1, got %q", gotRepeated)
	}

	// Fractional division:
	// Order date 2026-01-05, deliveries 2026-01-07 and 2026-01-08 (3 workdays / 2 entries = 1.5)
	gotFractional := normalizer.CalculateLeadTime(orderDate, "07/01/2026 (1), 08/01/2026 (1)", "2", "2", "SELESAI", nil)
	if gotFractional != "1.5" {
		t.Errorf("deliveries 07/01 and 08/01 expected 1.5, got %q", gotFractional)
	}

	// Plain comma-separated dates without quantities:
	gotPlainDates := normalizer.CalculateLeadTime(orderDate, "07/01/2026, 08/01/2026", "2", "2", "SELESAI", nil)
	if gotPlainDates != "1.5" {
		t.Errorf("plain comma-separated dates expected 1.5, got %q", gotPlainDates)
	}

	// 4 workdays / 3 entries = 1.33:
	// Deliveries: 06/01/2026 (1), 08/01/2026 (1), 09/01/2026 (1)
	// Interval (01-05, 01-09]: Tue, Wed, Thu, Fri = 4 workdays.
	// 4 / 3 = 1.3333... -> "1.33"
	gotOneThird := normalizer.CalculateLeadTime(orderDate, "06/01/2026 (1), 08/01/2026 (1), 09/01/2026 (1)", "3", "3", "SELESAI", nil)
	if gotOneThird != "1.33" {
		t.Errorf("expected 1.33, got %q", gotOneThird)
	}
}

func TestNormalizeRows_IgnoredSourceLeadTime(t *testing.T) {
	rawRows := []model.RawOrderRow{
		{
			Tanggal:            "05/01/2026",
			Customer:           "RS Test",
			Area:               "Mataram",
			NamaBarang:         "Item Completed",
			Jumlah:             "5",
			Satuan:             "BOX",
			TanggalPengiriman:  "06/01/2026",
			LeadTimePengiriman: "99", // Should be ignored and recomputed as "1"
			JumlahTerkirim:     "5",
			StatusOrder:        "SELESAI",
		},
		{
			Tanggal:            "05/01/2026",
			Customer:           "RS Test",
			Area:               "Mataram",
			NamaBarang:         "Item Pending",
			Jumlah:             "5",
			Satuan:             "BOX",
			TanggalPengiriman:  "06/01/2026",
			LeadTimePengiriman: "99", // Should be ignored; not SELESAI -> ""
			JumlahTerkirim:     "0",
			StatusOrder:        "BELUM SELESAI",
		},
	}

	items := normalizer.NormalizeRows(rawRows)
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}

	if items[0].LeadTimePengiriman != "1" {
		t.Errorf("expected item 0 lead time '1' (recalculated), got %q", items[0].LeadTimePengiriman)
	}
	if items[1].LeadTimePengiriman != "" {
		t.Errorf("expected item 1 lead time '' (unfinished item), got %q", items[1].LeadTimePengiriman)
	}
}

func TestGroupOrders_ExplicitCustomerCellStartsNewOrder(t *testing.T) {
	rawRows := []model.RawOrderRow{
		{
			Tanggal:    "09/11/2026",
			Customer:   "PKM UBUNG",
			Area:       "Lombok Tengah",
			NamaBarang: "Aquades 20 liter",
		},
		{
			// Blank customer cell: belongs to first PKM UBUNG order
			NamaBarang: "Kartu Golda",
		},
		{
			// Explicit customer cell with same name on same date: starts second order
			Customer:   "PKM UBUNG",
			Area:       "Lombok Tengah",
			NamaBarang: "Alat Hb Mission",
		},
		{
			// Blank customer cell: belongs to second PKM UBUNG order
			NamaBarang: "Stik HB",
		},
		{
			// Explicit customer cell with EP code on same date: starts third order
			Tanggal:    "30/11/2026",
			Customer:   "PKM UBUNG\nEP-01M7XW2YMX447ZSK7CD3A59AG3",
			Area:       "Lombok Tengah",
			NamaBarang: "Oxymeter Yuwell",
		},
		{
			// Explicit customer cell with different EP code on same date: starts fourth order
			Customer:   "PKM UBUNG\nEP-01M7XXSE1GKST6RFCVJ7W7P44T",
			Area:       "Lombok Tengah",
			NamaBarang: "Thermometer Digital",
		},
		{
			// Spacer row with customer name and empty NamaBarang: should mark next item as new order
			Customer: "PKM UBUNG",
			Area:     "Lombok Tengah",
		},
		{
			NamaBarang: "Otoscope",
		},
		{
			// Standalone EP cell on next row: attaches EP to current order without splitting
			Customer:   "EP-01M7Y2H336VABHZWPFK8HG3H7V",
			NamaBarang: "Needle holder",
		},
	}

	items := normalizer.NormalizeRows(rawRows)
	orders := normalizer.GroupOrders(items)

	if len(orders) != 5 {
		t.Fatalf("expected 5 orders, got %d: %+v", len(orders), orders)
	}

	expected := []struct {
		itemCount   int
		orderNumber string
		firstItem   string
	}{
		{2, "", "Aquades 20 liter"},
		{2, "", "Alat Hb Mission"},
		{1, "EP-01M7XW2YMX447ZSK7CD3A59AG3", "Oxymeter Yuwell"},
		{1, "EP-01M7XXSE1GKST6RFCVJ7W7P44T", "Thermometer Digital"},
		{2, "EP-01M7Y2H336VABHZWPFK8HG3H7V", "Otoscope"},
	}

	for i, exp := range expected {
		got := orders[i]
		if len(got.Items) != exp.itemCount {
			t.Errorf("order[%d] expected %d items, got %d", i, exp.itemCount, len(got.Items))
		}
		if got.OrderNumber != exp.orderNumber {
			t.Errorf("order[%d] expected OrderNumber %q, got %q", i, exp.orderNumber, got.OrderNumber)
		}
		if len(got.Items) > 0 && got.Items[0].NamaBarang != exp.firstItem {
			t.Errorf("order[%d] expected first item %q, got %q", i, exp.firstItem, got.Items[0].NamaBarang)
		}
	}
}

func TestNormalizeRows_DateChangeResetsEmptyCustomerAndArea(t *testing.T) {
	rawRows := []model.RawOrderRow{
		{
			Tanggal:    "30/11/2026",
			Customer:   "PKM Marica (EP-01ABC)",
			Area:       "Lotim",
			NamaBarang: "Masker Hijab",
		},
		{
			NamaBarang: "Handscoon",
		},
		{
			Tanggal:    "03/12/2026",
			NamaBarang: "Plain 3ml",
		},
		{
			NamaBarang: "EDTA 3ml",
		},
	}

	items := normalizer.NormalizeRows(rawRows)
	if len(items) != 4 {
		t.Fatalf("expected 4 items, got %d", len(items))
	}
	if items[0].Customer != "PKM Marica" || items[1].Customer != "PKM Marica" {
		t.Fatalf("expected first two items to belong to PKM Marica, got %q, %q", items[0].Customer, items[1].Customer)
	}
	if items[2].Customer != "" || items[2].Area != "" || items[2].OrderNumber != "" {
		t.Fatalf("expected date change with empty customer to reset customer/area/orderNumber, got customer=%q area=%q order=%q",
			items[2].Customer, items[2].Area, items[2].OrderNumber)
	}
	if items[3].Customer != "" || items[3].Area != "" {
		t.Fatalf("expected subsequent row under new date to remain empty, got customer=%q area=%q",
			items[3].Customer, items[3].Area)
	}
}
