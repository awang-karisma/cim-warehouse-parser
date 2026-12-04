package storage_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/awang-karisma/warehouse-parser/internal/teststorage"
	"github.com/awang-karisma/warehouse-parser/pkg/accurate"
	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/storage"
)

func createSampleData() ([]model.NormalizedItem, []model.Order) {
	items := []model.NormalizedItem{
		{
			RowIndex:           2,
			Tanggal:            model.ParseDate("02/01/2026"),
			Customer:           "RS Narmada",
			Area:               "Lombok Barat",
			NamaBarang:         "Yellowtip",
			Jumlah:             "6",
			Satuan:             "SAK",
			TanggalPengiriman:  "02/01/2026",
			LeadTimePengiriman: "0",
			JumlahTerkirim:     "6",
			BelumTerkirim:      "0",
			StatusOrder:        "COMPLETED",
			StatusBarang:       "READY",
			Keterangan:         "Sudah Diterima",
			Catatan:            "Pengiriman aman",
		},
		{
			RowIndex:           3,
			Tanggal:            model.ParseDate("02/01/2026"),
			Customer:           "RS Narmada",
			Area:               "Lombok Barat",
			NamaBarang:         "Bluetip",
			Jumlah:             "4",
			Satuan:             "BOX",
			TanggalPengiriman:  "02/01/2026",
			LeadTimePengiriman: "0",
			JumlahTerkirim:     "4",
			BelumTerkirim:      "0",
			StatusOrder:        "COMPLETED",
			StatusBarang:       "READY",
			Keterangan:         "Sudah Diterima",
			Catatan:            "",
		},
		{
			RowIndex:           4,
			OrderNumber:        "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
			EcatalogNumber:     "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
			Tanggal:            model.ParseDate("03/01/2026"),
			Customer:           "RSUD Praya",
			Area:               "Lombok Tengah",
			NamaBarang:         "Needle 23G",
			Jumlah:             "10",
			Satuan:             "BOX",
			TanggalPengiriman:  "",
			LeadTimePengiriman: "",
			JumlahTerkirim:     "0",
			BelumTerkirim:      "10",
			StatusOrder:        "PENDING",
			StatusBarang:       "STOK KOSONG",
			Keterangan:         "Menunggu stok",
			Catatan:            "Prioritas",
		},
		{
			RowIndex:           5,
			Tanggal:            model.ParseDate("04/01/2026"),
			Customer:           "Klinik Surya",
			Area:               "Mataram",
			NamaBarang:         "Spuit 3cc",
			Jumlah:             "20",
			Satuan:             "BOX",
			TanggalPengiriman:  "05/01/2026",
			LeadTimePengiriman: "1",
			JumlahTerkirim:     "10",
			BelumTerkirim:      "10",
			StatusOrder:        "PARTIAL",
			StatusBarang:       "READY",
			Keterangan:         "Terkirim Sebagian",
			Catatan:            "",
		},
	}

	orders := []model.Order{
		{
			ID:       "ORD-0001",
			Tanggal:  model.ParseDate("02/01/2026"),
			Customer: "RS Narmada",
			Area:     "Lombok Barat",
			Items: []model.OrderItem{
				{
					RowIndex:           2,
					NamaBarang:         "Yellowtip",
					Jumlah:             "6",
					Satuan:             "SAK",
					TanggalPengiriman:  "02/01/2026",
					LeadTimePengiriman: "0",
					JumlahTerkirim:     "6",
					BelumTerkirim:      "0",
					StatusOrder:        "COMPLETED",
					StatusBarang:       "READY",
					Keterangan:         "Sudah Diterima",
					Catatan:            "Pengiriman aman",
				},
				{
					RowIndex:           3,
					NamaBarang:         "Bluetip",
					Jumlah:             "4",
					Satuan:             "BOX",
					TanggalPengiriman:  "02/01/2026",
					LeadTimePengiriman: "0",
					JumlahTerkirim:     "4",
					BelumTerkirim:      "0",
					StatusOrder:        "COMPLETED",
					StatusBarang:       "READY",
					Keterangan:         "Sudah Diterima",
					Catatan:            "",
				},
			},
		},
		{
			ID:             "ORD-0002",
			OrderNumber:    "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
			EcatalogNumber: "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
			Tanggal:        model.ParseDate("03/01/2026"),
			Customer:       "RSUD Praya",
			Area:           "Lombok Tengah",
			Items: []model.OrderItem{
				{
					RowIndex:           4,
					OrderNumber:        "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
					EcatalogNumber:     "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2",
					NamaBarang:         "Needle 23G",
					Jumlah:             "10",
					Satuan:             "BOX",
					TanggalPengiriman:  "",
					LeadTimePengiriman: "",
					JumlahTerkirim:     "0",
					BelumTerkirim:      "10",
					StatusOrder:        "PENDING",
					StatusBarang:       "STOK KOSONG",
					Keterangan:         "Menunggu stok",
					Catatan:            "Prioritas",
				},
			},
		},
		{
			ID:       "ORD-0003",
			Tanggal:  model.ParseDate("04/01/2026"),
			Customer: "Klinik Surya",
			Area:     "Mataram",
			Items: []model.OrderItem{
				{
					RowIndex:           5,
					NamaBarang:         "Spuit 3cc",
					Jumlah:             "20",
					Satuan:             "BOX",
					TanggalPengiriman:  "05/01/2026",
					LeadTimePengiriman: "1",
					JumlahTerkirim:     "10",
					BelumTerkirim:      "10",
					StatusOrder:        "PARTIAL",
					StatusBarang:       "READY",
					Keterangan:         "Terkirim Sebagian",
					Catatan:            "",
				},
			},
		},
	}

	return items, orders
}

func TestOpenSQLiteRejectsMemory(t *testing.T) {
	store, err := storage.Open(t.Context(), storage.Options{Driver: storage.SQLite, Path: ":memory:"})
	if err == nil {
		store.Close()
		t.Fatal("expected in-memory SQLite startup to fail")
	}
}

func TestOpenSQLiteInitializedFile(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "warehouse.db")

	store, err := teststorage.OpenSQLite(t, dbPath)
	if err != nil {
		t.Fatalf("failed to create file storage: %v", err)
	}
	defer store.Close()

	// Verify WAL mode
	var journalMode string
	if err := store.DB().QueryRow("PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("failed to query journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Errorf("expected journal_mode 'wal', got %q", journalMode)
	}

	// Verify DB file exists
	if _, err := os.Stat(dbPath); err != nil {
		t.Errorf("db file does not exist: %v", err)
	}
}

func TestSyncMirror_AndQueries(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	// Initial sync history should be empty
	lastSync, err := store.GetLastSync(ctx)
	if err != nil {
		t.Fatalf("unexpected error on empty sync_history: %v", err)
	}
	if lastSync != nil {
		t.Fatalf("expected nil sync record on fresh db, got %+v", lastSync)
	}

	items, orders := createSampleData()
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// Verify GetLastSync
	lastSync, err = store.GetLastSync(ctx)
	if err != nil {
		t.Fatalf("GetLastSync failed: %v", err)
	}
	if lastSync == nil {
		t.Fatal("expected non-nil last sync record")
	}
	if lastSync.Status != "SUCCESS" {
		t.Errorf("expected status 'SUCCESS', got %q", lastSync.Status)
	}
	if lastSync.OrdersCount != 3 {
		t.Errorf("expected 3 orders count, got %d", lastSync.OrdersCount)
	}
	if lastSync.ItemsCount != 4 {
		t.Errorf("expected 4 items count, got %d", lastSync.ItemsCount)
	}

	// Test GetStats
	stats, err := store.GetStats(ctx)
	if err != nil {
		t.Fatalf("GetStats failed: %v", err)
	}
	if stats.TotalOrders != 3 {
		t.Errorf("expected 3 total orders, got %d", stats.TotalOrders)
	}
	if stats.TotalItems != 4 {
		t.Errorf("expected 4 total items, got %d", stats.TotalItems)
	}
	if stats.UniqueCustomers != 3 {
		t.Errorf("expected 3 unique customers, got %d", stats.UniqueCustomers)
	}
	if stats.StatusCounts["COMPLETED"] != 2 {
		t.Errorf("expected 2 COMPLETED items, got %d", stats.StatusCounts["COMPLETED"])
	}
	if stats.StatusCounts["PENDING"] != 1 {
		t.Errorf("expected 1 PENDING item, got %d", stats.StatusCounts["PENDING"])
	}
	if stats.StatusCounts["PARTIAL"] != 1 {
		t.Errorf("expected 1 PARTIAL item, got %d", stats.StatusCounts["PARTIAL"])
	}

	// Test GetOrders - no filter
	allOrders, total, err := store.GetOrders(ctx, storage.OrderFilter{})
	if err != nil {
		t.Fatalf("GetOrders all failed: %v", err)
	}
	if total != 3 || len(allOrders) != 3 {
		t.Fatalf("expected 3 orders, got len=%d total=%d", len(allOrders), total)
	}

	// Test GetOrders - filter by Customer
	custOrders, total, err := store.GetOrders(ctx, storage.OrderFilter{Customer: "Narmada"})
	if err != nil {
		t.Fatalf("GetOrders customer failed: %v", err)
	}
	if total != 1 || len(custOrders) != 1 {
		t.Fatalf("expected 1 order for Narmada, got len=%d total=%d", len(custOrders), total)
	}
	if custOrders[0].Customer != "RS Narmada" {
		t.Errorf("expected RS Narmada, got %q", custOrders[0].Customer)
	}
	if len(custOrders[0].Items) != 2 {
		t.Errorf("expected 2 items in RS Narmada order, got %d", len(custOrders[0].Items))
	}

	// Test GetOrders - filter by Date
	dateOrders, total, err := store.GetOrders(ctx, storage.OrderFilter{Date: "03/01/2026"})
	if err != nil {
		t.Fatalf("GetOrders date failed: %v", err)
	}
	if total != 1 || len(dateOrders) != 1 {
		t.Fatalf("expected 1 order for date, got len=%d total=%d", len(dateOrders), total)
	}
	if dateOrders[0].ID != "ORD-0002" {
		t.Errorf("expected ORD-0002, got %q", dateOrders[0].ID)
	}

	// Test GetOrders - filter by Area
	areaOrders, total, err := store.GetOrders(ctx, storage.OrderFilter{Area: "Mataram"})
	if err != nil {
		t.Fatalf("GetOrders area failed: %v", err)
	}
	if total != 1 || len(areaOrders) != 1 {
		t.Fatalf("expected 1 order for Mataram, got len=%d total=%d", len(areaOrders), total)
	}

	// Test GetOrders - Pagination
	pagedOrders, total, err := store.GetOrders(ctx, storage.OrderFilter{Limit: 2, Offset: 1})
	if err != nil {
		t.Fatalf("GetOrders paged failed: %v", err)
	}
	if total != 3 {
		t.Errorf("expected total=3, got %d", total)
	}
	if len(pagedOrders) != 2 {
		t.Fatalf("expected 2 paged orders, got %d", len(pagedOrders))
	}
	if pagedOrders[0].ID != "ORD-0002" || pagedOrders[1].ID != "ORD-0001" {
		t.Errorf("unexpected paged order IDs: %v, %v", pagedOrders[0].ID, pagedOrders[1].ID)
	}

	// Test GetOrderByID
	ord, err := store.GetOrderByID(ctx, "ORD-0001")
	if err != nil {
		t.Fatalf("GetOrderByID failed: %v", err)
	}
	if ord.ID != "ORD-0001" || ord.Customer != "RS Narmada" {
		t.Errorf("unexpected order data: %+v", ord)
	}
	if len(ord.Items) != 2 {
		t.Fatalf("expected 2 items in order ORD-0001, got %d", len(ord.Items))
	}
	if ord.Items[0].NamaBarang != "Yellowtip" || ord.Items[1].NamaBarang != "Bluetip" {
		t.Errorf("unexpected order items: %+v", ord.Items)
	}

	// Test GetOrderByID - Not Found
	_, err = store.GetOrderByID(ctx, "ORD-9999")
	if err == nil {
		t.Fatal("expected error for non-existent order, got nil")
	}
	if !errors.Is(err, storage.ErrNotFound) || !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected missing order to wrap storage.ErrNotFound and sql.ErrNoRows, got: %v", err)
	}

	// Test GetItems - no filter
	allItems, total, err := store.GetItems(ctx, storage.ItemFilter{})
	if err != nil {
		t.Fatalf("GetItems all failed: %v", err)
	}
	if total != 4 || len(allItems) != 4 {
		t.Fatalf("expected 4 items, got len=%d total=%d", len(allItems), total)
	}

	// Test GetItems - filter by NamaBarang
	itemFilterNama, total, err := store.GetItems(ctx, storage.ItemFilter{NamaBarang: "Needle"})
	if err != nil {
		t.Fatalf("GetItems NamaBarang failed: %v", err)
	}
	if total != 1 || len(itemFilterNama) != 1 {
		t.Fatalf("expected 1 item, got %d", total)
	}
	if itemFilterNama[0].NamaBarang != "Needle 23G" {
		t.Errorf("expected Needle 23G, got %q", itemFilterNama[0].NamaBarang)
	}

	// Test GetItems - filter by StatusOrder
	itemFilterStatus, total, err := store.GetItems(ctx, storage.ItemFilter{StatusOrder: "COMPLETED"})
	if err != nil {
		t.Fatalf("GetItems StatusOrder failed: %v", err)
	}
	if total != 2 || len(itemFilterStatus) != 2 {
		t.Fatalf("expected 2 completed items, got %d", total)
	}

	// Test GetItems - pagination
	itemPaged, total, err := store.GetItems(ctx, storage.ItemFilter{Limit: 2, Offset: 2})
	if err != nil {
		t.Fatalf("GetItems pagination failed: %v", err)
	}
	if total != 4 {
		t.Errorf("expected total=4, got %d", total)
	}
	if len(itemPaged) != 2 {
		t.Fatalf("expected 2 items, got %d", len(itemPaged))
	}

	// Test GetOrderByID with OrderNumber / EcatalogNumber
	ordEP, err := store.GetOrderByID(ctx, "ORD-0002")
	if err != nil {
		t.Fatalf("GetOrderByID ORD-0002 failed: %v", err)
	}
	if ordEP.OrderNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" || ordEP.EcatalogNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" {
		t.Errorf("ORD-0002 unexpected order numbers: %+v", ordEP)
	}
	if len(ordEP.Items) != 1 || ordEP.Items[0].OrderNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" || ordEP.Items[0].EcatalogNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" {
		t.Errorf("ORD-0002 unexpected item order numbers: %+v", ordEP.Items)
	}

	// Test GetOrders - filter by OrderNumber
	epOrders, total, err := store.GetOrders(ctx, storage.OrderFilter{OrderNumber: "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2"})
	if err != nil {
		t.Fatalf("GetOrders OrderNumber failed: %v", err)
	}
	if total != 1 || len(epOrders) != 1 || epOrders[0].ID != "ORD-0002" {
		t.Fatalf("expected 1 order for OrderNumber filter, got len=%d total=%d", len(epOrders), total)
	}
	if epOrders[0].OrderNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" || epOrders[0].EcatalogNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" {
		t.Errorf("unexpected epOrders: %+v", epOrders[0])
	}

	// Test GetOrders - filter by EcatalogNumber
	ecatOrders, total, err := store.GetOrders(ctx, storage.OrderFilter{EcatalogNumber: "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2"})
	if err != nil {
		t.Fatalf("GetOrders EcatalogNumber failed: %v", err)
	}
	if total != 1 || len(ecatOrders) != 1 || ecatOrders[0].ID != "ORD-0002" {
		t.Fatalf("expected 1 order for EcatalogNumber filter, got len=%d total=%d", len(ecatOrders), total)
	}

	// Test GetItems - filter by OrderNumber
	epItems, total, err := store.GetItems(ctx, storage.ItemFilter{OrderNumber: "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2"})
	if err != nil {
		t.Fatalf("GetItems OrderNumber failed: %v", err)
	}
	if total != 1 || len(epItems) != 1 || epItems[0].NamaBarang != "Needle 23G" {
		t.Fatalf("expected 1 item for OrderNumber filter, got len=%d total=%d", len(epItems), total)
	}
	if epItems[0].OrderNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" || epItems[0].EcatalogNumber != "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2" {
		t.Errorf("unexpected epItems: %+v", epItems[0])
	}

	// Test GetItems - filter by EcatalogNumber
	ecatItems, total, err := store.GetItems(ctx, storage.ItemFilter{EcatalogNumber: "EP-01KPSBM6ANVBV1MMJ2G8QYDDD2"})
	if err != nil {
		t.Fatalf("GetItems EcatalogNumber failed: %v", err)
	}
	if total != 1 || len(ecatItems) != 1 || ecatItems[0].NamaBarang != "Needle 23G" {
		t.Fatalf("expected 1 item for EcatalogNumber filter, got len=%d total=%d", len(ecatItems), total)
	}
}

func TestSyncMirror_AtomicRollback(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	items, orders := createSampleData()
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("initial SyncMirror failed: %v", err)
	}

	// Verify initial count
	initialOrders, initialCount, err := store.GetOrders(ctx, storage.OrderFilter{})
	if err != nil || initialCount != 3 {
		t.Fatalf("expected 3 initial orders, got %d, err: %v", initialCount, err)
	}

	// Create invalid payload with duplicate primary key order ID to induce a SQL error
	invalidOrders := []model.Order{
		{
			ID:       "ORD-DUPE",
			Customer: "Cust 1",
			Tanggal:  model.ParseDate("01/01/2026"),
		},
		{
			ID:       "ORD-DUPE", // Duplicate primary key
			Customer: "Cust 2",
			Tanggal:  model.ParseDate("01/01/2026"),
		},
	}
	invalidItems := []model.NormalizedItem{
		{RowIndex: 10, Customer: "Cust 1", NamaBarang: "Item 1"},
	}

	err = store.SyncMirror(ctx, invalidItems, invalidOrders)
	if err == nil {
		t.Fatal("expected SyncMirror to fail on duplicate primary key, but it succeeded")
	}

	// Verify atomic rollback: previous data must remain completely intact
	afterOrders, afterCount, err := store.GetOrders(ctx, storage.OrderFilter{})
	if err != nil {
		t.Fatalf("GetOrders after rollback failed: %v", err)
	}
	if afterCount != initialCount {
		t.Fatalf("atomic rollback violated: expected %d orders, got %d", initialCount, afterCount)
	}
	for i := range initialOrders {
		if afterOrders[i].ID != initialOrders[i].ID {
			t.Errorf("order %d ID mismatch: expected %q, got %q", i, initialOrders[i].ID, afterOrders[i].ID)
		}
	}

	// Verify items count is also intact
	_, itemCount, err := store.GetItems(ctx, storage.ItemFilter{})
	if err != nil || itemCount != len(items) {
		t.Fatalf("expected %d items intact, got %d, err: %v", len(items), itemCount, err)
	}
}

func TestSyncMirror_MirrorOverwritesPrevious(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	items, orders := createSampleData()
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("first SyncMirror failed: %v", err)
	}

	// Now sync a completely new snapshot with 1 order and 1 item
	newItems := []model.NormalizedItem{
		{
			RowIndex:   2,
			Tanggal:    model.ParseDate("10/01/2026"),
			Customer:   "RS Baru",
			Area:       "Denpasar",
			NamaBarang: "Alkohol 70%",
			Jumlah:     "5",
			Satuan:     "JERIGEN",
		},
	}
	newOrders := []model.Order{
		{
			ID:       "ORD-0099",
			Tanggal:  model.ParseDate("10/01/2026"),
			Customer: "RS Baru",
			Area:     "Denpasar",
			Items: []model.OrderItem{
				{RowIndex: 2, NamaBarang: "Alkohol 70%", Jumlah: "5", Satuan: "JERIGEN"},
			},
		},
	}

	if err := store.SyncMirror(ctx, newItems, newOrders); err != nil {
		t.Fatalf("second SyncMirror failed: %v", err)
	}

	ordersResult, total, err := store.GetOrders(ctx, storage.OrderFilter{})
	if err != nil {
		t.Fatalf("GetOrders failed: %v", err)
	}
	if total != 1 || len(ordersResult) != 1 {
		t.Fatalf("expected exactly 1 mirrored order, got %d", total)
	}
	if ordersResult[0].ID != "ORD-0099" {
		t.Errorf("expected ORD-0099, got %q", ordersResult[0].ID)
	}

	itemsResult, totalItems, err := store.GetItems(ctx, storage.ItemFilter{})
	if err != nil {
		t.Fatalf("GetItems failed: %v", err)
	}
	if totalItems != 1 || len(itemsResult) != 1 {
		t.Fatalf("expected exactly 1 mirrored item, got %d", totalItems)
	}
	if itemsResult[0].Customer != "RS Baru" {
		t.Errorf("expected RS Baru, got %q", itemsResult[0].Customer)
	}
}

func TestRecordSync(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	errMsg := "connection timeout to Google Sheets API"
	if err := store.RecordSync(ctx, "ERROR", 0, 0, errMsg, 120); err != nil {
		t.Fatalf("RecordSync failed: %v", err)
	}

	rec, err := store.GetLastSync(ctx)
	if err != nil {
		t.Fatalf("GetLastSync failed: %v", err)
	}
	if rec == nil {
		t.Fatal("expected non-nil sync record")
	}
	if rec.Status != "ERROR" {
		t.Errorf("expected status 'ERROR', got %q", rec.Status)
	}
	if rec.ErrorMessage != errMsg {
		t.Errorf("expected error message %q, got %q", errMsg, rec.ErrorMessage)
	}
}

func TestHasSynced(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	synced, err := store.HasSynced(ctx)
	if err != nil {
		t.Fatalf("HasSynced failed on empty db: %v", err)
	}
	if synced {
		t.Error("expected HasSynced to be false on empty database")
	}

	// Record an ERROR sync - should still return false
	if err := store.RecordSync(ctx, "ERROR", 0, 0, "failed", 50); err != nil {
		t.Fatalf("RecordSync ERROR failed: %v", err)
	}
	synced, err = store.HasSynced(ctx)
	if err != nil {
		t.Fatalf("HasSynced failed after error sync: %v", err)
	}
	if synced {
		t.Error("expected HasSynced to be false after error sync")
	}

	// Record a SUCCESS sync
	if err := store.RecordSync(ctx, "SUCCESS", 10, 5, "", 200); err != nil {
		t.Fatalf("RecordSync SUCCESS failed: %v", err)
	}
	synced, err = store.HasSynced(ctx)
	if err != nil {
		t.Fatalf("HasSynced failed after success sync: %v", err)
	}
	if !synced {
		t.Error("expected HasSynced to be true after successful sync")
	}
}

func TestGetSyncHistory(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	// Empty
	records, total, err := store.GetSyncHistory(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetSyncHistory failed: %v", err)
	}
	if total != 0 || len(records) != 0 {
		t.Fatalf("expected 0 records, got %d (total %d)", len(records), total)
	}

	// Insert 3 records
	_ = store.RecordSync(ctx, "SUCCESS", 5, 2, "", 100)
	_ = store.RecordSync(ctx, "ERROR", 0, 0, "fail", 50)
	_ = store.RecordSync(ctx, "SUCCESS", 10, 4, "", 150)

	records, total, err = store.GetSyncHistory(ctx, 2, 0)
	if err != nil {
		t.Fatalf("GetSyncHistory failed: %v", err)
	}
	if total != 3 {
		t.Fatalf("expected total 3, got %d", total)
	}
	if len(records) != 2 {
		t.Fatalf("expected 2 records, got %d", len(records))
	}
	if records[0].DurationMs != 150 {
		t.Fatalf("expected duration 150 on latest record, got %d", records[0].DurationMs)
	}

	// Offset
	records, total, err = store.GetSyncHistory(ctx, 2, 2)
	if err != nil {
		t.Fatalf("GetSyncHistory with offset failed: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 record at offset 2, got %d", len(records))
	}
}

