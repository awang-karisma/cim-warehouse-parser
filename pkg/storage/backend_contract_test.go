package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/pressly/goose/v3"
)

func postgresFixture(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dsn := os.Getenv("WAREHOUSE_TEST_POSTGRES_URL")
	if dsn == "" { t.Skip("WAREHOUSE_TEST_POSTGRES_URL not set") }
	ctx := context.Background()
	admin, err := openPostgres(ctx, dsn)
	if err != nil { t.Fatalf("PostgreSQL fixture unavailable: %v", err) }
	var token [8]byte
	if _, err := rand.Read(token[:]); err != nil { t.Fatal(err) }
	schema := "warehouse_test_" + hex.EncodeToString(token[:])
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil { t.Fatal(err) }
	t.Cleanup(func() {
		if _, err := admin.ExecContext(ctx, `DROP SCHEMA "`+schema+`" CASCADE`); err != nil { t.Errorf("drop fixture schema: %v", err) }
		_ = admin.Close()
	})
	u, err := url.Parse(dsn)
	if err != nil { t.Fatal(err) }
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	db, err := openPostgres(ctx, u.String())
	if err != nil { t.Fatalf("open isolated fixture: %v", err) }
	t.Cleanup(func() { _ = db.Close() })
	return db, u.String()
}

func TestPostgresMigrationProvider(t *testing.T) {
	db, _ := postgresFixture(t)
	ctx := context.Background()
	provider, err := postgresProvider(db)
	if err != nil { t.Fatal(err) }
	if _, err := provider.UpTo(ctx, 1); err != nil { t.Fatalf("baseline: %v", err) }
	if _, err := db.ExecContext(ctx, `INSERT INTO items(id) VALUES(1); INSERT INTO deliveries(id,item_id,delivery_date,shipped_quantity) VALUES(1,1,'07/01/2026','3')`); err != nil { t.Fatal(err) }
	if _, err := provider.Up(ctx); err != nil { t.Fatalf("up: %v", err) }
	var key string
	if err := db.QueryRowContext(ctx, `SELECT delivery_sort_date FROM deliveries WHERE id=1`).Scan(&key); err != nil || key != "2026-01-07" { t.Fatalf("sort key %q: %v", key, err) }
	if _, err := provider.DownTo(ctx, 1); err != nil { t.Fatalf("down: %v", err) }
	if _, err := provider.Up(ctx); err != nil { t.Fatalf("re-up: %v", err) }
	if err := db.QueryRowContext(ctx, `SELECT delivery_sort_date FROM deliveries WHERE id=1`).Scan(&key); err != nil || key != "2026-01-07" { t.Fatalf("restored key %q: %v", key, err) }
	var days string
	if err := db.QueryRowContext(ctx, `SELECT work_days FROM workday_policies WHERE effective_from='0001-01-01'`).Scan(&days); err != nil { t.Fatal(fmt.Errorf("baseline policy: %w", err)) }
}

func TestBackendContract(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		store, err := Open(context.Background(), Options{Driver: SQLite, Path: filepath.Join(t.TempDir(), "contract.db")})
		if err != nil { t.Fatal(err) }
		defer store.Close()
		testBackendRuntime(t, store)
	})
	t.Run("postgres", func(t *testing.T) {
		db, dsn := postgresFixture(t)
		provider, err := postgresProvider(db)
		if err != nil { t.Fatal(err) }
		if _, err := provider.Up(context.Background()); err != nil { t.Fatal(err) }
		store, err := Open(context.Background(), Options{Driver: Postgres, DSN: dsn})
		if err != nil { t.Fatal(err) }
		defer store.Close()
		testBackendRuntime(t, store)
	})
}

