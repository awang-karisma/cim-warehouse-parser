package storage

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSQLiteMigrationCommands(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nested", "db.sqlite")
	opts := Options{Driver: SQLite, Path: path}
	current, latest, err := RunMigration(ctx, opts, "status", 0)
	if err != nil || current != 0 || latest != 2 { t.Fatalf("uninitialized status: %d/%d %v", current, latest, err) }
	if _, err := os.Stat(path); !os.IsNotExist(err) { t.Fatalf("status created database: %v", err) }
	current, latest, err = RunMigration(ctx, opts, "up", 0)
	if err != nil || current != 2 || latest != 2 { t.Fatalf("up: %d/%d %v", current, latest, err) }
	if current, _, err = RunMigration(ctx, opts, "up", 0); err != nil || current != 2 { t.Fatalf("repeat up: %d %v", current, err) }
	if current, _, err = RunMigration(ctx, opts, "down", 1); err != nil || current != 1 { t.Fatalf("down: %d %v", current, err) }
	if current, _, err = RunMigration(ctx, opts, "down", 1); err != nil || current != 1 { t.Fatalf("equal down: %d %v", current, err) }
	if current, _, err = RunMigration(ctx, opts, "up", 0); err != nil || current != 2 { t.Fatalf("re-up: %d %v", current, err) }
	if _, _, err = RunMigration(ctx, opts, "down", 0); err == nil || !strings.Contains(err.Error(), "cannot migrate below schema baseline 1") { t.Fatalf("baseline floor: %v", err) }
	if _, _, err = RunMigration(ctx, Options{Path: ":memory:"}, "status", 0); err == nil { t.Fatal("memory CLI accepted") }
	db, err := sql.Open("sqlite", path)
	if err != nil { t.Fatal(err) }
	if _, err := db.Exec(`INSERT INTO goose_db_version(version_id, is_applied, tstamp) VALUES (42, 1, CURRENT_TIMESTAMP)`); err != nil { t.Fatal(err) }
	_ = db.Close()
	if _, _, err = RunMigration(ctx, opts, "status", 0); err == nil { t.Fatal("future version accepted") }
	if _, err = Open(ctx, opts); err == nil { t.Fatal("server opened future version") }
}

func TestSQLiteBaselineFailureRollsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil { t.Fatal(err) }
	_, err = db.Exec(`CREATE TABLE items (
		id INTEGER PRIMARY KEY AUTOINCREMENT, row_index INTEGER, order_id TEXT, order_number TEXT,
		ecatalog_number TEXT, tanggal DATE, customer TEXT, area TEXT, nama_barang TEXT, jumlah TEXT,
		satuan TEXT, tanggal_pengiriman TEXT, lead_time_pengiriman TEXT, jumlah_terkirim TEXT,
		belum_terkirim TEXT, status_order TEXT, status_barang TEXT, keterangan TEXT, catatan TEXT
	); INSERT INTO items(id, status_order) VALUES(7, '-');
	CREATE TRIGGER deny_repair BEFORE UPDATE ON items BEGIN SELECT RAISE(ABORT, 'blocked repair'); END;`)
	if err != nil { t.Fatal(err) }
	_ = db.Close()
	if s, err := Open(context.Background(), Options{Path: path}); err == nil { _ = s.Close(); t.Fatal("expected repair failure") }
	db, err = sql.Open("sqlite", path)
	if err != nil { t.Fatal(err) }
	var status string
	if err := db.QueryRow(`SELECT status_order FROM items WHERE id=7`).Scan(&status); err != nil || status != "-" { t.Fatalf("legacy item changed: %q %v", status, err) }
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='orders'`).Scan(&count); err != nil || count != 0 { t.Fatalf("baseline DDL persisted: %d %v", count, err) }
	if _, err := db.Exec(`DROP TRIGGER deny_repair`); err != nil { t.Fatal(err) }
	_ = db.Close()
	s, err := Open(context.Background(), Options{Path: path})
	if err != nil { t.Fatal(err) }
	defer s.Close()
	if err := s.db.QueryRow(`SELECT status_order FROM items WHERE id=7`).Scan(&status); err != nil || status != "BELUM SELESAI" { t.Fatalf("retry: %q %v", status, err) }
}

func TestSQLiteDeliverySortMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "migration.db")
	db, err := openSQLite(path, false)
	if err != nil { t.Fatal(err) }
	provider, err := sqliteProvider(db)
	if err != nil { t.Fatal(err) }
	if _, err := provider.UpTo(ctx, 1); err != nil { t.Fatal(err) }
	_, err = db.Exec(`INSERT INTO items (id, row_index, order_id, customer) VALUES (9, 1, 'order', 'customer');
		INSERT INTO deliveries (id, item_id, delivery_date, shipped_quantity) VALUES
		(10, 9, '07/01/2026', '3'), (11, 9, '2026-02-03', '1'), (12, 9, 'not scheduled', '0')`)
	if err != nil { t.Fatal(err) }
	if _, err := provider.Up(ctx); err != nil { t.Fatal(err) }
	check := func(order string, expected []string) {
		t.Helper()
		deliveries, total, err := (&Storage{db: &queryDB{DB: db, driver: SQLite}}).GetDeliveries(ctx, DeliveryFilter{Sort: "date", Order: order})
		if err != nil || total != 3 { t.Fatalf("deliveries: %d %v", total, err) }
		for i, date := range expected {
			if deliveries[i].DeliveryDate != date { t.Fatalf("%s at %d: %+v", order, i, deliveries) }
		}
	}
	check("asc", []string{"2026-01-07", "2026-02-03", "not scheduled"})
	check("desc", []string{"2026-02-03", "2026-01-07", "not scheduled"})
	if err := db.Close(); err != nil { t.Fatal(err) }
	opts := Options{Path: path}
	if current, _, err := RunMigration(ctx, opts, "down", 1); err != nil || current != 1 { t.Fatalf("down: %d %v", current, err) }
	if s, err := Open(ctx, opts); err == nil { _ = s.Close(); t.Fatal("opened outdated schema") }
	db, err = openSQLite(path, false)
	if err != nil { t.Fatal(err) }
	var columns int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('deliveries') WHERE name='delivery_sort_date'`).Scan(&columns); err != nil || columns != 0 { t.Fatalf("down column: %d %v", columns, err) }
	var raw, qty string
	if err := db.QueryRow(`SELECT delivery_date, shipped_quantity FROM deliveries WHERE id=10`).Scan(&raw, &qty); err != nil || raw != "07/01/2026" || qty != "3" { t.Fatalf("down data: %q %q %v", raw, qty, err) }
	if err := db.Close(); err != nil { t.Fatal(err) }
	if current, _, err := RunMigration(ctx, opts, "up", 0); err != nil || current != 2 { t.Fatalf("re-up: %d %v", current, err) }
	db, err = openSQLite(path, false)
	if err != nil { t.Fatal(err) }
	defer db.Close()
	check("asc", []string{"2026-01-07", "2026-02-03", "not scheduled"})
}

func TestSQLiteDeliverySortBackfillFailure(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "failed.db")
	db, err := openSQLite(path, false)
	if err != nil { t.Fatal(err) }
	provider, err := sqliteProvider(db)
	if err != nil { t.Fatal(err) }
	if _, err := provider.UpTo(ctx, 1); err != nil { t.Fatal(err) }
	_, err = db.Exec(`INSERT INTO items(id) VALUES(1); INSERT INTO deliveries(id,item_id,delivery_date,shipped_quantity) VALUES(2,1,'07/01/2026','3');
		CREATE TRIGGER deny_sort BEFORE UPDATE ON deliveries BEGIN SELECT RAISE(ABORT,'blocked'); END`)
	if err != nil { t.Fatal(err) }
	if _, err := provider.Up(ctx); err == nil { t.Fatal("backfill unexpectedly succeeded") }
	var columns int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('deliveries') WHERE name='delivery_sort_date'`).Scan(&columns); err != nil || columns != 0 { t.Fatalf("failed DDL persisted: %d %v", columns, err) }
	if current, err := schemaVersion(ctx, db); err != nil || current != 1 { t.Fatalf("failed version: %d %v", current, err) }
	if _, err := db.Exec(`DROP TRIGGER deny_sort`); err != nil { t.Fatal(err) }
	if _, err := provider.Up(ctx); err != nil { t.Fatal(err) }
	if err := db.Close(); err != nil { t.Fatal(err) }
}

func TestDeliverySortKey(t *testing.T) {
	for raw, want := range map[string]string{
		"2026-02-03extra": "2026-02-03", "07/01/2026": "2026-01-07",
		"7/01/2026": "2026-01-07", "07/1/2026": "2026-01-07", "7/1/2026": "2026-01-07",
		"7/0/2026": "", "07/0/2026": "2026-00-07", "invalid": "", "2026-2-03": "",
	} {
		if got := deliverySortKey(raw); got != want { t.Errorf("%q: got %q, want %q", raw, got, want) }
	}
}