func TestGetCustomersAndAreas(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	items, orders := createSampleData()
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// Test GetCustomers
	custs, total, err := store.GetCustomers(ctx, "", "", 10, 0)
	if err != nil {
		t.Fatalf("GetCustomers failed: %v", err)
	}
	if total < 2 || len(custs) < 2 {
		t.Fatalf("expected at least 2 customers, got %d (total %d)", len(custs), total)
	}

	// Search customer
	custsSearch, totalSearch, err := store.GetCustomers(ctx, "Narmada", "", 10, 0)
	if err != nil {
		t.Fatalf("GetCustomers search failed: %v", err)
	}
	if totalSearch != 1 || custsSearch[0].Name != "RS Narmada" {
		t.Fatalf("expected 1 customer RS Narmada, got %d", totalSearch)
	}
	if custsSearch[0].TotalItems == 0 {
		t.Errorf("expected positive total items for customer")
	}

	// Test GetAreas
	areas, err := store.GetAreas(ctx)
	if err != nil {
		t.Fatalf("GetAreas failed: %v", err)
	}
	if len(areas) == 0 {
		t.Fatalf("expected areas, got 0")
	}
	if areas[0].Name == "" {
		t.Errorf("expected non-empty area name")
	}
	if areas[0].TotalOrders == 0 {
		t.Errorf("expected positive total orders for area")
	}
}

func TestSearchAll(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	items, orders := createSampleData()
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// Search by item name
	res, err := store.SearchAll(ctx, "Yellowtip", storage.SearchAllCategories, 10)
	if err != nil {
		t.Fatalf("SearchAll failed: %v", err)
	}
	if res.Items.Total == 0 {
		t.Errorf("expected at least 1 item matching Yellowtip")
	}
	if res.Orders.Total == 0 {
		t.Errorf("expected at least 1 order matching Yellowtip item")
	}

	// Search by customer name
	resCust, err := store.SearchAll(ctx, "Narmada", storage.SearchCustomersCategory, 10)
	if err != nil {
		t.Fatalf("SearchAll customers failed: %v", err)
	}
	if resCust.Customers.Total != 1 {
		t.Errorf("expected 1 customer matching Narmada, got %d", resCust.Customers.Total)
	}
	if resCust.Orders.Total != 0 || resCust.Items.Total != 0 || resCust.Orders.Results == nil || resCust.Items.Results == nil ||
		len(resCust.Orders.Results) != 0 || len(resCust.Items.Results) != 0 {
		t.Fatalf("excluded categories must retain empty arrays and zero totals: %+v", resCust)
	}
}

func TestGetOrders_StatusFilter(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	items, orders := createSampleData()
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	ordersCompleted, total, err := store.GetOrders(ctx, storage.OrderFilter{Status: "COMPLETED"})
	if err != nil {
		t.Fatalf("GetOrders with status filter failed: %v", err)
	}
	if total == 0 || len(ordersCompleted) == 0 {
		t.Fatalf("expected orders with COMPLETED status, got 0")
	}

	// Filter with non-existent status
	ordersNone, totalNone, err := store.GetOrders(ctx, storage.OrderFilter{Status: "NON_EXISTENT_STATUS"})
	if err != nil {
		t.Fatalf("GetOrders with non-existent status failed: %v", err)
	}
	if totalNone != 0 || len(ordersNone) != 0 {
		t.Fatalf("expected 0 orders, got %d", totalNone)
	}
}

func TestGetOrders_CancellationStatusFilter(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	items := []model.NormalizedItem{
		// Mixed order items (ORD-MIXED): 1 BATAL, 1 SELESAI
		{
			RowIndex:    2,
			Tanggal:     model.ParseDate("01/02/2026"),
			Customer:    "Customer Mixed",
			Area:        "Mataram",
			NamaBarang:  "Barang 1",
			Jumlah:      "10",
			Satuan:      "BOX",
			StatusOrder: "BATAL",
		},
		{
			RowIndex:    3,
			Tanggal:     model.ParseDate("01/02/2026"),
			Customer:    "Customer Mixed",
			Area:        "Mataram",
			NamaBarang:  "Barang 2",
			Jumlah:      "5",
			Satuan:      "BOX",
			StatusOrder: "SELESAI",
		},
		// All-cancelled order items (ORD-ALL-CANCELLED): 1 BATAL, 1 CANCEL
		{
			RowIndex:    4,
			Tanggal:     model.ParseDate("02/02/2026"),
			Customer:    "Customer Cancelled",
			Area:        "Lombok Barat",
			NamaBarang:  "Barang 3",
			Jumlah:      "8",
			Satuan:      "BOX",
			StatusOrder: "BATAL",
		},
		{
			RowIndex:    5,
			Tanggal:     model.ParseDate("02/02/2026"),
			Customer:    "Customer Cancelled",
			Area:        "Lombok Barat",
			NamaBarang:  "Barang 4",
			Jumlah:      "12",
			Satuan:      "BOX",
			StatusOrder: "CANCEL",
		},
		// Active completed order items (ORD-ACTIVE): 1 SELESAI
		{
			RowIndex:    6,
			Tanggal:     model.ParseDate("03/02/2026"),
			Customer:    "Customer Active",
			Area:        "Lombok Tengah",
			NamaBarang:  "Barang 5",
			Jumlah:      "15",
			Satuan:      "BOX",
			StatusOrder: "SELESAI",
		},
	}

	orders := []model.Order{
		{
			ID:       "ORD-MIXED",
			Tanggal:  model.ParseDate("01/02/2026"),
			Customer: "Customer Mixed",
			Area:     "Mataram",
			Items: []model.OrderItem{
				{
					RowIndex:    2,
					NamaBarang:  "Barang 1",
					Jumlah:      "10",
					Satuan:      "BOX",
					StatusOrder: "BATAL",
				},
				{
					RowIndex:    3,
					NamaBarang:  "Barang 2",
					Jumlah:      "5",
					Satuan:      "BOX",
					StatusOrder: "SELESAI",
				},
			},
		},
		{
			ID:       "ORD-ALL-CANCELLED",
			Tanggal:  model.ParseDate("02/02/2026"),
			Customer: "Customer Cancelled",
			Area:     "Lombok Barat",
			Items: []model.OrderItem{
				{
					RowIndex:    4,
					NamaBarang:  "Barang 3",
					Jumlah:      "8",
					Satuan:      "BOX",
					StatusOrder: "BATAL",
				},
				{
					RowIndex:    5,
					NamaBarang:  "Barang 4",
					Jumlah:      "12",
					Satuan:      "BOX",
					StatusOrder: "CANCEL",
				},
			},
		},
		{
			ID:       "ORD-ACTIVE",
			Tanggal:  model.ParseDate("03/02/2026"),
			Customer: "Customer Active",
			Area:     "Lombok Tengah",
			Items: []model.OrderItem{
				{
					RowIndex:    6,
					NamaBarang:  "Barang 5",
					Jumlah:      "15",
					Satuan:      "BOX",
					StatusOrder: "SELESAI",
				},
			},
		},
	}

	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// 1. Unfiltered query must retrieve all orders including mixed order
	allOrders, totalAll, err := store.GetOrders(ctx, storage.OrderFilter{})
	if err != nil {
		t.Fatalf("GetOrders all failed: %v", err)
	}
	if totalAll != 3 || len(allOrders) != 3 {
		t.Fatalf("expected 3 orders without filter, got total=%d len=%d", totalAll, len(allOrders))
	}
	foundMixed := false
	for _, ord := range allOrders {
		if ord.ID == "ORD-MIXED" {
			foundMixed = true
			break
		}
	}
	if !foundMixed {
		t.Errorf("expected ORD-MIXED to be retrievable without filter")
	}

	// 2. Filter by BATAL must only return the all-cancelled order
	batalOrders, totalBatal, err := store.GetOrders(ctx, storage.OrderFilter{Status: "BATAL"})
	if err != nil {
		t.Fatalf("GetOrders BATAL failed: %v", err)
	}
	if totalBatal != 1 || len(batalOrders) != 1 {
		t.Fatalf("expected exactly 1 order for BATAL filter, got total=%d len=%d", totalBatal, len(batalOrders))
	}
	if batalOrders[0].ID != "ORD-ALL-CANCELLED" {
		t.Errorf("expected ORD-ALL-CANCELLED, got %q", batalOrders[0].ID)
	}

	// 3. Case-insensitive and trimmed filter check
	ciOrders, totalCI, err := store.GetOrders(ctx, storage.OrderFilter{Status: "  batal  "})
	if err != nil {
		t.Fatalf("GetOrders '  batal  ' failed: %v", err)
	}
	if totalCI != 1 || len(ciOrders) != 1 || ciOrders[0].ID != "ORD-ALL-CANCELLED" {
		t.Errorf("expected 1 order with ID ORD-ALL-CANCELLED for '  batal  ', got total=%d", totalCI)
	}

	// 4. Non-cancellation status (SELESAI) preserves any-matching-item semantics
	selesaiOrders, totalSelesai, err := store.GetOrders(ctx, storage.OrderFilter{Status: "SELESAI"})
	if err != nil {
		t.Fatalf("GetOrders SELESAI failed: %v", err)
	}
	if totalSelesai != 2 || len(selesaiOrders) != 2 {
		t.Fatalf("expected 2 orders with SELESAI status, got total=%d len=%d", totalSelesai, len(selesaiOrders))
	}
}

func TestGetTableStats(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	items, orders := createSampleData()
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	stats, err := store.GetTableStats(ctx)
	if err != nil {
		t.Fatalf("GetTableStats failed: %v", err)
	}
	if stats["orders"].RowCount != len(orders) {
		t.Errorf("expected %d orders, got %d", len(orders), stats["orders"].RowCount)
	}
	if stats["items"].RowCount != len(items) {
		t.Errorf("expected %d items, got %d", len(items), stats["items"].RowCount)
	}
	if stats["sync_history"].RowCount != 1 {
		t.Errorf("expected 1 sync_history record, got %d", stats["sync_history"].RowCount)
	}
}

func TestStorage_AreaNormalizationAndCaseInsensitiveQuery(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	items := []model.NormalizedItem{
		{
			RowIndex:    2,
			Customer:    "RSUD Bima",
			Area:        "BIMA",
			NamaBarang:  "Alat Suntik",
			StatusOrder: "COMPLETED",
		},
		{
			RowIndex:    3,
			Customer:    "RS Selong",
			Area:        "Lombok TIMUR",
			NamaBarang:  "Infus",
			StatusOrder: "COMPLETED",
		},
	}
	orders := []model.Order{
		{
			ID:       "ORD-0001",
			Customer: "RSUD Bima",
			Area:     "BIMA",
			Items: []model.OrderItem{
				{RowIndex: 2, NamaBarang: "Alat Suntik", StatusOrder: "COMPLETED"},
			},
		},
		{
			ID:       "ORD-0002",
			Customer: "RS Selong",
			Area:     "Lombok TIMUR",
			Items: []model.OrderItem{
				{RowIndex: 3, NamaBarang: "Infus", StatusOrder: "COMPLETED"},
			},
		},
	}

	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// Verify stored areas were normalized upon sync
	ord1, err := store.GetOrderByID(ctx, "ORD-0001")
	if err != nil {
		t.Fatalf("GetOrderByID failed: %v", err)
	}
	if ord1.Area != "Bima" {
		t.Errorf("expected stored area 'Bima', got %q", ord1.Area)
	}

	ord2, err := store.GetOrderByID(ctx, "ORD-0002")
	if err != nil {
		t.Fatalf("GetOrderByID failed: %v", err)
	}
	if ord2.Area != "Lombok Timur" {
		t.Errorf("expected stored area 'Lombok Timur', got %q", ord2.Area)
	}

	// Test querying by various case variations of "Bima"
	bimaQueries := []string{"bima", "BIMA", "Bima", "  bima  ", "Bima "}
	for _, q := range bimaQueries {
		res, total, err := store.GetOrders(ctx, storage.OrderFilter{Area: q})
		if err != nil {
			t.Fatalf("GetOrders failed for query %q: %v", q, err)
		}
		if total != 1 || len(res) != 1 {
			t.Errorf("query %q: expected 1 order, got total=%d len=%d", q, total, len(res))
		} else if res[0].ID != "ORD-0001" {
			t.Errorf("query %q: expected ORD-0001, got %s", q, res[0].ID)
		}
	}

	// Test querying by various variations of "Lombok Timur"
	ltQueries := []string{"lombok timur", "LOMBOK TIMUR", "Lombok Timur", "Lombok TIMUR", "  Lombok Timur  ", "lotim"}
	for _, q := range ltQueries {
		res, total, err := store.GetOrders(ctx, storage.OrderFilter{Area: q})
		if err != nil {
			t.Fatalf("GetOrders failed for query %q: %v", q, err)
		}
		if total != 1 || len(res) != 1 {
			t.Errorf("query %q: expected 1 order, got total=%d len=%d", q, total, len(res))
		} else if res[0].ID != "ORD-0002" {
			t.Errorf("query %q: expected ORD-0002, got %s", q, res[0].ID)
		}
	}

	// Test GetCustomers with area filter variations
	custs, cTotal, err := store.GetCustomers(ctx, "", "bima", 10, 0)
	if err != nil {
		t.Fatalf("GetCustomers failed: %v", err)
	}
	if cTotal != 1 || len(custs) != 1 || custs[0].Name != "RSUD Bima" {
		t.Errorf("expected 1 customer RSUD Bima, got total=%d len=%d", cTotal, len(custs))
	}

	// Test GetAreas grouping
	areas, err := store.GetAreas(ctx)
	if err != nil {
		t.Fatalf("GetAreas failed: %v", err)
	}
	if len(areas) != 2 {
		t.Errorf("expected 2 distinct areas, got %d", len(areas))
	}
}

func TestStorage_CustomerAliases(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create memory store: %v", err)
	}
	defer store.Close()

	// 1. Validation checks on SetCustomerAlias
	if err := store.SetCustomerAlias(ctx, "", "RS PKU", "Lombok Barat"); err == nil {
		t.Errorf("expected error for empty alias")
	}
	if err := store.SetCustomerAlias(ctx, "RS PKU", "", "Lombok Barat"); err == nil {
		t.Errorf("expected error for empty canonical")
	}
	if err := store.SetCustomerAlias(ctx, "RS PKU", "RS PKU", "Lombok Barat"); err == nil {
		t.Errorf("expected error when alias exactly equals canonical")
	}
	if err := store.SetCustomerAlias(ctx, "RSUD NARMADA", "RSUD Narmada", ""); err != nil {
		t.Fatalf("expected case-only alias to succeed: %v", err)
	}

	// 2. Set aliases with linked area
	if err := store.SetCustomerAlias(ctx, "PKU Muhammadiyah Hospital", "RS PKU Muhammadiyah", "Lombok Barat"); err != nil {
		t.Fatalf("SetCustomerAlias failed: %v", err)
	}
	if err := store.SetCustomerAlias(ctx, "PKU Muhammadiyah", "RS PKU Muhammadiyah", "Lombok Barat"); err != nil {
		t.Fatalf("SetCustomerAlias failed: %v", err)
	}
	// Another canonical customer
	if err := store.SetCustomerAlias(ctx, "RSUD Tripat", "RSUD Patut Patuh Patju", "Lombok Barat"); err != nil {
		t.Fatalf("SetCustomerAlias failed: %v", err)
	}

	// 3. GetCustomerAliases
	aliasesMap, err := store.GetCustomerAliases(ctx)
	if err != nil {
		t.Fatalf("GetCustomerAliases failed: %v", err)
	}
	if len(aliasesMap) == 0 {
		t.Fatalf("expected aliases in map, got empty")
	}
	pkuEntry, ok := aliasesMap["pku muhammadiyah hospital"]
	if !ok || pkuEntry.Canonical != "RS PKU Muhammadiyah" || pkuEntry.Area != "Lombok Barat" {
		t.Errorf("unexpected entry for pku muhammadiyah hospital: %+v", pkuEntry)
	}

	// 4. GetCustomerAliasesGrouped
	groups, err := store.GetCustomerAliasesGrouped(ctx)
	if err != nil {
		t.Fatalf("GetCustomerAliasesGrouped failed: %v", err)
	}
	if len(groups) != 3 {
		t.Fatalf("expected 3 groups, got %d", len(groups))
	}
	var pkuGroup *storage.CustomerAliasGroup
	for i := range groups {
		if groups[i].Canonical == "RS PKU Muhammadiyah" {
			pkuGroup = &groups[i]
			break
		}
	}
	if pkuGroup == nil || len(pkuGroup.Aliases) != 2 || pkuGroup.Area != "Lombok Barat" {
		t.Errorf("expected RS PKU Muhammadiyah group with 2 aliases and area 'Lombok Barat', got %+v", pkuGroup)
	}

	// 5. Test customerMatchPatterns via GetOrders, GetItems, GetCustomers, and SearchAll
	items := []model.NormalizedItem{
		{
			RowIndex:    2,
			Tanggal:     model.ParseDate("01/01/2026"),
			Customer:    "RS PKU Muhammadiyah",
			Area:        "Lombok Barat",
			NamaBarang:  "Alcohol Swab",
			Jumlah:      "10",
			StatusOrder: "SELESAI",
		},
	}
	orders := []model.Order{
		{
			ID:       "ORD-PKU-1",
			Tanggal:  model.ParseDate("01/01/2026"),
			Customer: "RS PKU Muhammadiyah",
			Area:     "Lombok Barat",
			Items: []model.OrderItem{
				{RowIndex: 2, NamaBarang: "Alcohol Swab", Jumlah: "10", StatusOrder: "SELESAI"},
			},
		},
	}
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// Query by alias variant
	matchedOrders, totalOrd, err := store.GetOrders(ctx, storage.OrderFilter{Customer: "PKU Muhammadiyah Hospital"})
	if err != nil {
		t.Fatalf("GetOrders failed: %v", err)
	}
	if totalOrd != 1 || len(matchedOrders) != 1 || matchedOrders[0].Customer != "RS PKU Muhammadiyah" {
		t.Errorf("expected 1 order with canonical customer, got total=%d orders=%+v", totalOrd, matchedOrders)
	}

	matchedItems, totalItems, err := store.GetItems(ctx, storage.ItemFilter{Customer: "PKU Muhammadiyah"})
	if err != nil {
		t.Fatalf("GetItems failed: %v", err)
	}
	if totalItems != 1 || len(matchedItems) != 1 || matchedItems[0].Customer != "RS PKU Muhammadiyah" {
		t.Errorf("expected 1 item with canonical customer, got total=%d items=%+v", totalItems, matchedItems)
	}

	custs, totalCusts, err := store.GetCustomers(ctx, "Hospital", "", 10, 0)
	if err != nil {
		t.Fatalf("GetCustomers failed: %v", err)
	}
	if totalCusts != 1 || len(custs) != 1 || custs[0].Name != "RS PKU Muhammadiyah" {
		t.Errorf("expected 1 customer RS PKU Muhammadiyah, got total=%d custs=%+v", totalCusts, custs)
	}

	searchRes, err := store.SearchAll(ctx, "PKU Muhammadiyah", storage.SearchAllCategories, 10)
	if err != nil {
		t.Fatalf("SearchAll failed: %v", err)
	}
	if searchRes.Orders.Total != 1 || searchRes.Items.Total != 1 || searchRes.Customers.Total != 1 {
		t.Errorf("expected search matches across orders/items/customers, got orders=%d items=%d custs=%d",
			searchRes.Orders.Total, searchRes.Items.Total, searchRes.Customers.Total)
	}

	// 6. DeleteCustomerAlias
	if err := store.DeleteCustomerAlias(ctx, "PKU Muhammadiyah Hospital"); err != nil {
		t.Fatalf("DeleteCustomerAlias failed: %v", err)
	}
	groupsAfter, err := store.GetCustomerAliasesGrouped(ctx)
	if err != nil {
		t.Fatalf("GetCustomerAliasesGrouped failed: %v", err)
	}
	for _, g := range groupsAfter {
		if g.Canonical == "RS PKU Muhammadiyah" {
			if len(g.Aliases) != 1 || g.Aliases[0] != "PKU Muhammadiyah" {
				t.Errorf("expected 1 remaining alias after delete, got %+v", g.Aliases)
			}
		}
	}
}