func testBackendRuntime(t *testing.T, store *Storage) {
	t.Helper()
	ctx := context.Background()
	day := model.ParseDate("2026-01-02")
	orders := []model.Order{{ID: "ORD-1", Tanggal: day, Customer: "O'Neil\\^ Clinic", Area: "Mataram", Items: []model.OrderItem{{RowIndex: 2, NamaBarang: "Needles", Jumlah: "2 box", TanggalPengiriman: "07/01/2026 (1)"}, {RowIndex: 3, NamaBarang: "Unknown", Jumlah: "unknown"}}}}
	items := []model.NormalizedItem{
		{RowIndex: 2, OrderID: "ORD-1", Tanggal: day, Customer: "O'Neil\\^ Clinic", Area: "Mataram", NamaBarang: "Needles", Jumlah: "2 box", BelumTerkirim: "2 box", StatusOrder: "BELUM SELESAI", StatusBarang: "STOK GUDANG", TanggalPengiriman: "07/01/2026 (1)"},
		{RowIndex: 3, OrderID: "ORD-1", Tanggal: day, Customer: "O'Neil\\^ Clinic", Area: "Mataram", NamaBarang: "Unknown", Jumlah: "unknown", BelumTerkirim: "unknown", StatusOrder: "BELUM SELESAI", StatusBarang: "STOK GUDANG"},
	}
	if err := store.SyncMirror(ctx, items, orders); err != nil { t.Fatalf("sync: %v", err) }
	got, count, err := store.GetOrders(ctx, OrderFilter{Customer: "O'Neil\\^"})
	if err != nil || count != 1 || len(got) != 1 || len(got[0].Items) != 2 { t.Fatalf("orders: %d %+v %v", count, got, err) }
	ops, err := store.GetDashboardOperations(ctx)
	if err != nil || ops.ShelfReadyItems != 1 { t.Fatalf("dashboard: %+v %v", ops, err) }
	points, err := store.GetDailyOrderStatusChanges(ctx, "0001-01-01", "9999-12-31")
	if err != nil || len(points) != 1 || points[0].EnteredStatusCounts["BELUM SELESAI"] != 1 { t.Fatalf("daily status: %+v %v", points, err) }
	matched, matchedCount, err := store.GetItems(ctx, ItemFilter{ReadyToDispatch: true, Customer: "O'Neil\\^", Offset: 0})
	if err != nil || matchedCount != 1 || len(matched) != 1 { t.Fatalf("ready items: %d %+v %v", matchedCount, matched, err) }
	offsetItems, offsetTotal, err := store.GetItems(ctx, ItemFilter{Offset: 1})
	if err != nil || offsetTotal != 2 || len(offsetItems) != 1 { t.Fatalf("offset items: %d %+v %v", offsetTotal, offsetItems, err) }
	deliveries, deliveryCount, err := store.GetDeliveries(ctx, DeliveryFilter{Order: "asc"})
	if err != nil || deliveryCount != 1 || deliveries[0].DeliveryDate != "2026-01-07" { t.Fatalf("deliveries: %d %+v %v", deliveryCount, deliveries, err) }
	if _, err := store.GetDeliveryStats(ctx); err != nil { t.Fatal(err) }
	summary, err := store.GetDashboardSummary(ctx, "2026-01-01", "2026-01-31")
	if err != nil || summary.TotalOrders != 1 || len(summary.DailyOrders) != 1 { t.Fatalf("summary: %+v %v", summary, err) }
	if _, err := store.GetDashboardPressure(ctx, "2026-01-01", "2026-01-31"); err != nil { t.Fatal(err) }
	if policies, err := store.GetWorkdayPolicies(ctx); err != nil || len(policies) == 0 { t.Fatalf("policies: %+v %v", policies, err) }
	if err := store.SetWorkdayPolicy(ctx, "2026-01-01", []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday"}); err != nil { t.Fatalf("set workday policy: %v", err) }
	dbStatus, err := store.GetDatabaseStatus(ctx)
	if err != nil || !dbStatus.Connected || dbStatus.SchemaVersion != 2 || dbStatus.RequiredVersion != 2 || dbStatus.Engine == "" || dbStatus.Location == "" || dbStatus.Stats["pool_connections"] == "" {
		t.Fatalf("database status: %+v %v", dbStatus, err)
	}
	if dbStatus.Driver == string(Postgres) && (dbStatus.Stats["database"] == "" || dbStatus.Stats["schema"] == "" || dbStatus.Stats["database_size"] == "" || strings.Contains(dbStatus.Location, "@")) {
		t.Fatalf("postgres status stats/redaction: %+v", dbStatus)
	}
	if dbStatus.Driver == string(SQLite) && (dbStatus.Stats["journal_mode"] == "" || dbStatus.Stats["page_size"] == "" || dbStatus.Stats["database_size"] == "") {
		t.Fatalf("sqlite status stats: %+v", dbStatus)
	}
	u, err := store.UpsertUser(ctx, "Admin@Example.test", "Admin", "")
	if err != nil { t.Fatal(err) }
	v, err := store.UpsertUser(ctx, "admin@example.test", "Updated", "")
	if err != nil || v.ID != u.ID { t.Fatalf("user upsert: %+v %v", v, err) }
	if err := store.SetCustomerDetails(ctx, "Alias", nil, nil, "alias address", "", ""); err != nil { t.Fatal(err) }
	if err := store.SetCustomerDetails(ctx, "Canonical", nil, nil, "canonical address", "", ""); err != nil { t.Fatal(err) }
	if err := store.SetCustomerAlias(ctx, "Alias", "Canonical", ""); err != nil { t.Fatal(err) }
	if err := store.SetCustomerAlias(ctx, "aLiAs", "Canonical", ""); err != nil { t.Fatal(err) }
	aliases, err := store.GetCustomerAliasesFlat(ctx)
	if err != nil || len(aliases) != 1 { t.Fatalf("folded aliases: %+v %v", aliases, err) }
	loc, err := store.GetCustomerLocationRow(ctx, "Canonical")
	if err != nil || loc == nil || loc.Address != "canonical address" { t.Fatalf("canonical location: %+v %v", loc, err) }
	po := []model.PurchaseOrderItem{{RowIndex: 1, Tanggal: day, Pemasok: "Zebra", NamaBarang: "Needle", StatusOrder: "DONE"}, {RowIndex: 2, Tanggal: day, Pemasok: "alpha", NamaBarang: "Needle", StatusOrder: "PROSES"}}
	if err := store.SyncPurchaseOrders(ctx, po); err != nil { t.Fatal(err) }
	list, err := store.GetPurchaseOrderItems(ctx, model.PurchaseOrderFilter{Query: "need"})
	if err != nil || len(list.Items) != 2 || len(list.Suppliers) != 2 || list.Suppliers[0] != "alpha" { t.Fatalf("purchase orders: %+v %v", list, err) }
	role, err := store.CreateRole(ctx, AccessContext{AuthDisabled: true}, RoleInput{Name: "Picker", Permissions: []string{}})
	if err != nil || role.ID <= 3 { t.Fatalf("role: %+v %v", role, err) }
	if _, err := store.CreateRole(ctx, AccessContext{AuthDisabled: true}, RoleInput{Name: "pIcKeR", Permissions: []string{}}); !errors.Is(err, ErrConflict) { t.Fatalf("duplicate role: %v", err) }
	if roles, err := store.GetRoles(ctx, AccessContext{AuthDisabled: true}); err != nil || len(roles) < 4 { t.Fatalf("roles: %+v %v", roles, err) }
	if _, err := store.GetUserDirectory(ctx, AccessContext{AuthDisabled: true}); err != nil { t.Fatal(err) }
	if _, err := store.CreateLabelLayoutPreset(ctx, model.LabelLayoutPreset{Name: "Compact", LabelLayout: `{}`}); err != nil { t.Fatal(err) }
	profile := model.DataloggerProfile{Name: "Cold room", Config: model.DataloggerConfiguration{IntervalSeconds: 60, StartMode: string(model.DataloggerStartModeManual), StartDelaySeconds: 90}}
	if _, err := store.CreateDataloggerProfile(ctx, profile); err != nil { t.Fatal(err) }
	profile.Name = "COLD ROOM"
	if _, err := store.CreateDataloggerProfile(ctx, profile); !errors.Is(err, ErrValidation) { t.Fatalf("duplicate profile: %v", err) }
	session := &model.DataloggerSession{Name: "Cold room"}
	if _, err := store.CreateDataloggerSession(ctx, session, []model.DataloggerRecord{{Timestamp: "2026-01-01T00:00:00Z", Temperature: 3}}); err != nil { t.Fatal(err) }
	runID, err := store.CreateDeliveryRun(ctx, model.DeliveryRun{DriverName: "Driver", DeliveryDate: "2026-01-03", Items: []model.DeliveryRunItem{{OrderID: "ORD-1", Customer: "Clinic", NamaBarang: "Needles", PlannedQty: "1"}}})
	if err != nil { t.Fatal(err) }
	run, err := store.GetDeliveryRunByID(ctx, runID)
	if err != nil || len(run.Items) != 1 { t.Fatalf("run: %+v %v", run, err) }
	if _, err := store.ToggleDeliveryRunItemPicked(ctx, runID, run.Items[0].ID, true); err != nil { t.Fatal(err) }
}

func TestPostgresNumericCompatibility(t *testing.T) {
	pg, _ := postgresFixture(t)
	ctx := context.Background()
	provider, err := postgresProvider(pg)
	if err != nil { t.Fatal(err) }
	if _, err := provider.Up(ctx); err != nil { t.Fatal(err) }
	sqlite, err := sql.Open("sqlite", ":memory:")
	if err != nil { t.Fatal(err) }
	defer sqlite.Close()
	for _, input := range []string{"2 box", "unknown", " -2.5e1 kg", "+.5", "2e+ box", "1e9999", "-1e-9999", "  .0003foo", "\t-1e9999", "5e-324"} {
		var want, got float64
		if err := sqlite.QueryRowContext(ctx, `SELECT CAST(? AS REAL)`, input).Scan(&want); err != nil { t.Fatal(err) }
		if err := pg.QueryRowContext(ctx, `SELECT warehouse_real($1)`, input).Scan(&got); err != nil { t.Fatalf("%q: %v", input, err) }
		if want != got || (want == 0 && math.Signbit(want) != math.Signbit(got)) { t.Errorf("%q: SQLite %v PostgreSQL %v", input, want, got) }
	}
}

func TestBackendMigrationContract(t *testing.T) {
	for _, driver := range []Driver{SQLite, Postgres} {
		t.Run(string(driver), func(t *testing.T) {
			ctx := context.Background()
			var db *sql.DB
			opts := Options{Driver: driver, Path: filepath.Join(t.TempDir(), "migration.db")}
			var err error
			if driver == SQLite {
				db, err = openSQLite(opts.Path, false)
				if err != nil { t.Fatal(err) }
				t.Cleanup(func() { _ = db.Close() })
			} else {
				db, opts.DSN = postgresFixture(t)
			}
			var provider *goose.Provider
			if driver == SQLite { provider, err = sqliteProvider(db) } else { provider, err = postgresProvider(db) }
			if err != nil { t.Fatal(err) }
			if _, err := provider.UpTo(ctx, 1); err != nil { t.Fatal(err) }
			_, err = db.ExecContext(ctx, `INSERT INTO items(id, row_index, customer) VALUES(1, 2, 'customer');
				INSERT INTO deliveries(id,item_id,delivery_date,shipped_quantity) VALUES
				(10,1,'07/01/2026','3'),(11,1,'2026-02-03','1'),(12,1,'not scheduled','0');
				INSERT INTO roles(id,name,is_system) VALUES(42,'Migration role',0)`)
			if err != nil { t.Fatal(err) }
			if _, err := provider.Up(ctx); err != nil { t.Fatal(err) }
			store := &Storage{db: &queryDB{DB: db, driver: driver}}
			check := func(direction string, dates []string) {
				t.Helper()
				got, total, err := store.GetDeliveries(ctx, DeliveryFilter{Order: direction})
				if err != nil || total != 3 { t.Fatalf("deliveries: %d %v", total, err) }
				for i, want := range dates { if got[i].DeliveryDate != want { t.Fatalf("%s ordering: %+v", direction, got) } }
			}
			check("asc", []string{"2026-01-07", "2026-02-03", "not scheduled"})
			check("desc", []string{"2026-02-03", "2026-01-07", "not scheduled"})
			if current, _, err := RunMigration(ctx, opts, "down", 1); err != nil || current != 1 { t.Fatalf("down: %d %v", current, err) }
			if _, err := provider.Down(ctx); err == nil || !strings.Contains(err.Error(), "cannot migrate below schema baseline 1") { t.Fatalf("baseline callback: %v", err) }
			if _, err := db.ExecContext(ctx, `SELECT delivery_sort_date FROM deliveries`); err == nil { t.Fatal("sort column survived downgrade") }
			var raw, qty, name string
			if err := db.QueryRowContext(ctx, `SELECT delivery_date, shipped_quantity FROM deliveries WHERE id=10`).Scan(&raw, &qty); err != nil || raw != "07/01/2026" || qty != "3" { t.Fatalf("raw shipment: %q %q %v", raw, qty, err) }
			if err := db.QueryRowContext(ctx, `SELECT name FROM roles WHERE id=42`).Scan(&name); err != nil || name != "Migration role" { t.Fatalf("role: %q %v", name, err) }
			if reopened, err := Open(ctx, opts); err == nil { _ = reopened.Close(); t.Fatal("opened old schema") }
			if current, _, err := RunMigration(ctx, opts, "up", 0); err != nil || current != 2 { t.Fatalf("re-up: %d %v", current, err) }
			check("asc", []string{"2026-01-07", "2026-02-03", "not scheduled"})
			if _, _, err := RunMigration(ctx, opts, "down", 0); err == nil { t.Fatal("baseline downgrade accepted") }
		})
	}
}

func TestBackendMigrationRollback(t *testing.T) {
	for _, driver := range []Driver{SQLite, Postgres} {
		t.Run(string(driver), func(t *testing.T) {
			ctx := context.Background()
			var db *sql.DB
			var err error
			if driver == SQLite {
				db, err = openSQLite(filepath.Join(t.TempDir(), "failure.db"), false)
				if err != nil { t.Fatal(err) }
				t.Cleanup(func() { _ = db.Close() })
			} else { db, _ = postgresFixture(t) }
			var provider *goose.Provider
			if driver == SQLite { provider, err = sqliteProvider(db) } else { provider, err = postgresProvider(db) }
			if err != nil { t.Fatal(err) }
			if _, err := provider.UpTo(ctx, 1); err != nil { t.Fatal(err) }
			if _, err := db.ExecContext(ctx, `INSERT INTO items(id) VALUES(1); INSERT INTO deliveries(id,item_id,delivery_date,shipped_quantity) VALUES(2,1,'07/01/2026','3')`); err != nil { t.Fatal(err) }
			trigger := `CREATE TRIGGER reject_sort BEFORE UPDATE ON deliveries BEGIN SELECT RAISE(ABORT, 'blocked'); END`
			if driver == Postgres { trigger = `CREATE FUNCTION reject_sort_fn() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'blocked'; END $$; CREATE TRIGGER reject_sort BEFORE UPDATE ON deliveries FOR EACH ROW EXECUTE FUNCTION reject_sort_fn()` }
			if _, err := db.ExecContext(ctx, trigger); err != nil { t.Fatal(err) }
			if _, err := provider.Up(ctx); err == nil { t.Fatal("backfill unexpectedly succeeded") }
			if _, err := db.ExecContext(ctx, `SELECT delivery_sort_date FROM deliveries`); err == nil { t.Fatal("failed migration left sort column") }
			var current int64
			if driver == SQLite { current, err = schemaVersion(ctx, db) } else { current, err = postgresSchemaVersion(ctx, db) }
			if err != nil || current != 1 { t.Fatalf("failed migration version: %d %v", current, err) }
			var raw, qty string
			if err := db.QueryRowContext(ctx, `SELECT delivery_date,shipped_quantity FROM deliveries WHERE id=2`).Scan(&raw, &qty); err != nil || raw != "07/01/2026" || qty != "3" { t.Fatalf("shipment changed: %q %q %v", raw, qty, err) }
			drop := `DROP TRIGGER reject_sort`
			if driver == Postgres { drop = `DROP TRIGGER reject_sort ON deliveries; DROP FUNCTION reject_sort_fn()` }
			if _, err := db.ExecContext(ctx, drop); err != nil { t.Fatal(err) }
			if _, err := provider.Up(ctx); err != nil { t.Fatal(err) }
		})
	}
}

func TestPostgresRejectsUnknownSchema(t *testing.T) {
	db, dsn := postgresFixture(t)
	ctx := context.Background()
	opts := Options{Driver: Postgres, DSN: dsn}
	if current, latest, err := RunMigration(ctx, opts, "status", 0); err != nil || current != 0 || latest != 2 { t.Fatalf("fresh status: %d/%d %v", current, latest, err) }
	if s, err := Open(ctx, opts); err == nil { _ = s.Close(); t.Fatal("fresh schema opened without migration") }
	if _, err := db.ExecContext(ctx, `CREATE TABLE unrelated(id INTEGER)`); err != nil { t.Fatal(err) }
	if _, _, err := RunMigration(ctx, opts, "up", 0); err == nil { t.Fatal("unknown nonempty schema accepted") }
	if current, _, err := RunMigration(ctx, opts, "status", 0); err != nil || current != 0 { t.Fatalf("failed bootstrap version: %d %v", current, err) }
}

func TestPostgresConnectionErrorRedaction(t *testing.T) {
	const secret = "sentinel-database-password"
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _, err := RunMigration(ctx, Options{Driver: Postgres, DSN: "postgres://user:"+secret+"@127.0.0.1:1/database?sslmode=disable"}, "status", 0)
	if err == nil || strings.Contains(err.Error(), secret) { t.Fatalf("connection error was absent or leaked password: %v", err) }
}