func TestStorage_SetCustomerAliasCanonicalizesExistingRows(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create memory store: %v", err)
	}
	defer store.Close()

	items := []model.NormalizedItem{
		{RowIndex: 1, Customer: "RSUD NARMADA", NamaBarang: "Item 1", StatusOrder: "SELESAI"},
		{RowIndex: 2, Customer: "RSUD Narmada", Area: "Lombok Barat", NamaBarang: "Item 2", StatusOrder: "PENDING"},
	}
	orders := []model.Order{
		{ID: "alias-order", Customer: "RSUD NARMADA", Items: []model.OrderItem{{RowIndex: 1}}},
		{ID: "canonical-order", Customer: "RSUD Narmada", Area: "Lombok Barat", Items: []model.OrderItem{{RowIndex: 2}}},
	}
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}
	if err := store.SetCustomerAlias(ctx, "RSUD NARMADA", "RSUD Narmada", ""); err != nil {
		t.Fatalf("SetCustomerAlias failed: %v", err)
	}

	customers, total, err := store.GetCustomers(ctx, "", "", 10, 0)
	if err != nil {
		t.Fatalf("GetCustomers failed: %v", err)
	}
	if total != 1 || len(customers) != 1 || customers[0].Name != "RSUD Narmada" || customers[0].TotalOrders != 2 || customers[0].TotalItems != 2 {
		t.Fatalf("expected one canonical customer with 2 orders and items, total=%d customers=%+v", total, customers)
	}
	if customers[0].StatusCounts["SELESAI"] != 1 || customers[0].StatusCounts["PENDING"] != 1 {
		t.Errorf("expected status counts merged under canonical customer, got %+v", customers[0].StatusCounts)
	}

	gotOrders, orderCount, err := store.GetOrders(ctx, storage.OrderFilter{Customer: "RSUD NARMADA"})
	if err != nil {
		t.Fatalf("GetOrders failed: %v", err)
	}
	if orderCount != 2 || len(gotOrders) != 2 {
		t.Fatalf("expected alias search to return both orders, total=%d orders=%+v", orderCount, gotOrders)
	}
	for _, order := range gotOrders {
		if order.Customer != "RSUD Narmada" || order.Area != "Lombok Barat" {
			t.Errorf("expected canonical customer and retained area, got %+v", order)
		}
	}
	gotItems, itemCount, err := store.GetItems(ctx, storage.ItemFilter{Customer: "RSUD NARMADA"})
	if err != nil {
		t.Fatalf("GetItems failed: %v", err)
	}
	if itemCount != 2 || len(gotItems) != 2 {
		t.Fatalf("expected alias search to return both items, total=%d items=%+v", itemCount, gotItems)
	}
	for _, item := range gotItems {
		if item.Customer != "RSUD Narmada" || item.Area != "Lombok Barat" {
			t.Errorf("expected canonical customer and inherited area, got %+v", item)
		}
	}
}
func TestStorage_DeliveriesSyncAndQuery(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create memory store: %v", err)
	}
	defer store.Close()

	// 1. Sync one item with split shipments: "07/01/2026 (3), 03/02/2026 (1)"
	// and another with plain date "05/01/2026", and another with blank date
	items := []model.NormalizedItem{
		{
			RowIndex:          2,
			Tanggal:           model.ParseDate("02/01/2026"),
			Customer:          "RSUD Provinsi NTB",
			Area:              "Mataram",
			NamaBarang:        "Needle 23G",
			Jumlah:            "4",
			Satuan:            "BOX",
			TanggalPengiriman: "07/01/2026 (3), 03/02/2026 (1)",
			JumlahTerkirim:    "4",
			BelumTerkirim:     "0",
			StatusOrder:       "SELESAI",
		},
		{
			RowIndex:          3,
			Tanggal:           model.ParseDate("02/01/2026"),
			Customer:          "RSUD Provinsi NTB",
			Area:              "Mataram",
			NamaBarang:        "Spuit 3cc",
			Jumlah:            "10",
			Satuan:            "BOX",
			TanggalPengiriman: "05/01/2026",
			JumlahTerkirim:    "10",
			BelumTerkirim:     "0",
			StatusOrder:       "SELESAI",
		},
		{
			RowIndex:          4,
			Tanggal:           model.ParseDate("02/01/2026"),
			Customer:          "RSUD Provinsi NTB",
			Area:              "Mataram",
			NamaBarang:        "Spuit 5cc",
			Jumlah:            "5",
			Satuan:            "BOX",
			TanggalPengiriman: "", // blank date -> 0 delivery rows
			JumlahTerkirim:    "0",
			BelumTerkirim:     "5",
			StatusOrder:       "PENDING",
		},
	}

	orders := []model.Order{
		{
			ID:       "ORD-DEL-1",
			Tanggal:  model.ParseDate("02/01/2026"),
			Customer: "RSUD Provinsi NTB",
			Area:     "Mataram",
			Items: []model.OrderItem{
				{RowIndex: 2, NamaBarang: "Needle 23G", Jumlah: "4", TanggalPengiriman: items[0].TanggalPengiriman},
				{RowIndex: 3, NamaBarang: "Spuit 3cc", Jumlah: "10", TanggalPengiriman: items[1].TanggalPengiriman},
				{RowIndex: 4, NamaBarang: "Spuit 5cc", Jumlah: "5", TanggalPengiriman: ""},
			},
		},
	}

	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// Verify original item table has 3 rows with unchanged date strings
	storedItems, totalItems, err := store.GetItems(ctx, storage.ItemFilter{Sort: "row_index", Order: "asc"})
	if err != nil || totalItems != 3 {
		t.Fatalf("expected 3 items, got %d (err: %v)", totalItems, err)
	}
	if storedItems[0].TanggalPengiriman != "07/01/2026 (3), 03/02/2026 (1)" {
		t.Errorf("original item tanggal_pengiriman altered: %s", storedItems[0].TanggalPengiriman)
	}

	// Verify deliveries: split item produced 2 rows, single date produced 1 row, blank produced 0. Total = 3
	deliveries, totalDel, err := store.GetDeliveries(ctx, storage.DeliveryFilter{Sort: "date", Order: "asc"})
	if err != nil {
		t.Fatalf("GetDeliveries failed: %v", err)
	}
	if totalDel != 3 || len(deliveries) != 3 {
		t.Fatalf("expected 3 delivery records, got total=%d len=%d", totalDel, len(deliveries))
	}

	// Check ordering and properties
	// Item with split shipments should have shipment_count = 2
	var needleDeliveries []storage.DeliveryItem
	for _, d := range deliveries {
		if d.Item.NamaBarang == "Needle 23G" {
			needleDeliveries = append(needleDeliveries, d)
		}
	}
	if len(needleDeliveries) != 2 {
		t.Fatalf("expected 2 deliveries for Needle 23G, got %d", len(needleDeliveries))
	}
	if needleDeliveries[0].DeliveryDate != "2026-01-07" || needleDeliveries[0].ShippedQuantity != "3" || needleDeliveries[0].ShipmentIndex != 0 || needleDeliveries[0].ShipmentCount != 2 {
		t.Errorf("unexpected first shipment: %+v", needleDeliveries[0])
	}
	if needleDeliveries[1].DeliveryDate != "2026-02-03" || needleDeliveries[1].ShippedQuantity != "1" || needleDeliveries[1].ShipmentIndex != 1 || needleDeliveries[1].ShipmentCount != 2 {
		t.Errorf("unexpected second shipment: %+v", needleDeliveries[1])
	}

	// Test pagination on deliveries
	page1, pTotal, err := store.GetDeliveries(ctx, storage.DeliveryFilter{Limit: 2, Offset: 0})
	if err != nil || pTotal != 3 || len(page1) != 2 {
		t.Errorf("expected pagination limit 2 to return 2 items with total 3, got len=%d total=%d", len(page1), pTotal)
	}

	// 2. Re-running sync replaces rather than duplicates
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("second SyncMirror failed: %v", err)
	}
	_, totalDelAfter, err := store.GetDeliveries(ctx, storage.DeliveryFilter{})
	if err != nil || totalDelAfter != 3 {
		t.Fatalf("expected 3 deliveries after resync, got %d", totalDelAfter)
	}
}

func legacyDeliveryDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE items (
		id INTEGER PRIMARY KEY AUTOINCREMENT, row_index INTEGER, order_id TEXT,
		order_number TEXT, ecatalog_number TEXT, tanggal DATE, customer TEXT, area TEXT,
		nama_barang TEXT, jumlah TEXT, satuan TEXT, tanggal_pengiriman TEXT,
		lead_time_pengiriman TEXT, jumlah_terkirim TEXT, belum_terkirim TEXT,
		status_order TEXT, status_barang TEXT, keterangan TEXT, catatan TEXT
	); CREATE TABLE deliveries (
		id INTEGER PRIMARY KEY AUTOINCREMENT, item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		delivery_date TEXT NOT NULL, shipped_quantity TEXT NOT NULL, shipment_index INTEGER NOT NULL DEFAULT 0
	)`)
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	return db
}

func TestStorage_DeliveriesMigrationBackfill(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "legacy.db")

	db := legacyDeliveryDB(t, dbPath)
	_, err := db.Exec(`
		INSERT INTO items (row_index, order_id, order_number, customer, area, nama_barang, jumlah, satuan, tanggal_pengiriman, status_order)
		VALUES (2, 'ORD-OLD', 'EP-123', 'RS Legacy', 'Mataram', 'Kapas', '10', 'ROLL', '10/01/2026 (5), 15/01/2026 (5)', 'SELESAI')
	`)
	if err != nil {
		t.Fatalf("failed to insert legacy item: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// The offline migration adopts and repairs the unversioned fixture.
	store2, err := teststorage.OpenSQLite(t, dbPath)
	if err != nil {
		t.Fatalf("failed to reopen store: %v", err)
	}
	defer store2.Close()

	dels, total, err := store2.GetDeliveries(context.Background(), storage.DeliveryFilter{Sort: "date", Order: "asc"})
	if err != nil || total != 2 {
		t.Fatalf("expected 2 backfilled deliveries, got total=%d err=%v", total, err)
	}
	if dels[0].DeliveryDate != "2026-01-10" || dels[0].ShippedQuantity != "5" {
		t.Errorf("unexpected delivery 0: %+v", dels[0])
	}
	if dels[1].DeliveryDate != "2026-01-15" || dels[1].ShippedQuantity != "5" {
		t.Errorf("unexpected delivery 1: %+v", dels[1])
	}
}

func TestStorage_DeliveriesMigrationRepair(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "legacy_repair.db")

	db := legacyDeliveryDB(t, dbPath)
	res, err := db.Exec(`
		INSERT INTO items (row_index, order_id, order_number, customer, area, nama_barang, jumlah, satuan, tanggal_pengiriman, status_order)
		VALUES (1, 'ORD-BLOB', 'EP-BLOB', 'RS Blob', 'Mataram', 'Reagen', '100', 'BOX', '08/07/2026 (39 pack) 24/07/2026 (45 pack)', 'SELESAI')
	`)
	if err != nil {
		t.Fatalf("failed to insert item: %v", err)
	}
	itemID, _ := res.LastInsertId()

	// Insert buggy single row containing the raw blob as delivery_date
	_, err = db.Exec(`
		INSERT INTO deliveries (item_id, delivery_date, shipped_quantity, shipment_index)
		VALUES (?, '08/07/2026 (39 pack) 24/07/2026 (45 pack)', '', 0)
	`, itemID)
	if err != nil {
		t.Fatalf("failed to insert buggy delivery: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// The offline migration adopts and repairs the unversioned fixture.
	store2, err := teststorage.OpenSQLite(t, dbPath)
	if err != nil {
		t.Fatalf("failed to reopen store: %v", err)
	}
	defer store2.Close()

	dels, total, err := store2.GetDeliveries(context.Background(), storage.DeliveryFilter{Sort: "date", Order: "asc"})
	if err != nil {
		t.Fatalf("GetDeliveries failed: %v", err)
	}
	if total != 2 || len(dels) != 2 {
		t.Fatalf("expected 2 repaired deliveries, got total=%d len=%d (%+v)", total, len(dels), dels)
	}
	if dels[0].DeliveryDate != "2026-07-08" || dels[0].ShippedQuantity != "39" || dels[0].ShipmentIndex != 0 || dels[0].ShipmentCount != 2 {
		t.Errorf("unexpected first repaired delivery: %+v", dels[0])
	}
	if dels[1].DeliveryDate != "2026-07-24" || dels[1].ShippedQuantity != "45" || dels[1].ShipmentIndex != 1 || dels[1].ShipmentCount != 2 {
		t.Errorf("unexpected second repaired delivery: %+v", dels[1])
	}

	// Test date filter works with both ISO and DD/MM/YYYY query strings
	byISO, _, err := store2.GetDeliveries(context.Background(), storage.DeliveryFilter{Date: "2026-07-08"})
	if err != nil || len(byISO) != 1 || byISO[0].DeliveryDate != "2026-07-08" {
		t.Errorf("expected 1 delivery matching ISO date 2026-07-08, got %+v", byISO)
	}
	byDDMM, _, err := store2.GetDeliveries(context.Background(), storage.DeliveryFilter{Date: "08/07/2026"})
	if err != nil || len(byDDMM) != 1 || byDDMM[0].DeliveryDate != "2026-07-08" {
		t.Errorf("expected 1 delivery matching DD/MM/YYYY date 08/07/2026, got %+v", byDDMM)
	}
}

func TestStorage_DeliveriesSyncMirrorRawBlobs(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "sync_raw_blobs.db")
	store, err := teststorage.OpenSQLite(t, dbPath)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	items := []model.NormalizedItem{
		{
			RowIndex:          2,
			Customer:          "RSUD Provinsi NTB",
			Area:              "Mataram",
			NamaBarang:        "Needle 23G",
			Jumlah:            "100",
			Satuan:            "pack",
			TanggalPengiriman: "08/07/2026 (39 pack) 24/07/2026 (45 pack)",
			StatusOrder:       "PROSES",
		},
		{
			RowIndex:          3,
			Customer:          "RSUD Praya",
			Area:              "Lombok Tengah",
			NamaBarang:        "Spuit 5cc",
			Jumlah:            "2000",
			Satuan:            "pcs",
			TanggalPengiriman: "07/10/2026(900pcs) 15/10/2026(1000pcs)",
			StatusOrder:       "PROSES",
		},
		{
			RowIndex:          4,
			Customer:          "RSUD Selong",
			Area:              "Lombok Timur",
			NamaBarang:        "Vaksin",
			Jumlah:            "10",
			Satuan:            "vial",
			TanggalPengiriman: "13/04/2026 (1VIAL), 16/04/2026 (5VIAL)",
			StatusOrder:       "PROSES",
		},
	}

	if err := store.SyncMirror(ctx, items, nil); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	dels, total, err := store.GetDeliveries(ctx, storage.DeliveryFilter{Sort: "date", Order: "asc"})
	if err != nil {
		t.Fatalf("GetDeliveries failed: %v", err)
	}
	if total != 6 || len(dels) != 6 {
		t.Fatalf("expected 6 total deliveries, got total=%d len=%d", total, len(dels))
	}

	// Assert chronological ordering:
	// 2026-04-13 (1), 2026-04-16 (5), 2026-07-08 (39), 2026-07-24 (45), 2026-10-07 (900), 2026-10-15 (1000)
	expectedDates := []string{
		"2026-04-13",
		"2026-04-16",
		"2026-07-08",
		"2026-07-24",
		"2026-10-07",
		"2026-10-15",
	}
	expectedQuantities := []string{
		"1",
		"5",
		"39",
		"45",
		"900",
		"1000",
	}

	for i, d := range dels {
		if d.DeliveryDate != expectedDates[i] {
			t.Errorf("delivery %d: expected date %s, got %s", i, expectedDates[i], d.DeliveryDate)
		}
		if d.ShippedQuantity != expectedQuantities[i] {
			t.Errorf("delivery %d: expected quantity %s, got %s", i, expectedQuantities[i], d.ShippedQuantity)
		}
		if d.ShipmentCount != 2 {
			t.Errorf("delivery %d: expected shipment count 2, got %d", i, d.ShipmentCount)
		}
	}
}

func TestDateMigration_LegacyDDMMYYYY(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "legacy_dates.db")

	// 1. Manually create legacy schema with TEXT tanggal and insert legacy dates
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("failed to open raw sqlite: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE orders (
			id TEXT PRIMARY KEY,
			order_number TEXT,
			ecatalog_number TEXT,
			tanggal TEXT,
			customer TEXT,
			area TEXT,
			total_items INTEGER,
			updated_at DATETIME
		);
		CREATE TABLE items (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			row_index INTEGER,
			order_id TEXT,
			order_number TEXT,
			ecatalog_number TEXT,
			tanggal TEXT,
			customer TEXT,
			area TEXT,
			nama_barang TEXT,
			jumlah TEXT,
			satuan TEXT,
			tanggal_pengiriman TEXT,
			lead_time_pengiriman TEXT,
			jumlah_terkirim TEXT,
			belum_terkirim TEXT,
			status_order TEXT,
			status_barang TEXT,
			keterangan TEXT,
			catatan TEXT
		);
		INSERT INTO orders (id, order_number, ecatalog_number, tanggal, customer, area, total_items)
		VALUES ('ORD-LEGACY-1', 'EP-1', '', '02/01/2026', 'RS Legacy', 'Mataram', 1),
		       ('ORD-LEGACY-BAD', 'EP-2', '', 'unparseable/date', 'RS Legacy Bad', 'Mataram', 1);

		INSERT INTO items (id, row_index, order_id, order_number, tanggal, customer, area, nama_barang, jumlah, satuan)
		VALUES (1, 2, 'ORD-LEGACY-1', 'EP-1', '02/01/2026', 'RS Legacy', 'Mataram', 'Spuit 3cc', '10', 'BOX'),
		       (2, 3, 'ORD-LEGACY-BAD', 'EP-2', 'unparseable/date', 'RS Legacy Bad', 'Mataram', 'Kapas', '5', 'ROLL');
	`)
	if err != nil {
		t.Fatalf("failed to setup legacy tables: %v", err)
	}
	db.Close()

	// 2. Run the offline migration before opening the legacy database.
	store, err := teststorage.OpenSQLite(t, dbPath)
	if err != nil {
		t.Fatalf("migration or open failed on legacy db: %v", err)
	}
	defer store.Close()

	// Verify SQLite storage has migrated valid DD/MM/YYYY to ISO YYYY-MM-DD
	var rawTanggal string
	if err := store.DB().QueryRow("SELECT tanggal FROM orders WHERE id = 'ORD-LEGACY-1'").Scan(&rawTanggal); err != nil {
		t.Fatalf("failed to query raw tanggal from orders: %v", err)
	}
	if rawTanggal != "2026-01-02" {
		t.Errorf("expected migrated ISO date '2026-01-02', got %q", rawTanggal)
	}

	// Verify unparseable legacy value preserved verbatim
	var badTanggal string
	if err := store.DB().QueryRow("SELECT tanggal FROM orders WHERE id = 'ORD-LEGACY-BAD'").Scan(&badTanggal); err != nil {
		t.Fatalf("failed to query bad tanggal from orders: %v", err)
	}
	if badTanggal != "unparseable/date" {
		t.Errorf("expected preserved verbatim date 'unparseable/date', got %q", badTanggal)
	}
	var legacyStockStatus string
	if err := store.DB().QueryRow("SELECT status_barang FROM items WHERE id = 1").Scan(&legacyStockStatus); err != nil {
		t.Fatalf("failed to scan repaired stock status: %v", err)
	}
	if legacyStockStatus != "" {
		t.Fatalf("expected legacy NULL stock status to be repaired to empty string, got %q", legacyStockStatus)
	}

	// Verify GetOrders scans as typed Go date
	orders, total, err := store.GetOrders(context.Background(), storage.OrderFilter{OrderNumber: "EP-1"})
	if err != nil || total != 1 {
		t.Fatalf("GetOrders failed: total=%d err=%v", total, err)
	}
	expectedDate := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	if !orders[0].Tanggal.Equal(expectedDate) {
		t.Errorf("expected scanned date %v, got %v", expectedDate, orders[0].Tanggal)
	}

	// Verify JSON serialization emits date-only ISO YYYY-MM-DD
	jsonBytes, err := json.Marshal(orders[0])
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if !strings.Contains(string(jsonBytes), `"tanggal":"2026-01-02"`) {
		t.Errorf("expected JSON to contain date-only ISO '\"tanggal\":\"2026-01-02\"', got: %s", string(jsonBytes))
	}

	// 3. Insert a new order with typed date via SyncMirror
	typedDate := time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)
	newOrders := []model.Order{
		{
			ID:          "ORD-NEW-1",
			OrderNumber: "EP-NEW",
			Tanggal:     typedDate,
			Customer:    "RS Baru",
			Area:        "Mataram",
			Items: []model.OrderItem{
				{RowIndex: 10, NamaBarang: "Needle", Jumlah: "1"},
			},
		},
	}
	newItems := []model.NormalizedItem{
		{
			RowIndex:    10,
			OrderNumber: "EP-NEW",
			Tanggal:     typedDate,
			Customer:    "RS Baru",
			Area:        "Mataram",
			NamaBarang:  "Needle",
			Jumlah:      "1",
		},
	}
	if err := store.SyncMirror(context.Background(), newItems, newOrders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// Verify SQLite stored canonical ISO date
	var storedNewDate string
	if err := store.DB().QueryRow("SELECT tanggal FROM orders WHERE id = 'ORD-NEW-1'").Scan(&storedNewDate); err != nil {
		t.Fatalf("failed to query stored date: %v", err)
	}
	if storedNewDate != "2026-10-17" {
		t.Errorf("expected SQLite canonical ISO date '2026-10-17', got %q", storedNewDate)
	}

	// Verify retrieval returns the exact same typed date
	retrieved, total, err := store.GetOrders(context.Background(), storage.OrderFilter{OrderNumber: "EP-NEW"})
	if err != nil || total != 1 {
		t.Fatalf("GetOrders for new order failed: %v", err)
	}
	if !retrieved[0].Tanggal.Equal(typedDate) {
		t.Errorf("expected retrieved date %v, got %v", typedDate, retrieved[0].Tanggal)
	}
}

func TestDateFilter_ISOAndLegacyAndInvalid(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "filter_dates.db")
	store, err := teststorage.OpenSQLite(t, dbPath)
	if err != nil {
		t.Fatalf("storage.New failed: %v", err)
	}
	defer store.Close()

	targetDate := time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)
	items := []model.NormalizedItem{
		{
			RowIndex:    2,
			OrderNumber: "EP-17",
			Tanggal:     targetDate,
			Customer:    "RS Target",
			Area:        "Mataram",
			NamaBarang:  "Target Item",
			Jumlah:      "5",
		},
	}
	orders := []model.Order{
		{
			ID:          "ORD-17",
			OrderNumber: "EP-17",
			Tanggal:     targetDate,
			Customer:    "RS Target",
			Area:        "Mataram",
			Items: []model.OrderItem{
				{RowIndex: 2, NamaBarang: "Target Item", Jumlah: "5"},
			},
		},
	}
	if err := store.SyncMirror(context.Background(), items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	ctx := context.Background()

	// 1. Filter with ISO YYYY-MM-DD
	resISO, totalISO, err := store.GetOrders(ctx, storage.OrderFilter{Date: "2026-10-17"})
	if err != nil || totalISO != 1 || len(resISO) != 1 {
		t.Errorf("expected 1 match for ISO filter '2026-10-17', got total=%d err=%v", totalISO, err)
	}

	// 2. Filter with legacy DD/MM/YYYY
	resLegacy, totalLegacy, err := store.GetOrders(ctx, storage.OrderFilter{Date: "17/10/2026"})
	if err != nil || totalLegacy != 1 || len(resLegacy) != 1 {
		t.Errorf("expected 1 match for legacy filter '17/10/2026', got total=%d err=%v", totalLegacy, err)
	}

	// 3. Filter with non-matching date
	_, totalOther, err := store.GetOrders(ctx, storage.OrderFilter{Date: "2026-10-18"})
	if err != nil || totalOther != 0 {
		t.Errorf("expected 0 matches for non-matching date, got total=%d err=%v", totalOther, err)
	}

	// 4. Filter with invalid date input -> returns no matches
	_, totalInvalid, err := store.GetOrders(ctx, storage.OrderFilter{Date: "not-a-valid-date"})
	if err != nil || totalInvalid != 0 {
		t.Errorf("expected 0 matches for invalid date, got total=%d err=%v", totalInvalid, err)
	}

	// 5. Test same for GetItems
	itemsISO, iTotalISO, err := store.GetItems(ctx, storage.ItemFilter{Date: "2026-10-17"})
	if err != nil || iTotalISO != 1 || len(itemsISO) != 1 {
		t.Errorf("GetItems: expected 1 match for ISO date, got %d", iTotalISO)
	}
	itemsLegacy, iTotalLegacy, err := store.GetItems(ctx, storage.ItemFilter{Date: "17/10/2026"})
	if err != nil || iTotalLegacy != 1 || len(itemsLegacy) != 1 {
		t.Errorf("GetItems: expected 1 match for legacy date, got %d", iTotalLegacy)
	}
	_, iTotalInvalid, err := store.GetItems(ctx, storage.ItemFilter{Date: "invalid-date"})
	if err != nil || iTotalInvalid != 0 {
		t.Errorf("GetItems: expected 0 matches for invalid date, got %d", iTotalInvalid)
	}
}

func TestExportCustomerAliasesJSON(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("storage.New failed: %v", err)
	}
	defer store.Close()

	// 1. Empty export has version 1 and empty aliases array
	exportEmpty, err := store.ExportCustomerAliasesJSON(ctx)
	if err != nil {
		t.Fatalf("ExportCustomerAliasesJSON on empty store failed: %v", err)
	}
	var docEmpty storage.CustomerAliasesDocument
	if err := json.Unmarshal(exportEmpty, &docEmpty); err != nil {
		t.Fatalf("failed to unmarshal empty export JSON: %v", err)
	}
	if docEmpty.Version != 1 {
		t.Errorf("expected version 1, got %d", docEmpty.Version)
	}
	if docEmpty.Aliases == nil || len(docEmpty.Aliases) != 0 {
		t.Errorf("expected empty non-nil aliases slice, got %+v", docEmpty.Aliases)
	}
	if string(exportEmpty) != `{"version":1,"aliases":[]}` {
		t.Errorf("expected exact JSON %q, got %q", `{"version":1,"aliases":[]}`, string(exportEmpty))
	}

	// 2. Export with data including special characters
	if err := store.SetCustomerAlias(ctx, "O'Brien Clinic", "Dr. O'Brien's Office", "West Area"); err != nil {
		t.Fatalf("SetCustomerAlias failed: %v", err)
	}
	if err := store.SetCustomerAlias(ctx, "RS PKU", "RS PKU Muhammadiyah", "Lombok Barat"); err != nil {
		t.Fatalf("SetCustomerAlias failed: %v", err)
	}

	exportData, err := store.ExportCustomerAliasesJSON(ctx)
	if err != nil {
		t.Fatalf("ExportCustomerAliasesJSON failed: %v", err)
	}
	var doc storage.CustomerAliasesDocument
	if err := json.Unmarshal(exportData, &doc); err != nil {
		t.Fatalf("failed to unmarshal export JSON: %v", err)
	}
	if doc.Version != 1 {
		t.Errorf("expected version 1, got %d", doc.Version)
	}
	if len(doc.Aliases) != 2 {
		t.Fatalf("expected 2 aliases, got %d", len(doc.Aliases))
	}
	// Ordered by canonical then alias
	if doc.Aliases[0].Canonical != "Dr. O'Brien's Office" || doc.Aliases[0].Alias != "O'Brien Clinic" {
		t.Errorf("unexpected first alias entry: %+v", doc.Aliases[0])
	}
	if doc.Aliases[1].Canonical != "RS PKU Muhammadiyah" || doc.Aliases[1].Alias != "RS PKU" {
		t.Errorf("unexpected second alias entry: %+v", doc.Aliases[1])
	}
}

func TestImportCustomerAliasesJSON_MergeAndReplace(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("storage.New failed: %v", err)
	}
	defer store.Close()

	if err := store.SetCustomerAlias(ctx, "Alias A", "Canonical A", "Area A"); err != nil {
		t.Fatalf("seed SetCustomerAlias failed: %v", err)
	}

	// 1. Merge mode retains existing alias
	mergeJSON := `{"version":1,"aliases":[{"alias":"Alias B","canonical":"Canonical B","area":"Area B"}]}`
	res, err := store.ImportCustomerAliasesJSON(ctx, []byte(mergeJSON), "merge")
	if err != nil {
		t.Fatalf("ImportCustomerAliasesJSON merge failed: %v", err)
	}
	if res.Imported != 1 || res.Skipped != 0 || len(res.Errors) != 0 {
		t.Errorf("expected 1 imported, 0 skipped, 0 errors, got %+v", res)
	}

	flat, err := store.GetCustomerAliasesFlat(ctx)
	if err != nil {
		t.Fatalf("GetCustomerAliasesFlat failed: %v", err)
	}
	if len(flat) != 2 {
		t.Fatalf("expected 2 aliases after merge, got %d: %+v", len(flat), flat)
	}

	// 2. Merge mode with empty aliases array keeps existing aliases
	resEmptyMerge, err := store.ImportCustomerAliasesJSON(ctx, []byte(`{"version":1,"aliases":[]}`), "merge")
	if err != nil {
		t.Fatalf("ImportCustomerAliasesJSON empty merge failed: %v", err)
	}
	if resEmptyMerge.Imported != 0 {
		t.Errorf("expected 0 imported on empty merge, got %d", resEmptyMerge.Imported)
	}
	flatAfterEmptyMerge, _ := store.GetCustomerAliasesFlat(ctx)
	if len(flatAfterEmptyMerge) != 2 {
		t.Fatalf("expected 2 aliases retained after empty merge, got %d", len(flatAfterEmptyMerge))
	}

	// 3. Replace mode clears existing aliases and sets new ones
	replaceJSON := `{"version":1,"aliases":[{"alias":"Alias New","canonical":"Canonical New","area":"Area New"}]}`
	resReplace, err := store.ImportCustomerAliasesJSON(ctx, []byte(replaceJSON), "replace")
	if err != nil {
		t.Fatalf("ImportCustomerAliasesJSON replace failed: %v", err)
	}
	if resReplace.Imported != 1 || resReplace.Skipped != 0 {
		t.Errorf("expected 1 imported, 0 skipped, got %+v", resReplace)
	}

	flatAfterReplace, _ := store.GetCustomerAliasesFlat(ctx)
	if len(flatAfterReplace) != 1 || flatAfterReplace[0].Alias != "Alias New" {
		t.Fatalf("expected exactly 1 replaced alias, got: %+v", flatAfterReplace)
	}

	// 4. Replace mode with empty aliases array clears all aliases
	resEmptyReplace, err := store.ImportCustomerAliasesJSON(ctx, []byte(`{"version":1,"aliases":[]}`), "replace")
	if err != nil {
		t.Fatalf("ImportCustomerAliasesJSON empty replace failed: %v", err)
	}
	if resEmptyReplace.Imported != 0 {
		t.Errorf("expected 0 imported on empty replace, got %d", resEmptyReplace.Imported)
	}
	flatAfterEmptyReplace, _ := store.GetCustomerAliasesFlat(ctx)
	if len(flatAfterEmptyReplace) != 0 {
		t.Fatalf("expected 0 aliases after empty replace, got %d: %+v", len(flatAfterEmptyReplace), flatAfterEmptyReplace)
	}
}

func TestImportCustomerAliasesJSON_DuplicatesAndOmittedArea(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("storage.New failed: %v", err)
	}
	defer store.Close()

	// Dedup last-wins (case-insensitive), omitted area defaults to empty, area normalized ("Lotim" -> "Lombok Timur")
	payload := `{
		"version": 1,
		"aliases": [
			{"alias": "O'Brien Clinic", "canonical": "Dr. O'Brien"},
			{"alias": "Dedup Alias", "canonical": "First Canonical", "area": "Loteng"},
			{"alias": "DEDUP ALIAS", "canonical": "Final Canonical", "area": "Lotim"}
		]
	}`

	res, err := store.ImportCustomerAliasesJSON(ctx, []byte(payload), "merge")
	if err != nil {
		t.Fatalf("ImportCustomerAliasesJSON failed: %v", err)
	}
	if res.Imported != 2 || res.Skipped != 0 || len(res.Errors) != 0 {
		t.Fatalf("expected 2 imported, 0 skipped, got %+v", res)
	}

	flat, err := store.GetCustomerAliasesFlat(ctx)
	if err != nil {
		t.Fatalf("GetCustomerAliasesFlat failed: %v", err)
	}
	if len(flat) != 2 {
		t.Fatalf("expected 2 aliases in database, got %d", len(flat))
	}

	var foundOBrien, foundDedup bool
	for _, a := range flat {
		if a.Alias == "O'Brien Clinic" {
			foundOBrien = true
			if a.Canonical != "Dr. O'Brien" || a.Area != "" {
				t.Errorf("expected Dr. O'Brien with empty area, got: %+v", a)
			}
		}
		if strings.EqualFold(a.Alias, "Dedup Alias") {
			foundDedup = true
			if a.Canonical != "Final Canonical" {
				t.Errorf("expected last-wins canonical 'Final Canonical', got: %s", a.Canonical)
			}
			if a.Area != "Lombok Timur" {
				t.Errorf("expected normalized area 'Lombok Timur', got: %s", a.Area)
			}
		}
	}
	if !foundOBrien || !foundDedup {
		t.Errorf("missing expected aliases in flat list: %+v", flat)
	}
}

func TestImportCustomerAliasesJSON_ValidationAndAtomicity(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("storage.New failed: %v", err)
	}
	defer store.Close()

	// Seed existing alias and order/item
	if err := store.SetCustomerAlias(ctx, "Initial Alias", "Initial Canonical", "Initial Area"); err != nil {
		t.Fatalf("SetCustomerAlias failed: %v", err)
	}
	items := []model.NormalizedItem{
		{RowIndex: 1, Customer: "Initial Canonical", Area: "Initial Area", NamaBarang: "Item 1", StatusOrder: "SELESAI"},
	}
	orders := []model.Order{
		{ID: "ORD-INITIAL", Customer: "Initial Canonical", Area: "Initial Area", Items: []model.OrderItem{{RowIndex: 1}}},
	}
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	invalidCases := []struct {
		name    string
		payload string
		mode    string
	}{
		{"invalid mode", `{"version":1,"aliases":[]}`, "destroy"},
		{"empty payload", `   `, "merge"},
		{"malformed json", `{"version": 1, aliases: [}`, "merge"},
		{"trailing tokens", `{"version": 1, "aliases": []} {"extra": true}`, "merge"},
		{"trailing garbage", `{"version": 1, "aliases": []} trailing_garbage`, "merge"},
		{"missing version", `{"aliases": []}`, "merge"},
		{"unsupported version", `{"version": 2, "aliases": []}`, "merge"},
		{"missing aliases array", `{"version": 1}`, "merge"},
		{"empty alias field", `{"version": 1, "aliases": [{"alias": "", "canonical": "Canonical"}]}`, "merge"},
		{"whitespace alias field", `{"version": 1, "aliases": [{"alias": "   ", "canonical": "Canonical"}]}`, "merge"},
		{"empty canonical field", `{"version": 1, "aliases": [{"alias": "Alias", "canonical": ""}]}`, "merge"},
		{"whitespace canonical field", `{"version": 1, "aliases": [{"alias": "Alias", "canonical": "  \t "}]}`, "merge"},
		{"self alias", `{"version": 1, "aliases": [{"alias": "Self", "canonical": "Self"}]}`, "merge"},
		{"non-JSON SQL dump", `BEGIN TRANSACTION; INSERT INTO customer_aliases VALUES ('A','B','C'); COMMIT;`, "merge"},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := store.ImportCustomerAliasesJSON(ctx, []byte(tc.payload), tc.mode)
			if err == nil {
				t.Fatalf("expected error for case %q, got nil", tc.name)
			}
			if !errors.Is(err, storage.ErrValidation) {
				t.Errorf("expected ErrValidation for case %q, got: %v", tc.name, err)
			}
		})
	}

	// Atomicity check: In replace mode, an invalid record following a valid record MUST NOT clear or modify existing aliases or orders/items
	atomicPayload := `{
		"version": 1,
		"aliases": [
			{"alias": "Valid Entry", "canonical": "Valid Canonical", "area": "Mataram"},
			{"alias": "Invalid Entry", "canonical": "Invalid Entry"}
		]
	}`

	_, err = store.ImportCustomerAliasesJSON(ctx, []byte(atomicPayload), "replace")
	if err == nil {
		t.Fatalf("expected error on atomic invalid payload, got nil")
	}
	if !errors.Is(err, storage.ErrValidation) {
		t.Fatalf("expected ErrValidation, got: %v", err)
	}

	// Verify Initial Alias is still present
	flatAfter, err := store.GetCustomerAliasesFlat(ctx)
	if err != nil {
		t.Fatalf("GetCustomerAliasesFlat failed: %v", err)
	}
	if len(flatAfter) != 1 || flatAfter[0].Alias != "Initial Alias" {
		t.Fatalf("atomicity violated: expected 1 unchanged alias 'Initial Alias', got %+v", flatAfter)
	}

	// Verify orders and items are completely untouched
	gotOrders, totalOrders, err := store.GetOrders(ctx, storage.OrderFilter{})
	if err != nil {
		t.Fatalf("GetOrders failed: %v", err)
	}
	if totalOrders != 1 || len(gotOrders) != 1 || gotOrders[0].Customer != "Initial Canonical" {
		t.Fatalf("atomicity violated: orders modified during failed replace import: %+v", gotOrders)
	}
}

func TestImportCustomerAliasesJSON_CascadeToOrdersAndItems(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("storage.New failed: %v", err)
	}
	defer store.Close()

	items := []model.NormalizedItem{
		{RowIndex: 1, Customer: "RS VARIANT", NamaBarang: "Item 1", StatusOrder: "SELESAI"},
		{RowIndex: 2, Customer: "RS Canonical", Area: "Lombok Barat", NamaBarang: "Item 2", StatusOrder: "PENDING"},
	}
	orders := []model.Order{
		{ID: "ord-1", Customer: "RS VARIANT", Items: []model.OrderItem{{RowIndex: 1}}},
		{ID: "ord-2", Customer: "RS Canonical", Area: "Lombok Barat", Items: []model.OrderItem{{RowIndex: 2}}},
	}
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	jsonPayload := `{
		"version": 1,
		"aliases": [
			{"alias": "RS VARIANT", "canonical": "RS Canonical"}
		]
	}`
	res, err := store.ImportCustomerAliasesJSON(ctx, []byte(jsonPayload), "merge")
	if err != nil {
		t.Fatalf("ImportCustomerAliasesJSON failed: %v", err)
	}
	if res.Imported != 1 {
		t.Fatalf("expected 1 imported, got %+v", res)
	}

	gotOrders, totalOrders, err := store.GetOrders(ctx, storage.OrderFilter{Customer: "RS Canonical"})
	if err != nil {
		t.Fatalf("GetOrders failed: %v", err)
	}
	if totalOrders != 2 || len(gotOrders) != 2 {
		t.Fatalf("expected both orders under canonical customer, total=%d, orders=%+v", totalOrders, gotOrders)
	}
	for _, o := range gotOrders {
		if o.Customer != "RS Canonical" || o.Area != "Lombok Barat" {
			t.Errorf("expected canonical customer and linked area 'Lombok Barat', got %+v", o)
		}
	}
}

func TestGetOrdersAndItems_FilteringAndSorting(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test_filtering_sorting.db")
	store, err := teststorage.OpenSQLite(t, dbPath)
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	items := []model.NormalizedItem{
		{
			RowIndex:     1,
			Tanggal:      model.ParseDate("10/01/2026"),
			Customer:     "Hospital A",
			StatusOrder:  "SELESAI",
			StatusBarang: "STOK GUDANG",
			NamaBarang:   "Item 1",
		},
		{
			RowIndex:     2,
			Tanggal:      model.ParseDate("10/01/2026"),
			Customer:     "Hospital B",
			StatusOrder:  "BELUM SELESAI",
			StatusBarang: "PROSES ORDER",
			NamaBarang:   "Item 2",
		},
		{
			RowIndex:     3,
			Tanggal:      model.ParseDate("10/01/2026"),
			Customer:     "Hospital C",
			StatusOrder:  "PROSES",
			StatusBarang: "CUSTOM STATUS",
			NamaBarang:   "Item 3",
		},
		{
			RowIndex:     4,
			Tanggal:      model.ParseDate("09/01/2026"),
			Customer:     "Hospital D",
			StatusOrder:  "PENDING",
			StatusBarang: "",
			NamaBarang:   "Item 4",
		},
	}

	orders := []model.Order{
		{
			ID:       "ORD-A",
			Tanggal:  model.ParseDate("10/01/2026"),
			Customer: "Hospital A",
			Items:    []model.OrderItem{{RowIndex: 1, StatusOrder: "SELESAI", StatusBarang: "STOK GUDANG"}},
		},
		{
			ID:       "ORD-B",
			Tanggal:  model.ParseDate("10/01/2026"),
			Customer: "Hospital B",
			Items:    []model.OrderItem{{RowIndex: 2, StatusOrder: "BELUM SELESAI", StatusBarang: "PROSES ORDER"}},
		},
		{
			ID:       "ORD-C",
			Tanggal:  model.ParseDate("10/01/2026"),
			Customer: "Hospital C",
			Items:    []model.OrderItem{{RowIndex: 3, StatusOrder: "PROSES", StatusBarang: "CUSTOM STATUS"}},
		},
		{
			ID:       "ORD-D",
			Tanggal:  model.ParseDate("09/01/2026"),
			Customer: "Hospital D",
			Items:    []model.OrderItem{{RowIndex: 4, StatusOrder: "PENDING", StatusBarang: ""}},
		},
	}

	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// 1. Filter Orders by BELUM SELESAI
	ordersBelum, count, err := store.GetOrders(ctx, storage.OrderFilter{Status: "BELUM SELESAI"})
	if err != nil {
		t.Fatalf("GetOrders BELUM SELESAI failed: %v", err)
	}
	if count != 1 || len(ordersBelum) != 1 || ordersBelum[0].ID != "ORD-B" {
		t.Fatalf("expected only ORD-B for BELUM SELESAI, got %d orders: %+v", count, ordersBelum)
	}

	// 2. Filter Items by BELUM SELESAI
	itemsBelum, countItems, err := store.GetItems(ctx, storage.ItemFilter{StatusOrder: "BELUM SELESAI"})
	if err != nil {
		t.Fatalf("GetItems BELUM SELESAI failed: %v", err)
	}
	if countItems != 1 || len(itemsBelum) != 1 || itemsBelum[0].RowIndex != 2 {
		t.Fatalf("expected item with RowIndex 2 for BELUM SELESAI, got %d items", countItems)
	}

	// 3. Filter Items by exact STOK GUDANG
	itemsStok, countStok, err := store.GetItems(ctx, storage.ItemFilter{StatusBarang: "STOK GUDANG"})
	if err != nil {
		t.Fatalf("GetItems STOK GUDANG failed: %v", err)
	}
	if countStok != 1 || len(itemsStok) != 1 || itemsStok[0].RowIndex != 1 {
		t.Fatalf("expected item with RowIndex 1 for STOK GUDANG, got %d items", countStok)
	}

	// 4. Filter Items by OTHER status barang
	itemsOther, countOther, err := store.GetItems(ctx, storage.ItemFilter{StatusBarangOther: true})
	if err != nil {
		t.Fatalf("GetItems OTHER failed: %v", err)
	}
	if countOther != 1 || len(itemsOther) != 1 || itemsOther[0].StatusBarang != "CUSTOM STATUS" {
		t.Fatalf("expected 1 CUSTOM STATUS item for OTHER, got %d items: %+v", countOther, itemsOther)
	}

	// 5. Default Date sorting for orders: 10/01/2026 before 09/01/2026.
	// On same date (10/01/2026), priority is: BELUM SELESAI (ORD-B), PROSES (ORD-C), SELESAI (ORD-A)
	sortedOrders, _, err := store.GetOrders(ctx, storage.OrderFilter{Sort: "date", Order: "desc"})
	if err != nil {
		t.Fatalf("GetOrders sort date failed: %v", err)
	}
	expectedOrderIDs := []string{"ORD-B", "ORD-C", "ORD-A", "ORD-D"}
	if len(sortedOrders) != len(expectedOrderIDs) {
		t.Fatalf("expected %d orders, got %d", len(expectedOrderIDs), len(sortedOrders))
	}
	for i, expectedID := range expectedOrderIDs {
		if sortedOrders[i].ID != expectedID {
			t.Errorf("order sort mismatch at %d: expected %s, got %s", i, expectedID, sortedOrders[i].ID)
		}
	}
}
func TestSyncMirror_CustomerAreaInheritance(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	d1 := model.ParseDate("02/01/2026")
	d2 := model.ParseDate("03/01/2026")

	// Order 1 has Area specified, Order 2 for same customer has Area empty.
	// Order 3 is for another customer with Area specified later in Order 4.
	items := []model.NormalizedItem{
		{
			RowIndex:   2,
			Tanggal:    d1,
			Customer:   "RS Narmada",
			Area:       "Lombok Barat",
			NamaBarang: "Yellowtip",
		},
		{
			RowIndex:   3,
			Tanggal:    d2,
			Customer:   "RS Narmada",
			Area:       "",
			NamaBarang: "Plesterin",
		},
		{
			RowIndex:   4,
			Tanggal:    d1,
			Customer:   "Klinik Harapan",
			Area:       "",
			NamaBarang: "Spuit 3cc",
		},
		{
			RowIndex:   5,
			Tanggal:    d2,
			Customer:   "Klinik Harapan",
			Area:       "Lombok Timur",
			NamaBarang: "Infus RL",
		},
	}

	orders := []model.Order{
		{
			ID:       "ORD-0001",
			Tanggal:  d1,
			Customer: "RS Narmada",
			Area:     "Lombok Barat",
			Items: []model.OrderItem{
				{RowIndex: 2, NamaBarang: "Yellowtip"},
			},
		},
		{
			ID:       "ORD-0002",
			Tanggal:  d2,
			Customer: "RS Narmada",
			Area:     "",
			Items: []model.OrderItem{
				{RowIndex: 3, NamaBarang: "Plesterin"},
			},
		},
		{
			ID:       "ORD-0003",
			Tanggal:  d1,
			Customer: "Klinik Harapan",
			Area:     "",
			Items: []model.OrderItem{
				{RowIndex: 4, NamaBarang: "Spuit 3cc"},
			},
		},
		{
			ID:       "ORD-0004",
			Tanggal:  d2,
			Customer: "Klinik Harapan",
			Area:     "Lombok Timur",
			Items: []model.OrderItem{
				{RowIndex: 5, NamaBarang: "Infus RL"},
			},
		},
	}

	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// 1. Verify GetOrders returns inherited non-empty areas for all orders
	allOrders, totalOrd, err := store.GetOrders(ctx, storage.OrderFilter{})
	if err != nil {
		t.Fatalf("GetOrders failed: %v", err)
	}
	if totalOrd != 4 || len(allOrders) != 4 {
		t.Fatalf("expected 4 orders, got %d", totalOrd)
	}
	orderAreaMap := make(map[string]string)
	for _, ord := range allOrders {
		orderAreaMap[ord.ID] = ord.Area
		for _, it := range ord.Items {
			if it.Area == "" {
				t.Errorf("order %s item %s has empty area", ord.ID, it.NamaBarang)
			}
		}
	}
	if orderAreaMap["ORD-0001"] != "Lombok Barat" {
		t.Errorf("ORD-0001 expected 'Lombok Barat', got %q", orderAreaMap["ORD-0001"])
	}
	if orderAreaMap["ORD-0002"] != "Lombok Barat" {
		t.Errorf("ORD-0002 expected inherited 'Lombok Barat', got %q", orderAreaMap["ORD-0002"])
	}
	if orderAreaMap["ORD-0003"] != "Lombok Timur" {
		t.Errorf("ORD-0003 expected backward inherited 'Lombok Timur', got %q", orderAreaMap["ORD-0003"])
	}
	if orderAreaMap["ORD-0004"] != "Lombok Timur" {
		t.Errorf("ORD-0004 expected 'Lombok Timur', got %q", orderAreaMap["ORD-0004"])
	}

	// 2. Verify GetItems returns non-empty area for all items
	allItems, totalItems, err := store.GetItems(ctx, storage.ItemFilter{})
	if err != nil {
		t.Fatalf("GetItems failed: %v", err)
	}
	if totalItems != 4 || len(allItems) != 4 {
		t.Fatalf("expected 4 items, got %d", totalItems)
	}
	for _, it := range allItems {
		if it.Customer == "RS Narmada" && it.Area != "Lombok Barat" {
			t.Errorf("item %s (RS Narmada) expected 'Lombok Barat', got %q", it.NamaBarang, it.Area)
		}
		if it.Customer == "Klinik Harapan" && it.Area != "Lombok Timur" {
			t.Errorf("item %s (Klinik Harapan) expected 'Lombok Timur', got %q", it.NamaBarang, it.Area)
		}
	}

	// 3. Verify GetOrderByID also returns inherited area on order and items
	ord2, err := store.GetOrderByID(ctx, "ORD-0002")
	if err != nil {
		t.Fatalf("GetOrderByID ORD-0002 failed: %v", err)
	}
	if ord2.Area != "Lombok Barat" {
		t.Errorf("GetOrderByID ORD-0002 expected Area 'Lombok Barat', got %q", ord2.Area)
	}
	if len(ord2.Items) != 1 || ord2.Items[0].Area != "Lombok Barat" {
		t.Errorf("GetOrderByID ORD-0002 item expected Area 'Lombok Barat', got %+v", ord2.Items)
	}
}

func TestUserCRUD(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	// 1. Initial lookup on empty DB
	u, err := store.GetUserByEmail(ctx, "test@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail returned error: %v", err)
	}
	if u != nil {
		t.Fatalf("expected nil user, got %+v", u)
	}

	// 2. Upsert new user
	u1, err := store.UpsertUser(ctx, "Test@Example.com", "Test User", "https://example.com/pic.jpg")
	if err != nil {
		t.Fatalf("UpsertUser failed: %v", err)
	}
	if u1 == nil {
		t.Fatal("expected non-nil user")
	}
	if u1.Email != "Test@Example.com" {
		t.Errorf("expected email 'Test@Example.com', got %q", u1.Email)
	}
	if u1.Name != "Test User" {
		t.Errorf("expected name 'Test User', got %q", u1.Name)
	}
	if u1.Picture != "https://example.com/pic.jpg" {
		t.Errorf("expected picture 'https://example.com/pic.jpg', got %q", u1.Picture)
	}
	if u1.Role != "guest" {
		t.Errorf("expected default role 'guest', got %q", u1.Role)
	}

	if u1.Locale != "id" {
		t.Errorf("expected default locale 'id', got %q", u1.Locale)
	}
	if err := store.UpdateUserLocale(ctx, "test@example.com", "en"); err != nil {
		t.Fatalf("UpdateUserLocale failed: %v", err)
	}
	uLoc, err := store.GetUserByEmail(ctx, "test@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail failed: %v", err)
	}
	if uLoc.Locale != "en" {
		t.Errorf("expected locale 'en', got %q", uLoc.Locale)
	}
	if err := store.UpdateUserLocale(ctx, "test@example.com", "de"); err == nil {
		t.Error("expected error for invalid locale 'de', got nil")
	}
	if err := store.UpdateUserLocale(ctx, "missing@example.com", "en"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("missing locale update should return ErrNotFound, got: %v", err)
	}

	local := storage.AccessContext{AuthDisabled: true}
	if err := store.AssignUserRole(ctx, local, "missing@example.com", 2); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("missing role update should return ErrNotFound, got: %v", err)
	}

	// 3. Set role to 'user'
	if err := store.AssignUserRole(ctx, local, "test@example.com", 2); err != nil {
		t.Fatalf("AssignUserRole failed: %v", err)
	}
	uCheck, err := store.GetUserByEmail(ctx, "TEST@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail failed: %v", err)
	}
	if uCheck.Role != "user" {
		t.Errorf("expected role 'user', got %q", uCheck.Role)
	}

	// 4. Upsert existing user: name/picture updated, role preserved
	u2, err := store.UpsertUser(ctx, "test@example.com", "Updated Name", "https://example.com/new.jpg")
	if err != nil {
		t.Fatalf("UpsertUser existing failed: %v", err)
	}
	if u2.Name != "Updated Name" {
		t.Errorf("expected updated name 'Updated Name', got %q", u2.Name)
	}
	if u2.Picture != "https://example.com/new.jpg" {
		t.Errorf("expected updated picture 'https://example.com/new.jpg', got %q", u2.Picture)
	}
	if u2.Role != "user" {
		t.Errorf("expected preserved role 'user', got %q", u2.Role)
	}

	// 5. Invalid roles
	if err := store.AssignUserRole(ctx, local, "test@example.com", 0); !errors.Is(err, storage.ErrValidation) {
		t.Error("expected error setting role to 'superadmin', got nil")
	}
	if err := store.AssignUserRole(ctx, local, "test@example.com", 999); !errors.Is(err, storage.ErrValidation) {
		t.Error("expected error setting role to 'unknown', got nil")
	}
	if err := store.AssignUserRole(ctx, local, "nonexistent@example.com", 3); !errors.Is(err, storage.ErrNotFound) {
		t.Error("expected error setting role for non-existent user, got nil")
	}

	// 6. Add second user and load the directory.
	_, err = store.UpsertUser(ctx, "admin@example.com", "Admin User", "")
	if err != nil {
		t.Fatalf("UpsertUser admin failed: %v", err)
	}
	directory, err := store.GetUserDirectory(ctx, local)
	if err != nil {
		t.Fatalf("GetUserDirectory failed: %v", err)
	}
	if len(directory.Users) != 2 {
		t.Fatalf("expected 2 users, got %d", len(directory.Users))
	}

	// 7. Delete user
	if err := store.RemoveUser(ctx, local, "test@example.com"); err != nil {
		t.Fatalf("RemoveUser failed: %v", err)
	}
	uDeleted, err := store.GetUserByEmail(ctx, "test@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail after delete failed: %v", err)
	}
	if uDeleted != nil {
		t.Errorf("expected nil after delete, got %+v", uDeleted)
	}
	remaining, err := store.GetUserDirectory(ctx, local)
	if err != nil {
		t.Fatalf("GetUserDirectory after delete failed: %v", err)
	}
	if len(remaining.Users) != 1 {
		t.Fatalf("expected 1 remaining user, got %d", len(remaining.Users))
	}
}

func TestClearData(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer store.Close()

	items, orders := createSampleData()
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// Add an alias and a user
	if err := store.SetCustomerAlias(ctx, "RSN", "RS Narmada", "Lombok Barat"); err != nil {
		t.Fatalf("SetCustomerAlias failed: %v", err)
	}
	if _, err := store.UpsertUser(ctx, "keep@example.com", "Keep Me", ""); err != nil {
		t.Fatalf("UpsertUser failed: %v", err)
	}

	statsBefore, err := store.GetTableStats(ctx)
	if err != nil {
		t.Fatalf("GetTableStats failed: %v", err)
	}
	if statsBefore["orders"].RowCount == 0 || statsBefore["items"].RowCount == 0 {
		t.Fatal("expected non-zero orders and items before clear")
	}

	// Clear
	if err := store.ClearData(ctx); err != nil {
		t.Fatalf("ClearData failed: %v", err)
	}

	statsAfter, err := store.GetTableStats(ctx)
	if err != nil {
		t.Fatalf("GetTableStats failed: %v", err)
	}
	if statsAfter["orders"].RowCount != 0 {
		t.Errorf("expected 0 orders, got %d", statsAfter["orders"].RowCount)
	}
	if statsAfter["items"].RowCount != 0 {
		t.Errorf("expected 0 items, got %d", statsAfter["items"].RowCount)
	}
	if statsAfter["sync_history"].RowCount != 0 {
		t.Errorf("expected 0 sync_history, got %d", statsAfter["sync_history"].RowCount)
	}

	// Verify user and alias are still present
	u, err := store.GetUserByEmail(ctx, "keep@example.com")
	if err != nil || u == nil {
		t.Errorf("expected user to be preserved after ClearData, got %v, err=%v", u, err)
	}
	aliases, err := store.GetCustomerAliases(ctx)
	if err != nil || len(aliases) == 0 {
		t.Errorf("expected aliases to be preserved after ClearData, got %v, err=%v", aliases, err)
	}
}

func TestStorage_StatusNormalizationHyphenAndEmpty(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to init storage: %v", err)
	}
	defer store.Close()

	items := []model.NormalizedItem{
		{
			RowIndex:    1,
			Tanggal:     model.ParseDate("10/01/2026"),
			Customer:    "RS Alpha",
			Area:        "Lombok Barat",
			NamaBarang:  "Item 1",
			Jumlah:      "5",
			StatusOrder: "-",
		},
		{
			RowIndex:    2,
			Tanggal:     model.ParseDate("11/01/2026"),
			Customer:    "RS Beta",
			Area:        "Mataram",
			NamaBarang:  "Item 2",
			Jumlah:      "10",
			StatusOrder: "SELESAI",
		},
		{
			RowIndex:    3,
			Tanggal:     model.ParseDate("12/01/2026"),
			Customer:    "RS Gamma",
			Area:        "Mataram",
			NamaBarang:  "Item 3",
			Jumlah:      "15",
			StatusOrder: "PENDING",
		},
	}
	orders := []model.Order{
		{
			ID:       "ORD-HYPHEN-1",
			Tanggal:  model.ParseDate("10/01/2026"),
			Customer: "RS Alpha",
			Area:     "Lombok Barat",
			Items: []model.OrderItem{
				{RowIndex: 1, NamaBarang: "Item 1", Jumlah: "5"},
			},
		},
		{
			ID:       "ORD-DONE-2",
			Tanggal:  model.ParseDate("11/01/2026"),
			Customer: "RS Beta",
			Area:     "Mataram",
			Items: []model.OrderItem{
				{RowIndex: 2, NamaBarang: "Item 2", Jumlah: "10"},
			},
		},
		{
			ID:       "ORD-PENDING-3",
			Tanggal:  model.ParseDate("12/01/2026"),
			Customer: "RS Gamma",
			Area:     "Mataram",
			Items: []model.OrderItem{
				{RowIndex: 3, NamaBarang: "Item 3", Jumlah: "15"},
			},
		},
	}

	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// 1. Filter by BELUM SELESAI should return ORD-HYPHEN-1
	res, total, err := store.GetOrders(ctx, storage.OrderFilter{Status: "BELUM SELESAI"})
	if err != nil {
		t.Fatalf("GetOrders with BELUM SELESAI failed: %v", err)
	}
	if total != 1 || len(res) != 1 || res[0].ID != "ORD-HYPHEN-1" {
		t.Errorf("expected ORD-HYPHEN-1 when filtering by BELUM SELESAI, got total=%d len=%d res=%+v", total, len(res), res)
	}

	// 2. Sort by status ASC: rank 0 (BELUM SELESAI / hyphen) must come first before rank 2 (PENDING) and rank 3 (SELESAI)
	resSorted, _, err := store.GetOrders(ctx, storage.OrderFilter{Sort: "status", Order: "asc"})
	if err != nil {
		t.Fatalf("GetOrders sorted by status failed: %v", err)
	}
	if len(resSorted) != 3 {
		t.Fatalf("expected 3 orders, got %d", len(resSorted))
	}
	if resSorted[0].ID != "ORD-HYPHEN-1" {
		t.Errorf("expected first order to be ORD-HYPHEN-1 (rank 0), got %s", resSorted[0].ID)
	}
	if resSorted[1].ID != "ORD-PENDING-3" {
		t.Errorf("expected second order to be ORD-PENDING-3 (rank 2), got %s", resSorted[1].ID)
	}
	if resSorted[2].ID != "ORD-DONE-2" {
		t.Errorf("expected third order to be ORD-DONE-2 (rank 3), got %s", resSorted[2].ID)
	}
}

func TestStorage_DeliveryStatsAndSorting(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to init storage: %v", err)
	}
	defer store.Close()

	items := []model.NormalizedItem{
		{
			RowIndex:           1,
			Tanggal:            model.ParseDate("01/02/2026"),
			Customer:           "Zebra Clinic",
			NamaBarang:         "Item A",
			Jumlah:             "10",
			TanggalPengiriman:  "10/02/2026 (10)",
			LeadTimePengiriman: "5",
			JumlahTerkirim:     "10",
			BelumTerkirim:      "0",
			StatusOrder:        "SELESAI",
		},
		{
			RowIndex:           2,
			Tanggal:            model.ParseDate("02/02/2026"),
			Customer:           "Alpha Hospital",
			NamaBarang:         "Item B",
			Jumlah:             "20",
			TanggalPengiriman:  "20/02/2026 (10), 25/02/2026 (10)",
			LeadTimePengiriman: "7",
			JumlahTerkirim:     "10",
			BelumTerkirim:      "10",
			StatusOrder:        "PROSES",
		},
	}
	orders := []model.Order{
		{
			ID:       "ORD-DEL-1",
			Tanggal:  model.ParseDate("01/02/2026"),
			Customer: "Zebra Clinic",
			Items: []model.OrderItem{
				{RowIndex: 1, NamaBarang: "Item A", Jumlah: "10", TanggalPengiriman: "10/02/2026 (10)"},
			},
		},
		{
			ID:       "ORD-DEL-2",
			Tanggal:  model.ParseDate("02/02/2026"),
			Customer: "Alpha Hospital",
			Items: []model.OrderItem{
				{RowIndex: 2, NamaBarang: "Item B", Jumlah: "20", TanggalPengiriman: "20/02/2026 (10), 25/02/2026 (10)"},
			},
		},
	}

	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// 1. Check Delivery Stats
	stats, err := store.GetDeliveryStats(ctx)
	if err != nil {
		t.Fatalf("GetDeliveryStats failed: %v", err)
	}
	if stats.TotalScheduled != 3 {
		t.Errorf("expected 3 total scheduled deliveries, got %d", stats.TotalScheduled)
	}
	if stats.Completed != 1 {
		t.Errorf("expected 1 completed delivery, got %d", stats.Completed)
	}
	if stats.Pending != 2 {
		t.Errorf("expected 2 pending deliveries, got %d", stats.Pending)
	}
	if stats.AvgLeadTime < 6.3 || stats.AvgLeadTime > 6.4 {
		t.Errorf("expected avg lead time ~6.33, got %f", stats.AvgLeadTime)
	}

	// 2. Check Default Delivery Sorting (Date DESC)
	delsDesc, _, err := store.GetDeliveries(ctx, storage.DeliveryFilter{})
	if err != nil {
		t.Fatalf("GetDeliveries default failed: %v", err)
	}
	if len(delsDesc) != 3 {
		t.Fatalf("expected 3 deliveries, got %d", len(delsDesc))
	}
	if delsDesc[0].DeliveryDate != "2026-02-25" || delsDesc[1].DeliveryDate != "2026-02-20" || delsDesc[2].DeliveryDate != "2026-02-10" {
		t.Errorf("expected deliveries in date DESC order, got: %s, %s, %s",
			delsDesc[0].DeliveryDate, delsDesc[1].DeliveryDate, delsDesc[2].DeliveryDate)
	}
	// Check Delivery Sorting (Date ASC)
	delsAsc, _, err := store.GetDeliveries(ctx, storage.DeliveryFilter{Sort: "date", Order: "asc"})
	if err != nil {
		t.Fatalf("GetDeliveries date asc failed: %v", err)
	}
	if len(delsAsc) != 3 {
		t.Fatalf("expected 3 deliveries, got %d", len(delsAsc))
	}
	if delsAsc[0].DeliveryDate != "2026-02-10" || delsAsc[1].DeliveryDate != "2026-02-20" || delsAsc[2].DeliveryDate != "2026-02-25" {
		t.Errorf("expected deliveries in date ASC order, got: %s, %s, %s",
			delsAsc[0].DeliveryDate, delsAsc[1].DeliveryDate, delsAsc[2].DeliveryDate)
	}

	// 3. Check Delivery Sorting (Customer ASC)
	delsCust, _, err := store.GetDeliveries(ctx, storage.DeliveryFilter{Sort: "customer", Order: "asc"})
	if err != nil {
		t.Fatalf("GetDeliveries customer asc failed: %v", err)
	}
	if delsCust[0].Item.Customer != "Alpha Hospital" || delsCust[2].Item.Customer != "Zebra Clinic" {
		t.Errorf("expected Alpha Hospital first and Zebra Clinic last, got first=%s last=%s",
			delsCust[0].Item.Customer, delsCust[2].Item.Customer)
	}
}

func TestStorage_WorkdayPolicies(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to open storage: %v", err)
	}
	defer store.Close()

	// 1. Migration Seed
	policies, err := store.GetWorkdayPolicies(ctx)
	if err != nil {
		t.Fatalf("failed to get workday policies: %v", err)
	}
	if len(policies) != 1 {
		t.Fatalf("expected 1 initial policy, got %d", len(policies))
	}
	if policies[0].EffectiveFrom != "0001-01-01" {
		t.Errorf("expected effective_from 0001-01-01, got %q", policies[0].EffectiveFrom)
	}
	if len(policies[0].WorkDays) != 6 {
		t.Errorf("expected 6 baseline work days, got %d", len(policies[0].WorkDays))
	}

	// 2. Ordering
	// Insert out of chronological order
	if err := store.SetWorkdayPolicy(ctx, "2026-03-01", []string{"Monday", "Wednesday"}); err != nil {
		t.Fatalf("failed to set policy 2026-03-01: %v", err)
	}
	if err := store.SetWorkdayPolicy(ctx, "2026-01-15", []string{"Monday", "Tuesday"}); err != nil {
		t.Fatalf("failed to set policy 2026-01-15: %v", err)
	}
	if err := store.SetWorkdayPolicy(ctx, "2026-02-01", []string{"Monday", "Tuesday", "Wednesday"}); err != nil {
		t.Fatalf("failed to set policy 2026-02-01: %v", err)
	}

	policies, err = store.GetWorkdayPolicies(ctx)
	if err != nil {
		t.Fatalf("failed to get policies: %v", err)
	}
	if len(policies) != 4 {
		t.Fatalf("expected 4 policies, got %d", len(policies))
	}
	expectedOrder := []string{"0001-01-01", "2026-01-15", "2026-02-01", "2026-03-01"}
	for i, exp := range expectedOrder {
		if policies[i].EffectiveFrom != exp {
			t.Errorf("policy %d: expected %s, got %s", i, exp, policies[i].EffectiveFrom)
		}
	}

	// 3. Same-Date Replacement
	if err := store.SetWorkdayPolicy(ctx, "2026-01-15", []string{"Monday", "Friday"}); err != nil {
		t.Fatalf("failed to replace policy 2026-01-15: %v", err)
	}
	policies, err = store.GetWorkdayPolicies(ctx)
	if err != nil {
		t.Fatalf("failed to get policies: %v", err)
	}
	if len(policies) != 4 {
		t.Fatalf("expected still 4 policies after same-date replacement, got %d", len(policies))
	}
	if policies[1].EffectiveFrom != "2026-01-15" || len(policies[1].WorkDays) != 2 || policies[1].WorkDays[1] != "Friday" {
		t.Errorf("expected replaced 2026-01-15 policy with Friday, got %+v", policies[1])
	}

	// 4. Rollback on invalid parameters
	if err := store.SetWorkdayPolicy(ctx, "", []string{"Monday"}); err == nil {
		t.Errorf("expected error for empty effective_from, got nil")
	}
	if err := store.SetWorkdayPolicy(ctx, "2026-04-01", []string{}); err == nil {
		t.Errorf("expected error for empty work_days, got nil")
	}
	// Verify no partial record was inserted for 2026-04-01
	policies, _ = store.GetWorkdayPolicies(ctx)
	if len(policies) != 4 {
		t.Errorf("expected policies unchanged at 4 after failed calls, got %d", len(policies))
	}

	// 5. Immediate Persisted-Item Recalculation
	// Sync an item with order date 2026-01-05 (Monday) delivered 2026-01-12 (next Monday)
	testItem := model.NormalizedItem{
		RowIndex:           2,
		Tanggal:            model.ParseDate("05/01/2026"),
		Customer:           "RS Test Recalc",
		Area:               "Mataram",
		NamaBarang:         "Item 1",
		Jumlah:             "10",
		Satuan:             "BOX",
		TanggalPengiriman:  "12/01/2026",
		LeadTimePengiriman: "6", // Mon-Sat initially yields 6
		JumlahTerkirim:     "10",
		BelumTerkirim:      "0",
		StatusOrder:        "SELESAI",
		StatusBarang:       "READY",
	}
	testOrder := model.Order{
		ID:       "ORD-9999",
		Tanggal:  model.ParseDate("05/01/2026"),
		Customer: "RS Test Recalc",
		Area:     "Mataram",
		Items: []model.OrderItem{
			{
				RowIndex:           2,
				NamaBarang:         "Item 1",
				Jumlah:             "10",
				TanggalPengiriman:  "12/01/2026",
				LeadTimePengiriman: "6",
				JumlahTerkirim:     "10",
				StatusOrder:        "SELESAI",
			},
		},
	}
	if err := store.SyncMirror(ctx, []model.NormalizedItem{testItem}, []model.Order{testOrder}); err != nil {
		t.Fatalf("failed to sync mirror: %v", err)
	}

	// Verify item was stored
	itemsBefore, _, err := store.GetItems(ctx, storage.ItemFilter{})
	if err != nil || len(itemsBefore) == 0 {
		t.Fatalf("failed to get items before recalc: %v", err)
	}

	// Set a policy effective 2026-01-01 (before 2026-01-05) that only allows Mon-Fri
	if err := store.SetWorkdayPolicy(ctx, "2026-01-01", []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday"}); err != nil {
		t.Fatalf("failed to set 2026-01-01 Mon-Fri policy: %v", err)
	}

	// Check that stored item lead time was immediately recalculated to "5"
	itemsAfter, _, err := store.GetItems(ctx, storage.ItemFilter{})
	if err != nil || len(itemsAfter) == 0 {
		t.Fatalf("failed to get items after recalc: %v", err)
	}
	if itemsAfter[0].LeadTimePengiriman != "5" {
		t.Errorf("expected recalculated lead time '5', got %q", itemsAfter[0].LeadTimePengiriman)
	}

	// Check that order item lead time is also "5"
	orderAfter, err := store.GetOrderByID(ctx, "ORD-9999")
	if err != nil {
		t.Fatalf("failed to get order: %v", err)
	}
	if len(orderAfter.Items) == 0 || orderAfter.Items[0].LeadTimePengiriman != "5" {
		t.Errorf("expected order item recalculated lead time '5', got %q", orderAfter.Items[0].LeadTimePengiriman)
	}

	// 6. Preservation across ClearData
	if err := store.ClearData(ctx); err != nil {
		t.Fatalf("failed to clear data: %v", err)
	}
	policiesAfterClear, err := store.GetWorkdayPolicies(ctx)
	if err != nil {
		t.Fatalf("failed to get policies after clear: %v", err)
	}
	if len(policiesAfterClear) < 5 {
		t.Errorf("expected workday policies to be preserved across ClearData, got %d policies", len(policiesAfterClear))
	}
}

func TestAccurateSessionPersistence(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "accurate_test.db")
	store, err := teststorage.OpenSQLite(t, dbPath)
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := context.Background()

	// 1. Initial load should return defaults
	provID, email, deviceID, cookies, tenant, official, err := store.LoadAccurateSession()
	if err != nil {
		t.Fatalf("failed initial LoadAccurateSession: %v", err)
	}
	if provID != "web" || email != "" || deviceID != "" || len(cookies) != 0 || tenant != nil || official != nil {
		t.Fatalf("expected empty session, got provID=%s email=%s deviceID=%s", provID, email, deviceID)
	}

	// 2. Save web session
	jar := accurate.NewMemoryJar()
	u, _ := os.Hostname()
	_ = u
	jar.LoadCookies([]*accurate.Cookie{
		{Name: "JSESSIONID", Value: "test-session-123", Domain: "account.accurate.id", Path: "/"},
	})
	tSess := &accurate.TenantSession{
		Host: "https://zeus.accurate.id",
		DSI:  "dsi-token-xyz",
		Database: accurate.DatabaseInfo{
			ID:       101,
			Alias:    "Test DB",
			Host:     "https://zeus.accurate.id",
			UniqueID: "uid-101",
		},
	}

	if err := store.SaveAccurateSession("web", "user@example.com", "dev-999", jar, tSess, nil); err != nil {
		t.Fatalf("failed to save web session: %v", err)
	}

	// Reload and verify
	provID, email, deviceID, cookies, tenant, official, err = store.LoadAccurateSession()
	if err != nil {
		t.Fatalf("failed to reload web session: %v", err)
	}
	if provID != "web" || email != "user@example.com" || deviceID != "dev-999" {
		t.Errorf("unexpected web session fields: %s, %s, %s", provID, email, deviceID)
	}
	if len(cookies) != 1 || cookies[0].Value != "test-session-123" {
		t.Errorf("expected 1 cookie, got %v", cookies)
	}
	if tenant == nil || tenant.DSI != "dsi-token-xyz" || tenant.Database.ID != 101 {
		t.Errorf("unexpected tenant session: %+v", tenant)
	}
	if official != nil {
		t.Errorf("expected nil official session, got %+v", official)
	}

	// 3. Save official session
	offState := &accurate.OfficialSessionState{
		DatabaseID: 202,
		Host:       "https://public.accurate.id",
		Session:    "sess-abc",
		Database: accurate.Database{
			ID:    202,
			Alias: "Official DB",
			Host:  "https://public.accurate.id",
		},
	}
	if err := store.SaveAccurateSession("official", "", "", nil, nil, offState); err != nil {
		t.Fatalf("failed to save official session: %v", err)
	}

	// Reload official
	provID, email, deviceID, cookies, tenant, official, err = store.LoadAccurateSession()
	if err != nil {
		t.Fatalf("failed to reload official session: %v", err)
	}
	if provID != "official" || official == nil || official.DatabaseID != 202 || official.Session != "sess-abc" {
		t.Errorf("unexpected official session: prov=%s official=%+v", provID, official)
	}

	// 4. Verify preservation across SyncMirror
	items, orders := createSampleData()
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("failed SyncMirror: %v", err)
	}

	provID, _, _, _, _, official, err = store.LoadAccurateSession()
	if err != nil {
		t.Fatalf("failed to load session after SyncMirror: %v", err)
	}
	if provID != "official" || official == nil || official.DatabaseID != 202 {
		t.Errorf("session corrupted after SyncMirror: prov=%s official=%+v", provID, official)
	}

	// 5. Verify preservation across ClearData
	if err := store.ClearData(ctx); err != nil {
		t.Fatalf("failed ClearData: %v", err)
	}
	provID, _, _, _, _, official, err = store.LoadAccurateSession()
	if err != nil {
		t.Fatalf("failed to load session after ClearData: %v", err)
	}
	if provID != "official" || official == nil || official.DatabaseID != 202 {
		t.Errorf("session lost after ClearData: prov=%s official=%+v", provID, official)
	}

	// 6. Verify ClearAccurateSession
	if err := store.ClearAccurateSession(); err != nil {
		t.Fatalf("failed to clear accurate session: %v", err)
	}
	provID, email, deviceID, cookies, tenant, official, err = store.LoadAccurateSession()
	if err != nil {
		t.Fatalf("failed to load session after ClearAccurateSession: %v", err)
	}
	if email != "" || deviceID != "" || len(cookies) != 0 || tenant != nil || official != nil {
		t.Errorf("expected cleared session fields, got email=%s dev=%s cookies=%v tenant=%v off=%v", email, deviceID, cookies, tenant, official)
	}
}

func TestStorage_PageDesigns(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create memory storage: %v", err)
	}

	// 1. Initial list should be empty
	designs, err := store.GetPageDesigns(ctx)
	if err != nil {
		t.Fatalf("unexpected error getting page designs: %v", err)
	}
	if len(designs) != 0 {
		t.Fatalf("expected 0 page designs, got %d", len(designs))
	}

	// 2. Create designs
	labelLayout := `[{"id":"name-1","type":"itemName","x":2,"y":3,"w":20,"h":4,"align":"center","fontScale":1,"visible":true}]`
	d1 := model.PageDesign{
		Name:          "Zebra 100x50",
		Paper:         "Roll",
		PaperWidthMM:  100,
		PaperHeightMM: 50,
		LabelWidthMM:  100,
		LabelHeightMM: 50,
		Cols:          1,
		Rows:          1,
		GapXMM:        0,
		GapYMM:        0,
		MarginTopMM:   0,
		MarginLeftMM:  0,
		IsAuditSheet:  false,
		LabelLayout:   &labelLayout,
	}
	id1, err := store.CreatePageDesign(ctx, d1)
	if err != nil {
		t.Fatalf("failed to create page design d1: %v", err)
	}
	if id1 <= 0 {
		t.Fatalf("expected positive ID, got %d", id1)
	}

	d2 := model.PageDesign{
		Name:          "A4 Audit Sheet",
		Paper:         "A4",
		PaperWidthMM:  210,
		PaperHeightMM: 297,
		LabelWidthMM:  90,
		LabelHeightMM: 30,
		Cols:          2,
		Rows:          8,
		GapXMM:        5,
		GapYMM:        5,
		MarginTopMM:   10,
		MarginLeftMM:  10,
		IsAuditSheet:  true,
	}
	id2, err := store.CreatePageDesign(ctx, d2)
	if err != nil {
		t.Fatalf("failed to create page design d2: %v", err)
	}

	// 3. GetPageDesignByID
	fetched1, err := store.GetPageDesignByID(ctx, id1)
	if err != nil {
		t.Fatalf("failed to get page design by ID %d: %v", id1, err)
	}
	if fetched1.Name != d1.Name || fetched1.IsAuditSheet {
		t.Errorf("fetched1 mismatch: %+v", fetched1)
	}
	if fetched1.LabelLayout == nil || *fetched1.LabelLayout != labelLayout {
		t.Errorf("label layout was not restored: %#v", fetched1.LabelLayout)
	}

	fetched2, err := store.GetPageDesignByID(ctx, id2)
	if err != nil {
		t.Fatalf("failed to get page design by ID %d: %v", id2, err)
	}
	if fetched2.Name != d2.Name || fetched2.IsAuditSheet != true {
		t.Errorf("fetched2 mismatch: %+v", fetched2)
	}

	// 4. List should be ordered by name NOCASE ("A4 Audit Sheet" before "Zebra 100x50")
	list, err := store.GetPageDesigns(ctx)
	if err != nil {
		t.Fatalf("failed to get page designs list: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 page designs, got %d", len(list))
	}
	if list[0].Name != "A4 Audit Sheet" || list[1].Name != "Zebra 100x50" {
		t.Errorf("expected sorted designs, got %q then %q", list[0].Name, list[1].Name)
	}

	// 5. Update design
	d1Updated := d1
	d1Updated.Name = "Zebra 100x50 Updated"
	updatedLayout := `[]`
	d1Updated.LabelLayout = &updatedLayout
	d1Updated.LabelWidthMM = 105
	if err := store.UpdatePageDesign(ctx, id1, d1Updated); err != nil {
		t.Fatalf("failed to update page design: %v", err)
	}
	fetchedUpdated, err := store.GetPageDesignByID(ctx, id1)
	if err != nil {
		t.Fatalf("failed to get updated design: %v", err)
	}
	if fetchedUpdated.Name != "Zebra 100x50 Updated" || fetchedUpdated.LabelWidthMM != 105 {
		t.Errorf("update not reflected: %+v", fetchedUpdated)
	}
	if fetchedUpdated.LabelLayout == nil || *fetchedUpdated.LabelLayout != updatedLayout {
		t.Errorf("updated label layout not reflected: %#v", fetchedUpdated.LabelLayout)
	}

	// 6. Not found checks
	if err := store.UpdatePageDesign(ctx, 99999, d1); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("expected ErrNotFound for non-existent update, got %v", err)
	}
	if err := store.DeletePageDesign(ctx, 99999); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("expected ErrNotFound for non-existent delete, got %v", err)
	}
	if _, err := store.GetPageDesignByID(ctx, 99999); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("expected ErrNotFound for non-existent get, got %v", err)
	}

	// 7. Preservation across ClearData
	if err := store.ClearData(ctx); err != nil {
		t.Fatalf("ClearData failed: %v", err)
	}
	listAfterClear, err := store.GetPageDesigns(ctx)
	if err != nil {
		t.Fatalf("failed to get page designs after ClearData: %v", err)
	}
	if len(listAfterClear) != 2 {
		t.Errorf("expected page designs to be preserved across ClearData, got %d", len(listAfterClear))
	}

	// 8. Delete design
	if err := store.DeletePageDesign(ctx, id1); err != nil {
		t.Fatalf("failed to delete page design: %v", err)
	}
	listAfterDelete, err := store.GetPageDesigns(ctx)
	if err != nil {
		t.Fatalf("failed to get page designs after delete: %v", err)
	}
	if len(listAfterDelete) != 1 || listAfterDelete[0].ID != id2 {
		t.Errorf("expected 1 design remaining with id %d, got %+v", id2, listAfterDelete)
	}
}
func TestStorage_LabelLayoutPresets(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to open storage: %v", err)
	}
	defer store.Close()

	layout := `[{"id":"itemName-1","type":"itemName","x":2,"y":3,"w":20,"h":4,"align":"center","fontScale":1,"visible":true}]`
	id, err := store.CreateLabelLayoutPreset(ctx, model.LabelLayoutPreset{Name: "Compact", LabelLayout: layout})
	if err != nil {
		t.Fatalf("failed to create preset: %v", err)
	}
	presets, err := store.GetLabelLayoutPresets(ctx)
	if err != nil || len(presets) != 1 || presets[0].ID != id || presets[0].LabelLayout != layout {
		t.Fatalf("created preset was not returned: %+v, %v", presets, err)
	}
	updatedLayout := `[]`
	if err := store.UpdateLabelLayoutPreset(ctx, id, model.LabelLayoutPreset{Name: "Updated", LabelLayout: updatedLayout}); err != nil {
		t.Fatalf("failed to update preset: %v", err)
	}
	presets, err = store.GetLabelLayoutPresets(ctx)
	if err != nil || len(presets) != 1 || presets[0].Name != "Updated" || presets[0].LabelLayout != updatedLayout {
		t.Fatalf("updated preset was not returned: %+v, %v", presets, err)
	}
	if err := store.DeleteLabelLayoutPreset(ctx, id); err != nil {
		t.Fatalf("failed to delete preset: %v", err)
	}
	presets, err = store.GetLabelLayoutPresets(ctx)
	if err != nil || len(presets) != 0 {
		t.Fatalf("expected no presets after delete, got %+v, %v", presets, err)
	}
}

func TestDashboardSummaryInclusiveOrderDates(t *testing.T) {
	ctx := context.Background()
	store := newTestStorage(t)
	date := func(value string) time.Time {
		return time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, map[string]int{"2026-09-30": -1, "2026-10-01": 0, "2026-10-03": 2}[value])
	}
	orders := []model.Order{
		{ID: "outside", OrderNumber: "OUT", Tanggal: date("2026-09-30"), Customer: "Outside", Area: "North", Items: []model.OrderItem{{RowIndex: 1, NamaBarang: "Outside", Jumlah: "1", StatusOrder: "SELESAI"}}},
		{ID: "start", OrderNumber: "START", Tanggal: date("2026-10-01"), Customer: "Start", Area: "West", Items: []model.OrderItem{{RowIndex: 2, NamaBarang: "Start item", Jumlah: "2", StatusOrder: "BELUM SELESAI"}}},
		{ID: "end", OrderNumber: "END", Tanggal: date("2026-10-03"), Customer: "End", Area: "East", Items: []model.OrderItem{{RowIndex: 3, NamaBarang: "End item A", Jumlah: "1", StatusOrder: "PROSES"}, {RowIndex: 4, NamaBarang: "End item B", Jumlah: "1", StatusOrder: "PROSES"}}},
	}
	if err := store.SyncMirror(ctx, nil, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}
	summary, err := store.GetDashboardSummary(ctx, "2026-10-01", "2026-10-03")
	if err != nil {
		t.Fatalf("GetDashboardSummary failed: %v", err)
	}
	if summary.TotalOrders != 2 || summary.TotalItems != 3 || summary.UniqueCustomers != 2 || summary.UniqueAreas != 2 {
		t.Fatalf("unexpected ranged totals: %+v", summary)
	}
	if summary.StatusCounts["BELUM SELESAI"] != 1 || summary.StatusCounts["PROSES"] != 2 || len(summary.StatusCounts) != 2 {
		t.Fatalf("unexpected item status counts: %#v", summary.StatusCounts)
	}
	if len(summary.DailyOrders) != 2 || summary.DailyOrders[0] != (storage.DashboardDailyOrder{Date: "2026-10-01", Count: 1}) || summary.DailyOrders[1] != (storage.DashboardDailyOrder{Date: "2026-10-03", Count: 1}) {
		t.Fatalf("unexpected daily orders: %#v", summary.DailyOrders)
	}
	empty, err := store.GetDashboardSummary(ctx, "2026-11-01", "2026-11-02")
	if err != nil || empty.TotalOrders != 0 || empty.TotalItems != 0 || len(empty.StatusCounts) != 0 || len(empty.DailyOrders) != 0 {
		t.Fatalf("expected initialized empty summary, got %+v, %v", empty, err)
	}
}

func TestOrderStatusSnapshotsDominanceLatestAndClear(t *testing.T) {
	ctx := context.Background()
	store := newTestStorage(t)
	first := []model.Order{
		{ID: "mixed", Items: []model.OrderItem{{RowIndex: 1, NamaBarang: "cancel", Jumlah: "1", StatusOrder: "BATAL"}, {RowIndex: 2, NamaBarang: "open", Jumlah: "1", StatusOrder: "BELUM SELESAI"}}},
		{ID: "cancelled", Items: []model.OrderItem{{RowIndex: 3, NamaBarang: "cancel A", Jumlah: "1", StatusOrder: "BATAL"}, {RowIndex: 4, NamaBarang: "cancel B", Jumlah: "1", StatusOrder: "CANCEL"}}},
	}
	if err := store.SyncMirror(ctx, nil, first); err != nil {
		t.Fatalf("first SyncMirror failed: %v", err)
	}
	var firstID int64
	if err := store.DB().QueryRow("SELECT MAX(sync_history_id) FROM sync_status_snapshots").Scan(&firstID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().Exec("UPDATE sync_status_snapshots SET snapshot_date = ? WHERE sync_history_id = ?", "2026-06-01", firstID); err != nil {
		t.Fatal(err)
	}
	firstPoint, err := store.GetOrderStatusTrend(ctx, "2026-06-01", "2026-06-01")
	if err != nil || len(firstPoint) != 1 || firstPoint[0].StatusCounts["BELUM SELESAI"] != 1 || firstPoint[0].StatusCounts["BATAL"] != 1 {
		t.Fatalf("unexpected dominant status snapshot: %#v, %v", firstPoint, err)
	}
	second := []model.Order{{ID: "latest", Items: []model.OrderItem{{RowIndex: 5, NamaBarang: "done", Jumlah: "1", StatusOrder: "SELESAI"}}}}
	if err := store.SyncMirror(ctx, nil, second); err != nil {
		t.Fatalf("second SyncMirror failed: %v", err)
	}
	var secondID int64
	if err := store.DB().QueryRow("SELECT MAX(sync_history_id) FROM sync_status_snapshots").Scan(&secondID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().Exec("UPDATE sync_status_snapshots SET snapshot_date = ? WHERE sync_history_id = ?", "2026-06-01", secondID); err != nil {
		t.Fatal(err)
	}
	latest, err := store.GetOrderStatusTrend(ctx, "2026-06-01", "2026-06-03")
	if err != nil || len(latest) != 1 || latest[0].StatusCounts["SELESAI"] != 1 || len(latest[0].StatusCounts) != 1 {
		t.Fatalf("expected only latest observation for day: %#v, %v", latest, err)
	}
	emptySyncErr := store.SyncMirror(ctx, nil, nil)
	if emptySyncErr != nil {
		t.Fatalf("empty SyncMirror failed: %v", emptySyncErr)
	}
	var emptyID int64
	if err := store.DB().QueryRow("SELECT MAX(sync_history_id) FROM sync_status_snapshots").Scan(&emptyID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().Exec("UPDATE sync_status_snapshots SET snapshot_date = ? WHERE sync_history_id = ?", "2026-06-02", emptyID); err != nil {
		t.Fatal(err)
	}
	points, err := store.GetOrderStatusTrend(ctx, "2026-06-01", "2026-06-03")
	if err != nil || len(points) != 2 || points[1].Date != "2026-06-02" || len(points[1].StatusCounts) != 0 {
		t.Fatalf("expected sparse days and empty observed snapshot: %#v, %v", points, err)
	}
	if err := store.ClearData(ctx); err != nil {
		t.Fatalf("ClearData failed: %v", err)
	}
	points, err = store.GetOrderStatusTrend(ctx, "2026-06-01", "2026-06-03")
	if err != nil || len(points) != 0 {
		t.Fatalf("ClearData retained snapshots: %#v, %v", points, err)
	}
}

func TestSyncMirrorSnapshotFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	store := newTestStorage(t)
	seed := []model.Order{{ID: "baseline", Items: []model.OrderItem{{RowIndex: 1, NamaBarang: "baseline", Jumlah: "1", StatusOrder: "PROSES"}}}}
	if err := store.SyncMirror(ctx, nil, seed); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().Exec(`CREATE TRIGGER reject_snapshot BEFORE INSERT ON sync_status_snapshots BEGIN SELECT RAISE(ABORT, 'snapshot reject'); END`); err != nil {
		t.Fatal(err)
	}
	failed := []model.Order{{ID: "replacement", Items: []model.OrderItem{{RowIndex: 2, NamaBarang: "replacement", Jumlah: "1", StatusOrder: "SELESAI"}}}}
	if err := store.SyncMirror(ctx, nil, failed); err == nil {
		t.Fatal("expected snapshot insert failure")
	}
	var orderCount, historyCount, snapshotCount int
	if err := store.DB().QueryRow("SELECT COUNT(*) FROM orders").Scan(&orderCount); err != nil {
		t.Fatal(err)
	}
	if err := store.DB().QueryRow("SELECT COUNT(*) FROM sync_history").Scan(&historyCount); err != nil {
		t.Fatal(err)
	}
	if err := store.DB().QueryRow("SELECT COUNT(*) FROM sync_status_snapshots").Scan(&snapshotCount); err != nil {
		t.Fatal(err)
	}
	if orderCount != 1 || historyCount != 1 || snapshotCount != 1 {
		t.Fatalf("failed sync was not rolled back atomically: orders=%d history=%d snapshots=%d", orderCount, historyCount, snapshotCount)
	}
}

func TestStatusTrendRejectsMalformedSnapshotAndIgnoresErrorSync(t *testing.T) {
	ctx := context.Background()
	store := newTestStorage(t)
	if err := store.SyncMirror(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordSync(ctx, "ERROR", 0, 0, "failed", 1); err != nil {
		t.Fatal(err)
	}
	var snapshots int
	if err := store.DB().QueryRow("SELECT COUNT(*) FROM sync_status_snapshots").Scan(&snapshots); err != nil || snapshots != 1 {
		t.Fatalf("error sync added a status snapshot: count=%d err=%v", snapshots, err)
	}
	var syncID int64
	if err := store.DB().QueryRow("SELECT sync_history_id FROM sync_status_snapshots LIMIT 1").Scan(&syncID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().Exec("UPDATE sync_status_snapshots SET snapshot_date = '2026-05-01', status_counts_json = '{bad json' WHERE sync_history_id = ?", syncID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetOrderStatusTrend(ctx, "2026-05-01", "2026-05-01"); err == nil {
		t.Fatal("expected malformed status snapshot to fail")
	}
}

func TestPageDesignPresetSettingsPersistenceAndDefaults(t *testing.T) {
	ctx := context.Background()
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("storage.New failed: %v", err)
	}
	defer store.Close()
	skip, guides, zoom := 3, false, 1.25
	design := model.PageDesign{
		Name: "Full settings", Paper: "A5", PaperWidthMM: 148, PaperHeightMM: 210,
		LabelWidthMM: 70, LabelHeightMM: 30, Cols: 2, Rows: 5, GapXMM: 3, GapYMM: 4,
		MarginTopMM: 6, MarginLeftMM: 7, IsAuditSheet: true,
		Settings: &model.BarcodePresetSettings{Symbology: "CODE39", BarcodeHeight: "large", FontSize: "small", QtyMode: "single", SkipCount: &skip, ShowScreenBorder: &guides, Zoom: &zoom},
	}
	id, err := store.CreatePageDesign(ctx, design)
	if err != nil {
		t.Fatalf("CreatePageDesign failed: %v", err)
	}
	got, err := store.GetPageDesignByID(ctx, id)
	if err != nil {
		t.Fatalf("GetPageDesignByID failed: %v", err)
	}
	if got.Settings == nil || got.Settings.Symbology != "CODE39" || got.Settings.BarcodeHeight != "large" || got.Settings.FontSize != "small" || got.Settings.QtyMode != "single" || *got.Settings.SkipCount != 3 || *got.Settings.ShowScreenBorder || *got.Settings.Zoom != 1.25 {
		t.Fatalf("preset settings did not round-trip: %+v", got.Settings)
	}
	if err := store.SyncMirror(ctx, nil, nil); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}
	if err := store.ClearData(ctx); err != nil {
		t.Fatalf("ClearData failed: %v", err)
	}
	got, err = store.GetPageDesignByID(ctx, id)
	if err != nil || got.Settings == nil || got.Settings.Symbology != "CODE39" {
		t.Fatalf("preset did not survive sync/reset: %+v err=%v", got, err)
	}

	defaultID, err := store.CreatePageDesign(ctx, model.PageDesign{Name: "Legacy defaults", LabelWidthMM: 30, LabelHeightMM: 20, Cols: 1, Rows: 1})
	if err != nil {
		t.Fatalf("CreatePageDesign with omitted settings failed: %v", err)
	}
	defaults, err := store.GetPageDesignByID(ctx, defaultID)
	if err != nil || defaults.Settings == nil || defaults.Settings.Symbology != "CODE128" || *defaults.Settings.SkipCount != 0 || !*defaults.Settings.ShowScreenBorder || *defaults.Settings.Zoom != 1 {
		t.Fatalf("omitted legacy settings did not normalize to defaults: %+v err=%v", defaults, err)
	}
	if _, err := store.DB().Exec("UPDATE page_designs SET settings_json = '{bad json' WHERE id = ?", defaultID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetPageDesignByID(ctx, defaultID); err == nil {
		t.Fatal("malformed stored settings must fail")
	}
}

func TestLegacyPageDesignSchemaAddsSettingsDefaults(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy_page_design.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE page_designs (
			id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, paper TEXT NOT NULL DEFAULT 'A4',
			paper_width_mm REAL NOT NULL DEFAULT 210, paper_height_mm REAL NOT NULL DEFAULT 297,
			label_width_mm REAL NOT NULL, label_height_mm REAL NOT NULL, cols INTEGER NOT NULL DEFAULT 1,
			rows INTEGER NOT NULL DEFAULT 1, gap_x_mm REAL NOT NULL DEFAULT 0, gap_y_mm REAL NOT NULL DEFAULT 0,
			margin_top_mm REAL NOT NULL DEFAULT 0, margin_left_mm REAL NOT NULL DEFAULT 0,
			is_audit_sheet INTEGER NOT NULL DEFAULT 0, created_at DATETIME NOT NULL DEFAULT (datetime('now')),
			updated_at DATETIME NOT NULL DEFAULT (datetime('now'))
		);
		INSERT INTO page_designs (name, label_width_mm, label_height_mm, cols, rows)
		VALUES ('Legacy', 30, 20, 1, 1);
	`)
	if err != nil {
		t.Fatalf("failed to create legacy page design table: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := teststorage.OpenSQLite(t, dbPath)
	if err != nil {
		t.Fatalf("opening legacy database failed: %v", err)
	}
	defer store.Close()
	designs, err := store.GetPageDesigns(context.Background())
	if err != nil || len(designs) != 1 || designs[0].Settings == nil || designs[0].Settings.Symbology != "CODE128" || *designs[0].Settings.Zoom != 1 {
		t.Fatalf("legacy page design did not receive defaults: %+v err=%v", designs, err)
	}
}

func TestDashboardOperations_MetricsAndReadiness(t *testing.T) {
	ctx := context.Background()
	store := newTestStorage(t)

	// 1. Empty database verification
	emptyOps, err := store.GetDashboardOperations(ctx)
	if err != nil {
		t.Fatalf("GetDashboardOperations on empty database failed: %v", err)
	}
	if emptyOps.ActiveBacklogOrders != 0 || emptyOps.ShelfReadyItems != 0 || emptyOps.ActiveRuns != 0 {
		t.Fatalf("expected all zeros on empty database, got %+v", emptyOps)
	}

	// 2. Seed orders with various statuses and stock conditions
	orders := []model.Order{
		{
			ID:          "ORD-BACKLOG-1",
			OrderNumber: "ORD-BL-1",
			Customer:    "RS Alpha",
			Items: []model.OrderItem{
				// Shelf-ready: STOK GUDANG + BELUM SELESAI + positive belum_terkirim
				{RowIndex: 1, NamaBarang: "Syringe 5ml", Jumlah: "10", BelumTerkirim: "10", StatusOrder: "BELUM SELESAI", StatusBarang: "STOK GUDANG"},
				// Non-positive remaining: belum_terkirim == 0
				{RowIndex: 2, NamaBarang: "Needle 23G", Jumlah: "10", BelumTerkirim: "0", StatusOrder: "BELUM SELESAI", StatusBarang: "STOK GUDANG"},
			},
		},
		{
			ID:          "ORD-BACKLOG-2",
			OrderNumber: "ORD-BL-2",
			Customer:    "RS Beta",
			Items: []model.OrderItem{
				// Shelf-ready: STOK GUDANG + BELUM SELESAI + positive remaining fallback (jumlah 5, jumlah_terkirim 0, belum_terkirim "")
				{RowIndex: 3, NamaBarang: "Alcohol Swabs", Jumlah: "5", JumlahTerkirim: "0", BelumTerkirim: "", StatusOrder: "BELUM SELESAI", StatusBarang: "STOK GUDANG"},
				// Completed exclusion: SELESAI status_order
				{RowIndex: 4, NamaBarang: "Gauze", Jumlah: "10", BelumTerkirim: "10", StatusOrder: "SELESAI", StatusBarang: "STOK GUDANG"},
			},
		},
		{
			ID:          "ORD-DONE",
			OrderNumber: "ORD-DN",
			Customer:    "RS Gamma",
			Items: []model.OrderItem{
				// Completed exclusion: COMPLETED status_order
				{RowIndex: 5, NamaBarang: "Infusion Set", Jumlah: "10", BelumTerkirim: "10", StatusOrder: "COMPLETED", StatusBarang: "STOK GUDANG"},
			},
		},
		{
			ID:          "ORD-PROSES",
			OrderNumber: "ORD-PR",
			Customer:    "RS Delta",
			Items: []model.OrderItem{
				// Shelf-ready: STOK GUDANG + PROSES + positive belum_terkirim
				{RowIndex: 6, NamaBarang: "Catheter", Jumlah: "8", BelumTerkirim: "8", StatusOrder: "PROSES", StatusBarang: "STOK GUDANG"},
			},
		},
		{
			ID:          "ORD-CANCELLED-1",
			OrderNumber: "ORD-CN-1",
			Customer:    "RS Epsilon",
			Items: []model.OrderItem{
				// Cancelled exclusion: BATAL
				{RowIndex: 7, NamaBarang: "Mask", Jumlah: "10", BelumTerkirim: "10", StatusOrder: "BATAL", StatusBarang: "STOK GUDANG"},
			},
		},
		{
			ID:          "ORD-CANCELLED-2",
			OrderNumber: "ORD-CN-2",
			Customer:    "RS Zeta",
			Items: []model.OrderItem{
				// Cancelled exclusion: CANCEL
				{RowIndex: 8, NamaBarang: "Gloves", Jumlah: "10", BelumTerkirim: "10", StatusOrder: "CANCEL", StatusBarang: "STOK GUDANG"},
			},
		},
		{
			ID:          "ORD-OTHER-STOCK",
			OrderNumber: "ORD-OS",
			Customer:    "RS Eta",
			Items: []model.OrderItem{
				// Non-warehouse stock status
				{RowIndex: 9, NamaBarang: "Surgical Tape", Jumlah: "10", BelumTerkirim: "10", StatusOrder: "BELUM SELESAI", StatusBarang: "PROSES ORDER"},
			},
		},
		{
			ID:          "ORD-PENDING",
			OrderNumber: "ORD-PD",
			Customer:    "RS Theta",
			Items: []model.OrderItem{
				// Customer hold: PENDING must not be included even if stock is in the warehouse.
				{RowIndex: 10, NamaBarang: "Blood Bag", Jumlah: "4", BelumTerkirim: "4", StatusOrder: "PENDING", StatusBarang: "STOK GUDANG"},
			},
		},
	}

	var items []model.NormalizedItem
	for _, o := range orders {
		for _, it := range o.Items {
			items = append(items, model.NormalizedItem{
				RowIndex:       it.RowIndex,
				OrderID:        o.ID,
				OrderNumber:    o.OrderNumber,
				Customer:       o.Customer,
				NamaBarang:     it.NamaBarang,
				Jumlah:         it.Jumlah,
				JumlahTerkirim: it.JumlahTerkirim,
				BelumTerkirim:  it.BelumTerkirim,
				StatusOrder:    it.StatusOrder,
				StatusBarang:   it.StatusBarang,
			})
		}
	}

	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// 3. Seed delivery runs with various statuses and dates
	runs := []model.DeliveryRun{
		{Title: "Run 1", DriverName: "Driver A", DeliveryDate: "2026-01-01", Status: string(model.RunPlanned)},
		{Title: "Run 2", DriverName: "Driver B", DeliveryDate: "2026-01-02", Status: string(model.RunPicking)},
		{Title: "Run 3", DriverName: "Driver C", DeliveryDate: "2026-01-03", Status: string(model.RunReady)},
		{Title: "Run 4", DriverName: "Driver D", DeliveryDate: "2026-01-04", Status: string(model.RunDispatched)},
		{Title: "Run 5", DriverName: "Driver E", DeliveryDate: "2026-01-05", Status: string(model.RunCompleted)},
		{Title: "Run 6", DriverName: "Driver F", DeliveryDate: "2026-01-06", Status: "CANCELLED"},
	}
	for _, r := range runs {
		if _, err := store.CreateDeliveryRun(ctx, r); err != nil {
			t.Fatalf("CreateDeliveryRun failed: %v", err)
		}
	}

	// 4. Query operations metrics
	ops, err := store.GetDashboardOperations(ctx)
	if err != nil {
		t.Fatalf("GetDashboardOperations failed: %v", err)
	}

	// Distinct backlog: ORD-BACKLOG-1 (has 2 BELUM SELESAI items) counts as 1.
	// ORD-BACKLOG-2 (has 1 BELUM SELESAI item) counts as 1.
	// ORD-OTHER-STOCK (has 1 BELUM SELESAI item) counts as 1.
	// Total distinct backlog orders = 3.
	if ops.ActiveBacklogOrders != 3 {
		t.Errorf("expected 3 distinct active backlog orders, got %d", ops.ActiveBacklogOrders)
	}

	// Verify matching /orders?status=BELUM SELESAI count
	matchedOrders, totalMatched, err := store.GetOrders(ctx, storage.OrderFilter{Status: "BELUM SELESAI"})
	if err != nil {
		t.Fatalf("GetOrders with BELUM SELESAI failed: %v", err)
	}
	if totalMatched != ops.ActiveBacklogOrders || len(matchedOrders) != ops.ActiveBacklogOrders {
		t.Errorf("backlog orders count %d does not match GetOrders total %d", ops.ActiveBacklogOrders, totalMatched)
	}

	// Shelf-ready items:
	// Syringe 5ml (ORD-BACKLOG-1, row 1)
	// Alcohol Swabs (ORD-BACKLOG-2, row 3)
	// Catheter (ORD-PROSES, row 6)
	// Customer-held Blood Bag must not appear in a ready-to-dispatch count.
	// Total shelf ready items = 3.
	if ops.ShelfReadyItems != 3 {
		t.Errorf("expected 3 shelf-ready items, got %d", ops.ShelfReadyItems)
	}

	// Verify ItemFilter{ReadyToDispatch: true} matches shelf_ready_items exactly
	readyItems, totalReady, err := store.GetItems(ctx, storage.ItemFilter{ReadyToDispatch: true})
	if err != nil {
		t.Fatalf("GetItems ReadyToDispatch failed: %v", err)
	}
	if totalReady != ops.ShelfReadyItems || len(readyItems) != ops.ShelfReadyItems {
		t.Errorf("GetItems ReadyToDispatch count %d does not match ShelfReadyItems %d", totalReady, ops.ShelfReadyItems)
	}

	// Active runs: PLANNED, PICKING, READY, DISPATCHED (no date filter). COMPLETED and CANCELLED excluded.
	// Total active runs = 4.
	if ops.ActiveRuns != 4 {
		t.Errorf("expected 4 active runs, got %d", ops.ActiveRuns)
	}
}

func TestDashboardPressure_RangeAndEmpty(t *testing.T) {
	ctx := context.Background()
	store := newTestStorage(t)

	parseDate := func(value string) time.Time {
		d, err := time.Parse("2006-01-02", value)
		if err != nil {
			t.Fatalf("failed to parse test date %s: %v", value, err)
		}
		return d
	}

	orders := []model.Order{
		{
			ID: "ord-before", OrderNumber: "OUT-BEFORE", Tanggal: parseDate("2026-09-30"), Customer: "RS Alpha", Area: "Mataram",
			Items: []model.OrderItem{{RowIndex: 1, NamaBarang: "Item 1", StatusOrder: "BELUM SELESAI"}},
		},
		{
			ID: "ord-start", OrderNumber: "IN-START", Tanggal: parseDate("2026-10-01"), Customer: "RS Alpha", Area: "Mataram",
			Items: []model.OrderItem{{RowIndex: 2, NamaBarang: "Item 2", StatusOrder: "BELUM SELESAI"}},
		},
		{
			ID: "ord-mid", OrderNumber: "IN-MID", Tanggal: parseDate("2026-10-02"), Customer: "RS Beta", Area: "Lombok Barat",
			Items: []model.OrderItem{{RowIndex: 3, NamaBarang: "Item 3", StatusOrder: "PROSES"}},
		},
		{
			ID: "ord-end", OrderNumber: "IN-END", Tanggal: parseDate("2026-10-03"), Customer: "RS Gamma", Area: "Lombok Tengah",
			Items: []model.OrderItem{{RowIndex: 4, NamaBarang: "Item 4", StatusOrder: "SELESAI", LeadTimePengiriman: "3.5"}},
		},
		{
			ID: "ord-after", OrderNumber: "OUT-AFTER", Tanggal: parseDate("2026-10-04"), Customer: "RS Delta", Area: "Mataram",
			Items: []model.OrderItem{{RowIndex: 5, NamaBarang: "Item 5", StatusOrder: "BELUM SELESAI"}},
		},
	}
	if err := store.SyncMirror(ctx, nil, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	// 1. Query range [2026-10-01, 2026-10-03]
	res, err := store.GetDashboardPressure(ctx, "2026-10-01", "2026-10-03")
	if err != nil {
		t.Fatalf("GetDashboardPressure failed: %v", err)
	}

	if len(res.Areas) != 2 {
		t.Fatalf("expected 2 areas with unfinished items, got %d: %+v", len(res.Areas), res.Areas)
	}
	if len(res.Customers) != 2 {
		t.Fatalf("expected 2 customers with unfinished items, got %d: %+v", len(res.Customers), res.Customers)
	}
	if res.CompletedItems != 1 {
		t.Errorf("expected completed_items=1, got %d", res.CompletedItems)
	}
	if res.AverageLeadTime == nil || *res.AverageLeadTime != 3.5 {
		t.Errorf("expected average_lead_time=3.5, got %v", res.AverageLeadTime)
	}

	// 2. Query empty range with no orders
	emptyRes, err := store.GetDashboardPressure(ctx, "2026-11-01", "2026-11-02")
	if err != nil {
		t.Fatalf("GetDashboardPressure on empty range failed: %v", err)
	}
	if emptyRes.Areas == nil || len(emptyRes.Areas) != 0 {
		t.Errorf("expected non-nil empty areas slice, got %#v", emptyRes.Areas)
	}
	if emptyRes.Customers == nil || len(emptyRes.Customers) != 0 {
		t.Errorf("expected non-nil empty customers slice, got %#v", emptyRes.Customers)
	}
	if emptyRes.AverageLeadTime != nil {
		t.Errorf("expected nil average_lead_time on empty range, got %v", emptyRes.AverageLeadTime)
	}
	if emptyRes.CompletedItems != 0 {
		t.Errorf("expected completed_items=0 on empty range, got %d", emptyRes.CompletedItems)
	}
}

func TestDashboardPressure_StatusNormalizationAndCancellation(t *testing.T) {
	ctx := context.Background()
	store := newTestStorage(t)

	parseDate := func(value string) time.Time {
		d, _ := time.Parse("2006-01-02", value)
		return d
	}

	orders := []model.Order{
		{
			ID: "ord-statuses", OrderNumber: "ORD-STATUSES", Tanggal: parseDate("2026-10-01"), Customer: "RS Normalizer", Area: "Mataram",
			Items: []model.OrderItem{
				{RowIndex: 1, NamaBarang: "Item 1", StatusOrder: "BELUM SELESAI"},
				{RowIndex: 2, NamaBarang: "Item 2", StatusOrder: " belum selesai "},
				{RowIndex: 3, NamaBarang: "Item 3", StatusOrder: "PROSES"},
				{RowIndex: 4, NamaBarang: "Item 4", StatusOrder: " proses "},
				{RowIndex: 5, NamaBarang: "Item 5", StatusOrder: ""},  // normalizes to BELUM SELESAI
				{RowIndex: 6, NamaBarang: "Item 6", StatusOrder: "-"}, // normalizes to BELUM SELESAI
				{RowIndex: 7, NamaBarang: "Item 7", StatusOrder: "PENDING"},
				{RowIndex: 8, NamaBarang: "Item 8", StatusOrder: " pending "},
				{RowIndex: 9, NamaBarang: "Item 9", StatusOrder: "BATAL"},
				{RowIndex: 10, NamaBarang: "Item 10", StatusOrder: "CANCEL"},
				{RowIndex: 11, NamaBarang: "Item 11", StatusOrder: " batal "},
				{RowIndex: 12, NamaBarang: "Item 12", StatusOrder: " cancel "},
			},
		},
	}
	if err := store.SyncMirror(ctx, nil, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	res, err := store.GetDashboardPressure(ctx, "2026-10-01", "2026-10-01")
	if err != nil {
		t.Fatalf("GetDashboardPressure failed: %v", err)
	}

	// Unfinished items: rows 1, 2, 3, 4, 5, 6 = 6 unfinished items
	// Pending items: rows 7, 8 = 2 pending items
	// Cancelled: rows 9, 10, 11, 12 = completely excluded
	if len(res.Areas) != 1 || res.Areas[0].UnfinishedItems != 6 || res.Areas[0].PendingItems != 2 {
		t.Fatalf("unexpected area status counts: %+v", res.Areas)
	}
	if len(res.Customers) != 1 || res.Customers[0].UnfinishedItems != 6 || res.Customers[0].PendingItems != 2 {
		t.Fatalf("unexpected customer status counts: %+v", res.Customers)
	}
}

func TestDashboardPressure_RankingAndTieBreaking(t *testing.T) {
	ctx := context.Background()
	store := newTestStorage(t)

	parseDate := func(value string) time.Time {
		d, _ := time.Parse("2006-01-02", value)
		return d
	}

	orders := []model.Order{
		{
			ID: "ord-denpasar-1", Tanggal: parseDate("2026-10-01"), Customer: "Customer A", Area: "Denpasar",
			Items: []model.OrderItem{
				{RowIndex: 1, NamaBarang: "A1", StatusOrder: "BELUM SELESAI"},
				{RowIndex: 2, NamaBarang: "A2", StatusOrder: "BELUM SELESAI"},
				{RowIndex: 3, NamaBarang: "A3", StatusOrder: "PROSES"},
				{RowIndex: 4, NamaBarang: "A4", StatusOrder: "PROSES"},
			},
		},
		{
			ID: "ord-denpasar-2", Tanggal: parseDate("2026-10-01"), Customer: "Customer B", Area: "Denpasar",
			Items: []model.OrderItem{
				{RowIndex: 5, NamaBarang: "B1", StatusOrder: "BELUM SELESAI"},
				{RowIndex: 6, NamaBarang: "B2", StatusOrder: "PROSES"},
			},
		},
		{
			ID: "ord-bima", Tanggal: parseDate("2026-10-01"), Customer: "Customer C", Area: "Bima",
			Items: []model.OrderItem{
				{RowIndex: 7, NamaBarang: "C1", StatusOrder: "BELUM SELESAI"},
				{RowIndex: 8, NamaBarang: "C2", StatusOrder: "PROSES"},
			},
		},
		{
			ID: "ord-mataram-1", Tanggal: parseDate("2026-10-01"), Customer: "Customer D", Area: "Mataram",
			Items: []model.OrderItem{{RowIndex: 9, NamaBarang: "D1", StatusOrder: "BELUM SELESAI"}},
		},
		{
			ID: "ord-mataram-2", Tanggal: parseDate("2026-10-01"), Customer: "Customer E", Area: "Mataram",
			Items: []model.OrderItem{{RowIndex: 10, NamaBarang: "E1", StatusOrder: "BELUM SELESAI"}},
		},
		{
			ID: "ord-mataram-3", Tanggal: parseDate("2026-10-01"), Customer: "Customer F", Area: "Denpasar",
			Items: []model.OrderItem{{RowIndex: 11, NamaBarang: "F1", StatusOrder: "BELUM SELESAI"}},
		},
		{
			ID: "ord-pending-only", Tanggal: parseDate("2026-10-01"), Customer: "Customer G", Area: "Lombok Barat",
			Items: []model.OrderItem{
				{RowIndex: 12, NamaBarang: "G1", StatusOrder: "PENDING"},
				{RowIndex: 13, NamaBarang: "G2", StatusOrder: "PENDING"},
			},
		},
		{
			ID: "ord-empty-names", Tanggal: parseDate("2026-10-01"), Customer: "", Area: "",
			Items: []model.OrderItem{
				{RowIndex: 14, NamaBarang: "Blank", StatusOrder: "BELUM SELESAI"},
			},
		},
	}
	if err := store.SyncMirror(ctx, nil, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	res, err := store.GetDashboardPressure(ctx, "2026-10-01", "2026-10-01")
	if err != nil {
		t.Fatalf("GetDashboardPressure failed: %v", err)
	}

	if len(res.Areas) != 3 {
		t.Fatalf("expected 3 areas, got %d: %+v", len(res.Areas), res.Areas)
	}
	if res.Areas[0].Name != "Denpasar" || res.Areas[0].UnfinishedItems != 7 {
		t.Errorf("expected 1st area Denpasar (7), got %+v", res.Areas[0])
	}
	if res.Areas[1].Name != "Bima" || res.Areas[1].UnfinishedItems != 2 {
		t.Errorf("expected 2nd area Bima (2), got %+v", res.Areas[1])
	}
	if res.Areas[2].Name != "Mataram" || res.Areas[2].UnfinishedItems != 2 {
		t.Errorf("expected 3rd area Mataram (2), got %+v", res.Areas[2])
	}

	if len(res.Customers) != 5 {
		t.Fatalf("expected top 5 customers, got %d: %+v", len(res.Customers), res.Customers)
	}
	expectedCusts := []string{"Customer A", "Customer B", "Customer C", "Customer D", "Customer E"}
	for i, exp := range expectedCusts {
		if res.Customers[i].Name != exp {
			t.Errorf("customer rank %d expected %s, got %s", i, exp, res.Customers[i].Name)
		}
	}
}

func TestDashboardPressure_CustomerAreaAmbiguity(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "pressure_area.db")
	store, err := teststorage.OpenSQLite(t, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	parseDate := func(value string) time.Time {
		d, _ := time.Parse("2006-01-02", value)
		return d
	}

	orders := []model.Order{
		// Cust1: all orders in Mataram -> area "Mataram"
		{ID: "c1-ord1", Tanggal: parseDate("2026-10-01"), Customer: "Cust Unambiguous", Area: "Mataram", Items: []model.OrderItem{{RowIndex: 1, NamaBarang: "X", StatusOrder: "BELUM SELESAI"}}},
		{ID: "c1-ord2", Tanggal: parseDate("2026-10-02"), Customer: "Cust Unambiguous", Area: "Mataram", Items: []model.OrderItem{{RowIndex: 2, NamaBarang: "Y", StatusOrder: "BELUM SELESAI"}}},

		// Cust2: orders in Mataram and Lombok Barat -> area ""
		{ID: "c2-ord1", Tanggal: parseDate("2026-10-01"), Customer: "Cust MultiArea", Area: "Mataram", Items: []model.OrderItem{{RowIndex: 3, NamaBarang: "X", StatusOrder: "BELUM SELESAI"}}},
		{ID: "c2-ord2", Tanggal: parseDate("2026-10-02"), Customer: "Cust MultiArea", Area: "Lombok Barat", Items: []model.OrderItem{{RowIndex: 4, NamaBarang: "Y", StatusOrder: "BELUM SELESAI"}}},

		// Cust3: one order in Mataram, one order with empty area -> area ""
		{ID: "c3-ord1", Tanggal: parseDate("2026-10-01"), Customer: "Cust MissingArea", Area: "Mataram", Items: []model.OrderItem{{RowIndex: 5, NamaBarang: "X", StatusOrder: "BELUM SELESAI"}}},
		{ID: "c3-ord2", Tanggal: parseDate("2026-10-02"), Customer: "Cust MissingArea", Area: "", Items: []model.OrderItem{{RowIndex: 6, NamaBarang: "Y", StatusOrder: "BELUM SELESAI"}}},

		// Cust4: all orders empty area -> area ""
		{ID: "c4-ord1", Tanggal: parseDate("2026-10-01"), Customer: "Cust AllBlank", Area: "", Items: []model.OrderItem{{RowIndex: 7, NamaBarang: "X", StatusOrder: "BELUM SELESAI"}}},
	}
	if err := store.SyncMirror(ctx, nil, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}
	// SyncMirror backfills a customer's missing area from other orders. Model a
	// legacy row with genuinely missing persisted area to exercise ambiguity.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `UPDATE orders SET area = '' WHERE id = 'c3-ord2'`); err != nil {
		t.Fatalf("clear order area: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE items SET area = '' WHERE order_id = 'c3-ord2'`); err != nil {
		t.Fatalf("clear item area: %v", err)
	}

	res, err := store.GetDashboardPressure(ctx, "2026-10-01", "2026-10-02")
	if err != nil {
		t.Fatalf("GetDashboardPressure failed: %v", err)
	}

	custMap := make(map[string]string)
	for _, c := range res.Customers {
		custMap[c.Name] = c.Area
	}

	if custMap["Cust Unambiguous"] != "Mataram" {
		t.Errorf("expected Cust Unambiguous area 'Mataram', got %q", custMap["Cust Unambiguous"])
	}
	if custMap["Cust MultiArea"] != "" {
		t.Errorf("expected Cust MultiArea area empty, got %q", custMap["Cust MultiArea"])
	}
	if custMap["Cust MissingArea"] != "" {
		t.Errorf("expected Cust MissingArea area empty, got %q", custMap["Cust MissingArea"])
	}
	if custMap["Cust AllBlank"] != "" {
		t.Errorf("expected Cust AllBlank area empty, got %q", custMap["Cust AllBlank"])
	}
}

func TestDashboardPressure_LeadTimeAndWeighting(t *testing.T) {
	ctx := context.Background()
	store := newTestStorage(t)

	parseDate := func(value string) time.Time {
		d, _ := time.Parse("2006-01-02", value)
		return d
	}

	items := []model.NormalizedItem{
		{
			RowIndex: 1, OrderNumber: "ORD-LT-1", Tanggal: parseDate("2026-10-01"), Customer: "RS Alpha", Area: "Mataram",
			NamaBarang: "Multi-Delivery Item", StatusOrder: "SELESAI", LeadTimePengiriman: "6.0", TanggalPengiriman: "07/01/2026 (1), 08/01/2026 (1), 09/01/2026 (1)",
		},
		{
			RowIndex: 2, OrderNumber: "ORD-LT-1", Tanggal: parseDate("2026-10-01"), Customer: "RS Alpha", Area: "Mataram",
			NamaBarang: "Single-Delivery Item", StatusOrder: "SELESAI", LeadTimePengiriman: "2.0", TanggalPengiriman: "07/01/2026 (1)",
		},
		{
			RowIndex: 3, OrderNumber: "ORD-LT-2", Tanggal: parseDate("2026-10-01"), Customer: "RS Beta", Area: "Mataram",
			NamaBarang: "Unfinished With LT", StatusOrder: "BELUM SELESAI", LeadTimePengiriman: "10.0",
		},
		{
			RowIndex: 4, OrderNumber: "ORD-LT-2", Tanggal: parseDate("2026-10-01"), Customer: "RS Beta", Area: "Mataram",
			NamaBarang: "Cancelled With LT", StatusOrder: "BATAL", LeadTimePengiriman: "10.0",
		},
		{
			RowIndex: 5, OrderNumber: "ORD-LT-2", Tanggal: parseDate("2026-10-01"), Customer: "RS Beta", Area: "Mataram",
			NamaBarang: "Completed Empty LT", StatusOrder: "SELESAI", LeadTimePengiriman: "",
		},
		{
			RowIndex: 6, OrderNumber: "ORD-LT-2", Tanggal: parseDate("2026-10-01"), Customer: "RS Beta", Area: "Mataram",
			NamaBarang: "Completed Neg LT", StatusOrder: "SELESAI", LeadTimePengiriman: "-1",
		},
		{
			RowIndex: 7, OrderNumber: "ORD-LT-2", Tanggal: parseDate("2026-10-01"), Customer: "RS Beta", Area: "Mataram",
			NamaBarang: "Completed Bad LT", StatusOrder: "SELESAI", LeadTimePengiriman: "invalid",
		},
	}
	orders := []model.Order{
		{
			ID: "ORD-LT-1", OrderNumber: "ORD-LT-1", Tanggal: parseDate("2026-10-01"), Customer: "RS Alpha", Area: "Mataram",
			Items: []model.OrderItem{{RowIndex: 1}, {RowIndex: 2}},
		},
		{
			ID: "ORD-LT-2", OrderNumber: "ORD-LT-2", Tanggal: parseDate("2026-10-01"), Customer: "RS Beta", Area: "Mataram",
			Items: []model.OrderItem{{RowIndex: 3}, {RowIndex: 4}, {RowIndex: 5}, {RowIndex: 6}, {RowIndex: 7}},
		},
	}
	if err := store.SyncMirror(ctx, items, orders); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}

	var dCount int
	if err := store.DB().QueryRow("SELECT COUNT(*) FROM deliveries").Scan(&dCount); err != nil || dCount != 4 {
		t.Fatalf("expected 4 deliveries seeded (3 for item 1, 1 for item 2), got %d, err %v", dCount, err)
	}

	res, err := store.GetDashboardPressure(ctx, "2026-10-01", "2026-10-01")
	if err != nil {
		t.Fatalf("GetDashboardPressure failed: %v", err)
	}

	// Weighting check: 1 count per completed item, not per delivery row
	if res.CompletedItems != 2 {
		t.Fatalf("expected completed_items=2, got %d", res.CompletedItems)
	}
	if res.AverageLeadTime == nil {
		t.Fatalf("expected non-nil average_lead_time")
	}
	if *res.AverageLeadTime != 4.0 {
		t.Errorf("weighting test failed: expected average_lead_time=4.0 (per item), got %f", *res.AverageLeadTime)
	}
}

func TestDatalogger(t *testing.T) {
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := context.Background()

	hum1 := 55.5
	hum2 := 61.2
	records := make([]model.DataloggerRecord, 10)
	base := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	for i := range 10 {
		// Insert slightly shuffled order to verify timestamp sorting & min/max start/end calculation
		idx := (i + 3) % 10
		ts := base.Add(time.Duration(idx) * 15 * time.Minute).Format(time.RFC3339)
		temp := 20.0 + float64(idx)*0.5
		var hum *float64
		if idx%2 == 0 {
			v := hum1 + float64(idx)
			hum = &v
		} else if idx == 9 {
			v := hum2
			hum = &v
		}
		records[i] = model.DataloggerRecord{
			Timestamp:   ts,
			Temperature: temp,
			Humidity:    hum,
			Flags:       "—",
		}
	}

	sess := &model.DataloggerSession{
		Name:         "Cold Room A - Morning",
		DeviceModel:  "Elitech RC-51H",
		SerialNumber: "EF1234567890",
	}
	id, err := store.CreateDataloggerSession(ctx, sess, records)
	if err != nil {
		t.Fatalf("CreateDataloggerSession failed: %v", err)
	}
	if id <= 0 || sess.ID != id {
		t.Fatalf("expected positive session ID, got %d (sess.ID=%d)", id, sess.ID)
	}
	if sess.RecordCount != 10 {
		t.Errorf("expected RecordCount=10, got %d", sess.RecordCount)
	}
	if sess.TempMin != 20.0 || sess.TempMax != 24.5 {
		t.Errorf("expected TempMin=20.0 TempMax=24.5, got %v..%v", sess.TempMin, sess.TempMax)
	}
	if !sess.HasHumidity {
		t.Errorf("expected HasHumidity=true")
	}
	expectedStart := base.Format(time.RFC3339)
	expectedEnd := base.Add(9 * 15 * time.Minute).Format(time.RFC3339)
	if sess.StartTime != expectedStart || sess.EndTime != expectedEnd {
		t.Errorf("expected StartTime=%s EndTime=%s, got %s..%s", expectedStart, expectedEnd, sess.StartTime, sess.EndTime)
	}

	// List sessions
	sessions, err := store.GetDataloggerSessions(ctx)
	if err != nil {
		t.Fatalf("GetDataloggerSessions failed: %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != id || sessions[0].RecordCount != 10 {
		t.Fatalf("unexpected sessions list: %+v", sessions)
	}

	// Get single session
	fetched, err := store.GetDataloggerSession(ctx, id)
	if err != nil {
		t.Fatalf("GetDataloggerSession failed: %v", err)
	}
	if fetched.Name != "Cold Room A - Morning" {
		t.Errorf("unexpected fetched session name: %q", fetched.Name)
	}

	// Get records sorted by timestamp ascending
	gotRecords, err := store.GetDataloggerRecords(ctx, id)
	if err != nil {
		t.Fatalf("GetDataloggerRecords failed: %v", err)
	}
	if len(gotRecords) != 10 {
		t.Fatalf("expected 10 records, got %d", len(gotRecords))
	}
	for i := 1; i < len(gotRecords); i++ {
		if gotRecords[i].Timestamp < gotRecords[i-1].Timestamp {
			t.Errorf("records not sorted ascending at index %d: %s < %s", i, gotRecords[i].Timestamp, gotRecords[i-1].Timestamp)
		}
	}
	if gotRecords[1].Humidity != nil {
		t.Errorf("expected nil humidity for record 1, got %v", *gotRecords[1].Humidity)
	}
	if gotRecords[0].Humidity == nil || *gotRecords[0].Humidity != hum1 {
		t.Errorf("expected humidity %v for record 0, got %v", hum1, gotRecords[0].Humidity)
	}

	// Batch records
	batch, err := store.GetDataloggerRecordsBatch(ctx, []int64{id, 99999})
	if err != nil {
		t.Fatalf("GetDataloggerRecordsBatch failed: %v", err)
	}
	if len(batch[id]) != 10 || len(batch[99999]) != 0 {
		t.Errorf("unexpected batch sizes: id=%d, missing=%d", len(batch[id]), len(batch[99999]))
	}

	// Rename validation and update
	if err := store.RenameDataloggerSession(ctx, id, "   "); !errors.Is(err, storage.ErrValidation) {
		t.Errorf("expected ErrValidation for empty rename, got %v", err)
	}
	if err := store.RenameDataloggerSession(ctx, id, "Cold Room A - Renamed"); err != nil {
		t.Fatalf("RenameDataloggerSession failed: %v", err)
	}
	renamed, err := store.GetDataloggerSession(ctx, id)
	if err != nil || renamed.Name != "Cold Room A - Renamed" {
		t.Errorf("expected renamed session, got %+v, err=%v", renamed, err)
	}

	// Delete cascades child records
	if err := store.DeleteDataloggerSession(ctx, id); err != nil {
		t.Fatalf("DeleteDataloggerSession failed: %v", err)
	}
	if _, err := store.GetDataloggerSession(ctx, id); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("expected ErrNotFound after delete, got %v", err)
	}
	var remainingRecords int
	if err := store.DB().QueryRow("SELECT COUNT(*) FROM datalogger_records WHERE session_id = ?", id).Scan(&remainingRecords); err != nil {
		t.Fatalf("failed counting remaining records: %v", err)
	}
	if remainingRecords != 0 {
		t.Errorf("expected 0 remaining records after session delete, got %d", remainingRecords)
	}
}

func TestDataloggerDateOverlapFilterAndPagination(t *testing.T) {
	store, err := teststorage.OpenSQLite(t, "")
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()

	seed := func(name, startISO, endISO string) {
		t.Helper()
		_, err := store.CreateDataloggerSession(ctx, &model.DataloggerSession{
			Name:        name,
			DeviceModel: "Elitech RC-51H",
		}, []model.DataloggerRecord{
			{Timestamp: startISO, Temperature: 4.0},
			{Timestamp: endISO, Temperature: 5.0},
		})
		if err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
	}

	// Exact user scenario: filter Nov 10 -> Oct 1..Nov 12 AND Nov 10..Dec 1 MUST match;
	// Oct 1..Nov 9 and Nov 11..Dec 1 MUST NOT match.
	seed("Spanning Oct1-Nov12", "2026-10-01T08:00:00Z", "2026-11-12T18:00:00Z")
	seed("Starting Nov10-Dec1", "2026-11-10T09:00:00Z", "2026-12-01T18:00:00Z")
	seed("Before Oct1-Nov9", "2026-10-01T08:00:00Z", "2026-11-09T23:59:59Z")
	seed("After Nov11-Dec1", "2026-11-11T00:00:00Z", "2026-12-01T18:00:00Z")

	matched, total, err := store.QueryDataloggerSessions(ctx, storage.DataloggerSessionFilter{
		From: "2026-11-10",
		To:   "2026-11-10",
	})
	if err != nil {
		t.Fatalf("QueryDataloggerSessions failed: %v", err)
	}
	if total != 2 || len(matched) != 2 {
		t.Fatalf("expected 2 overlapping sessions for 2026-11-10, got total=%d len=%d (%+v)", total, len(matched), matched)
	}
	names := map[string]bool{matched[0].Name: true, matched[1].Name: true}
	if !names["Spanning Oct1-Nov12"] || !names["Starting Nov10-Dec1"] {
		t.Fatalf("unexpected matched sessions: %+v", names)
	}

	// Pagination check
	page1, totalAll, err := store.QueryDataloggerSessions(ctx, storage.DataloggerSessionFilter{
		Limit:  2,
		Offset: 0,
	})
	if err != nil {
		t.Fatalf("page1 failed: %v", err)
	}
	page2, _, err := store.QueryDataloggerSessions(ctx, storage.DataloggerSessionFilter{
		Limit:  2,
		Offset: 2,
	})
	if err != nil {
		t.Fatalf("page2 failed: %v", err)
	}
	if totalAll != 4 || len(page1) != 2 || len(page2) != 2 || page1[0].ID == page2[0].ID {
		t.Fatalf("unexpected pagination result: total=%d p1=%d p2=%d", totalAll, len(page1), len(page2))
	}
}

func TestDataloggerProfiles(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "profiles.db")
	store, err := teststorage.OpenSQLite(t, dbPath)
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}
	defer func() {
		if store != nil {
			_ = store.Close()
		}
	}()
	ctx := context.Background()

	// Empty list returns non-nil empty slice
	initial, err := store.GetDataloggerProfiles(ctx)
	if err != nil {
		t.Fatalf("GetDataloggerProfiles failed on empty DB: %v", err)
	}
	if initial == nil || len(initial) != 0 {
		t.Fatalf("expected non-nil empty profile slice, got %#v", initial)
	}

	// 1. Complete-field round-trip (null duration, manual delay 90, 100-char description)
	desc100 := strings.Repeat("A", 52) + strings.Repeat("B", 48)
	manualSched := "2026-12-01T10:00:00"
	p1 := model.DataloggerProfile{
		Name: "  Vaccine Cold Box  ",
		Config: model.DataloggerConfiguration{
			IntervalSeconds:     60,
			DurationSeconds:     nil,
			StartMode:           string(model.DataloggerStartModeManual),
			StartDelaySeconds:   90,
			ScheduledStartLocal: &manualSched, // inactive in manual mode -> canonicalized to nil
			TripNumber:          "TRIP-001",
			TripDescription:     desc100,
		},
	}
	id1, err := store.CreateDataloggerProfile(ctx, p1)
	if err != nil {
		t.Fatalf("CreateDataloggerProfile p1 failed: %v", err)
	}
	if id1 <= 0 {
		t.Fatalf("expected positive id1, got %d", id1)
	}

	// 2. Complete-field round-trip with non-null duration and expired-but-valid Timer schedule
	dur := int64(86400)
	expiredSched := "2020-05-10T14:30:00"
	p2 := model.DataloggerProfile{
		Name: "Airport Transfer",
		Config: model.DataloggerConfiguration{
			IntervalSeconds:     120,
			DurationSeconds:     &dur,
			StartMode:           string(model.DataloggerStartModeTimer),
			StartDelaySeconds:   90, // inactive in timer mode -> canonicalized to 0
			ScheduledStartLocal: &expiredSched,
			TripNumber:          "AIR-2026-9999",
			TripDescription:     "Cold-chain delivery",
		},
	}
	id2, err := store.CreateDataloggerProfile(ctx, p2)
	if err != nil {
		t.Fatalf("CreateDataloggerProfile p2 (expired timer) failed: %v", err)
	}

	// Verify case-insensitive alphabetical order and canonicalized fields
	listed, err := store.GetDataloggerProfiles(ctx)
	if err != nil {
		t.Fatalf("GetDataloggerProfiles failed: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("expected 2 profiles, got %d", len(listed))
	}
	if listed[0].ID != id2 || listed[0].Name != "Airport Transfer" {
		t.Fatalf("expected Airport Transfer first, got %+v", listed[0])
	}
	if listed[0].Config.DurationSeconds == nil || *listed[0].Config.DurationSeconds != 86400 {
		t.Errorf("expected DurationSeconds=86400, got %v", listed[0].Config.DurationSeconds)
	}
	if listed[0].Config.StartDelaySeconds != 0 {
		t.Errorf("expected timer profile StartDelaySeconds canonicalized to 0, got %d", listed[0].Config.StartDelaySeconds)
	}
	if listed[0].Config.ScheduledStartLocal == nil || *listed[0].Config.ScheduledStartLocal != expiredSched {
		t.Errorf("expected ScheduledStartLocal=%s, got %v", expiredSched, listed[0].Config.ScheduledStartLocal)
	}

	if listed[1].ID != id1 || listed[1].Name != "Vaccine Cold Box" {
		t.Fatalf("expected trimmed Vaccine Cold Box second, got %+v", listed[1])
	}
	if listed[1].Config.DurationSeconds != nil {
		t.Errorf("expected nil DurationSeconds on p1, got %v", *listed[1].Config.DurationSeconds)
	}
	if listed[1].Config.StartDelaySeconds != 90 {
		t.Errorf("expected StartDelaySeconds=90, got %d", listed[1].Config.StartDelaySeconds)
	}
	if listed[1].Config.ScheduledStartLocal != nil {
		t.Errorf("expected manual profile ScheduledStartLocal canonicalized to nil, got %v", *listed[1].Config.ScheduledStartLocal)
	}
	if listed[1].Config.TripDescription != desc100 {
		t.Errorf("expected 100-char description preserved, got len=%d", len(listed[1].Config.TripDescription))
	}

	// 3. Case-insensitive duplicate name on create and update
	_, dupErr := store.CreateDataloggerProfile(ctx, model.DataloggerProfile{
		Name:   "vaccine cold box",
		Config: p1.Config,
	})
	if !errors.Is(dupErr, storage.ErrValidation) {
		t.Fatalf("expected ErrValidation on duplicate create, got %v", dupErr)
	}
	var valErr *storage.ValidationError
	if !errors.As(dupErr, &valErr) || valErr.Message != "profile name already exists" {
		t.Fatalf("expected ValidationError 'profile name already exists', got %#v (%v)", valErr, dupErr)
	}

	dupUpdateErr := store.UpdateDataloggerProfile(ctx, id2, model.DataloggerProfile{
		Name:   "VACCINE COLD BOX",
		Config: p2.Config,
	})
	if !errors.Is(dupUpdateErr, storage.ErrValidation) {
		t.Fatalf("expected ErrValidation on duplicate update, got %v", dupUpdateErr)
	}

	// 4. Validation error cases
	desc101 := desc100 + "C"
	badCal := "2026-02-30T10:00:00"
	year2100 := "2100-01-01T00:00:00"
	zeroDur := int64(0)
	invalidCases := []struct {
		label   string
		profile model.DataloggerProfile
	}{
		{
			label:   "empty name",
			profile: model.DataloggerProfile{Name: "   ", Config: p1.Config},
		},
		{
			label: "delay 91 rejected",
			profile: model.DataloggerProfile{
				Name: "Bad Delay 91",
				Config: model.DataloggerConfiguration{
					IntervalSeconds:   60,
					StartMode:         "manual",
					StartDelaySeconds: 91,
				},
			},
		},
		{
			label: "delay 655360 rejected",
			profile: model.DataloggerProfile{
				Name: "Bad Delay Max",
				Config: model.DataloggerConfiguration{
					IntervalSeconds:   60,
					StartMode:         "manual",
					StartDelaySeconds: 655360,
				},
			},
		},
		{
			label: "interval not divisible by 10",
			profile: model.DataloggerProfile{
				Name: "Bad Interval",
				Config: model.DataloggerConfiguration{
					IntervalSeconds: 15,
					StartMode:       "immediate",
				},
			},
		},
		{
			label: "non-positive duration",
			profile: model.DataloggerProfile{
				Name: "Zero Duration",
				Config: model.DataloggerConfiguration{
					IntervalSeconds: 60,
					DurationSeconds: &zeroDur,
					StartMode:       "immediate",
				},
			},
		},
		{
			label: "description 101 rejected",
			profile: model.DataloggerProfile{
				Name: "Long Description",
				Config: model.DataloggerConfiguration{
					IntervalSeconds: 60,
					StartMode:       "immediate",
					TripDescription: desc101,
				},
			},
		},
		{
			label: "trip number > 13 rejected",
			profile: model.DataloggerProfile{
				Name: "Long Trip",
				Config: model.DataloggerConfiguration{
					IntervalSeconds: 60,
					StartMode:       "immediate",
					TripNumber:      "12345678901234",
				},
			},
		},
		{
			label: "non-ASCII description rejected",
			profile: model.DataloggerProfile{
				Name: "Unicode Desc",
				Config: model.DataloggerConfiguration{
					IntervalSeconds: 60,
					StartMode:       "immediate",
					TripDescription: "Cold-chain — NTB",
				},
			},
		},
		{
			label: "invalid calendar 2026-02-30 rejected",
			profile: model.DataloggerProfile{
				Name: "Invalid Calendar",
				Config: model.DataloggerConfiguration{
					IntervalSeconds:     60,
					StartMode:           "timer",
					ScheduledStartLocal: &badCal,
				},
			},
		},
		{
			label: "year 2100 rejected",
			profile: model.DataloggerProfile{
				Name: "Year 2100",
				Config: model.DataloggerConfiguration{
					IntervalSeconds:     60,
					StartMode:           "timer",
					ScheduledStartLocal: &year2100,
				},
			},
		},
		{
			label: "missing Timer schedule rejected",
			profile: model.DataloggerProfile{
				Name: "Missing Timer Schedule",
				Config: model.DataloggerConfiguration{
					IntervalSeconds:     60,
					StartMode:           "timer",
					ScheduledStartLocal: nil,
				},
			},
		},
	}
	for _, tc := range invalidCases {
		if _, err := store.CreateDataloggerProfile(ctx, tc.profile); !errors.Is(err, storage.ErrValidation) {
			t.Errorf("case %q: expected ErrValidation, got %v", tc.label, err)
		}
	}

	// 5. Update and missing update/delete
	updatedP1 := model.DataloggerProfile{
		Name: "Vaccine Cold Box v2",
		Config: model.DataloggerConfiguration{
			IntervalSeconds:   300,
			DurationSeconds:   nil,
			StartMode:         "immediate",
			StartDelaySeconds: 120, // canonicalized to 0
			TripNumber:        "TRIP-002",
			TripDescription:   "Updated trip",
		},
	}
	if err := store.UpdateDataloggerProfile(ctx, id1, updatedP1); err != nil {
		t.Fatalf("UpdateDataloggerProfile failed: %v", err)
	}
	if err := store.UpdateDataloggerProfile(ctx, 99999, updatedP1); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("expected ErrNotFound updating missing profile, got %v", err)
	}
	if err := store.DeleteDataloggerProfile(ctx, 99999); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("expected ErrNotFound deleting missing profile, got %v", err)
	}

	// 6. Survival across SyncMirror, ClearData, and database reopen
	if err := store.SyncMirror(ctx, nil, nil); err != nil {
		t.Fatalf("SyncMirror failed: %v", err)
	}
	if err := store.ClearData(ctx); err != nil {
		t.Fatalf("ClearData failed: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	store, err = storage.Open(ctx, storage.Options{Driver: storage.SQLite, Path: dbPath})
	if err != nil {
		t.Fatalf("reopen storage failed: %v", err)
	}
	afterReopen, err := store.GetDataloggerProfiles(ctx)
	if err != nil {
		t.Fatalf("GetDataloggerProfiles after reopen failed: %v", err)
	}
	if len(afterReopen) != 2 || afterReopen[1].Name != "Vaccine Cold Box v2" || afterReopen[1].Config.StartDelaySeconds != 0 {
		t.Fatalf("unexpected profiles after SyncMirror/ClearData/reopen: %+v", afterReopen)
	}

	// Delete profile 2
	if err := store.DeleteDataloggerProfile(ctx, id2); err != nil {
		t.Fatalf("DeleteDataloggerProfile failed: %v", err)
	}
	afterDelete, err := store.GetDataloggerProfiles(ctx)
	if err != nil || len(afterDelete) != 1 || afterDelete[0].ID != id1 {
		t.Fatalf("unexpected profiles after delete: %+v, err=%v", afterDelete, err)
	}

	// Corrupt stored JSON returns error, never defaults
	if _, err := store.DB().Exec(`UPDATE datalogger_profiles SET config_json = '{"interval_seconds":60}' WHERE id = ?`, id1); err != nil {
		t.Fatalf("failed to corrupt stored config_json: %v", err)
	}
	if _, err := store.GetDataloggerProfiles(ctx); err == nil {
		t.Fatalf("expected error reading incomplete/corrupt stored profile JSON, got nil")
	}
}
