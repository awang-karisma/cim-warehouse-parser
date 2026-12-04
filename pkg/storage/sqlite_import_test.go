package storage

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

var importTestTables = []string{
	"orders", "items", "deliveries", "sync_history", "sync_status_snapshots", "daily_order_status_days", "daily_order_statuses", "customer_aliases", "customer_locations", "app_settings", "workday_policies", "accurate_session", "page_designs", "label_layout_presets", "delivery_drivers", "delivery_runs", "delivery_run_items", "datalogger_sessions", "datalogger_records", "datalogger_profiles", "purchase_order_items", "roles", "role_permissions", "users",
}

func importTestUp(t *testing.T, opts Options) {
	t.Helper()
	if _, _, err := RunMigration(context.Background(), opts, "up", 0); err != nil {
		t.Fatalf("db up: %v", err)
	}
}

func importTestSource(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "source.db")
	importTestUp(t, Options{Driver: SQLite, Path: path})
	db, err := openSQLite(path, "rw")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	statements := []string{
		`INSERT INTO orders(id,customer,tanggal,updated_at) VALUES('ORD-MIGRATION','Migration customer','2026-01-07','2026-01-07 12:30:00+02:00')`,
		`INSERT INTO items(id,order_id,nama_barang,tanggal) VALUES(12,'ORD-MIGRATION','Needles','2026-01-07')`,
		`INSERT INTO deliveries(id,item_id,delivery_date,delivery_sort_date,shipped_quantity) VALUES(13,12,'07/01/2026','2026-01-07','3 box')`,
		`INSERT INTO roles(id,name,is_system) VALUES(42,'Migration role',0),(99,'Deleted role',0)`,
		`DELETE FROM roles WHERE id=99`,
		`INSERT INTO role_permissions(role_id,permission) VALUES(42,'orders.view')`,
		`INSERT INTO users(id,email,name,role_id) VALUES(17,'migration@example.com','Migrated user',42)`,
		`UPDATE workday_policies SET work_days='[1,3,5]' WHERE effective_from='0001-01-01'`,
		`UPDATE accurate_session SET email='integration@example.com',tenant='tenant-1',official_session='session-1' WHERE id=1`,
		`INSERT INTO datalogger_sessions(id,name,record_count) VALUES(5,'Migration logger',257)`,
	}
	for _, stmt := range statements {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed source: %v", err)
		}
	}
	for i := 1; i <= 257; i++ {
		if _, err := db.Exec(`INSERT INTO datalogger_records(id,session_id,timestamp,temperature,humidity,flags) VALUES(?,5,?,?,NULL,?)`, i, fmt.Sprintf("record-%03d", i), float64(i)/10, fmt.Sprintf("flag-%03d", i)); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func importTestCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func importTestError(t *testing.T, opts Options, action, want string) {
	t.Helper()
	_, _, err := RunMigration(context.Background(), opts, action, 0)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("%s error = %v, want %q", action, err, want)
	}
}

func TestSQLitePostgresImport(t *testing.T) {
	ctx := context.Background()
	t.Run("copy and idempotence", func(t *testing.T) {
		db, dsn := postgresFixture(t)
		path := importTestSource(t)
		pg := Options{Driver: Postgres, DSN: dsn}
		both := Options{Driver: Postgres, DSN: dsn, Path: path}
		importTestUp(t, pg)
		store, err := Open(ctx, both)
		if err == nil {
			store.Close()
			t.Fatal("startup accepted incomplete import")
		}
		if !strings.Contains(err.Error(), "data migration is not complete") {
			t.Fatalf("startup: %v", err)
		}
		if n := importTestCount(t, db, `SELECT count(*) FROM orders`); n != 0 {
			t.Fatalf("orders before import: %d", n)
		}
		if n := importTestCount(t, db, `SELECT count(*) FROM app_settings WHERE key='warehouse.sqlite_import_source'`); n != 0 {
			t.Fatalf("marker before import: %d", n)
		}
		importTestUp(t, both)

		rows, err := db.Query(`SELECT table_name FROM information_schema.tables WHERE table_schema=current_schema() AND table_type='BASE TABLE' AND table_name <> 'goose_db_version'`)
		if err != nil {
			t.Fatal(err)
		}
		var tables []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			tables = append(tables, name)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
		wantTables := append([]string(nil), importTestTables...)
		sort.Strings(wantTables)
		sort.Strings(tables)
		if !reflect.DeepEqual(tables, wantTables) {
			t.Fatalf("application table inventory = %v, want %v", tables, wantTables)
		}

		var customer, date, quantity, sortDate, email, permission, workdays, tenant, session string
		var roleID int
		var updated time.Time
		err = db.QueryRow(`SELECT o.customer,d.delivery_date,d.shipped_quantity,d.delivery_sort_date,u.email,u.role_id,rp.permission,o.updated_at FROM orders o JOIN items i ON i.order_id=o.id JOIN deliveries d ON d.item_id=i.id JOIN users u ON u.role_id=42 JOIN role_permissions rp ON rp.role_id=u.role_id WHERE o.id='ORD-MIGRATION'`).Scan(&customer, &date, &quantity, &sortDate, &email, &roleID, &permission, &updated)
		if err != nil {
			t.Fatal(err)
		}
		if customer != "Migration customer" || date != "07/01/2026" || quantity != "3 box" || sortDate != "2026-01-07" || email != "migration@example.com" || roleID != 42 || permission != "orders.view" || !updated.Equal(time.Date(2026, 1, 7, 10, 30, 0, 0, time.UTC)) {
			t.Fatalf("imported linked rows: %q %q %q %q %q %d %q %v", customer, date, quantity, sortDate, email, roleID, permission, updated)
		}
		if err := db.QueryRow(`SELECT work_days FROM workday_policies WHERE effective_from='0001-01-01'`).Scan(&workdays); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(`SELECT tenant,official_session FROM accurate_session WHERE id=1`).Scan(&tenant, &session); err != nil {
			t.Fatal(err)
		}
		if workdays != "[1,3,5]" || tenant != "tenant-1" || session != "session-1" {
			t.Fatalf("settings: %q %q %q", workdays, tenant, session)
		}
		if n := importTestCount(t, db, `SELECT count(*) FROM datalogger_records WHERE session_id=5`); n != 257 {
			t.Fatalf("record count %d", n)
		}
		for _, id := range []int{1, 257} {
			var stamp, flags string
			var temp float64
			var humidity sql.NullFloat64
			if err := db.QueryRow(`SELECT timestamp,temperature,humidity,flags FROM datalogger_records WHERE id=$1 AND session_id=5`, id).Scan(&stamp, &temp, &humidity, &flags); err != nil {
				t.Fatal(err)
			}
			if stamp != fmt.Sprintf("record-%03d", id) || flags != fmt.Sprintf("flag-%03d", id) || temp != float64(id)/10 || humidity.Valid {
				t.Fatalf("record %d: %q %v %v %q", id, stamp, temp, humidity, flags)
			}
		}
		var next int64
		if err := db.QueryRow(`INSERT INTO roles(name,is_system) VALUES('After import',0) RETURNING id`).Scan(&next); err != nil {
			t.Fatal(err)
		}
		if next <= 99 {
			t.Fatalf("role ID %d did not preserve high-water mark", next)
		}
		if _, err := db.Exec(`UPDATE orders SET customer='PostgreSQL edit' WHERE id='ORD-MIGRATION'`); err != nil {
			t.Fatal(err)
		}
		importTestUp(t, both)
		store, err = Open(ctx, both)
		if err != nil {
			t.Fatal(err)
		}
		store.Close()
		if err := db.QueryRow(`SELECT customer FROM orders WHERE id='ORD-MIGRATION'`).Scan(&customer); err != nil || customer != "PostgreSQL edit" {
			t.Fatalf("rerun overwrote edit: %q %v", customer, err)
		}
		if n := importTestCount(t, db, `SELECT count(*) FROM datalogger_records`); n != 257 {
			t.Fatalf("rerun records: %d", n)
		}
		src, err := openSQLite(path, "ro")
		if err != nil {
			t.Fatal(err)
		}
		if err := src.QueryRow(`SELECT customer FROM orders WHERE id='ORD-MIGRATION'`).Scan(&customer); err != nil || customer != "Migration customer" {
			t.Fatalf("source changed: %q %v", customer, err)
		}
		src.Close()
		invalid := both
		invalid.Path = filepath.Join(t.TempDir(), "missing.db")
		if _, _, err := RunMigration(ctx, invalid, "status", 0); err != nil {
			t.Fatalf("status opened source: %v", err)
		}
		other := both
		other.Path = importTestSource(t)
		importTestError(t, other, "up", "different SQLite source")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		store, err = Open(ctx, both)
		if err == nil {
			store.Close()
			t.Fatal("startup accepted missing configured source")
		}
		store, err = Open(ctx, pg)
		if err != nil {
			t.Fatal(err)
		}
		store.Close()
		if err := db.QueryRow(`SELECT customer FROM orders WHERE id='ORD-MIGRATION'`).Scan(&customer); err != nil || customer != "PostgreSQL edit" {
			t.Fatalf("postgres-only data: %q %v", customer, err)
		}
	})

	for _, tc := range []struct{ name, statement, table string }{
		{"occupied", `INSERT INTO customer_aliases(alias,canonical) VALUES('alias','customer')`, "customer_aliases"},
		{"modified seed", `UPDATE roles SET description='changed' WHERE id=1`, "roles"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, dsn := postgresFixture(t)
			path := importTestSource(t)
			pg := Options{Driver: Postgres, DSN: dsn}
			importTestUp(t, pg)
			if _, err := db.Exec(tc.statement); err != nil {
				t.Fatal(err)
			}
			pg.Path = path
			importTestError(t, pg, "up", "not seed-only")
			if n := importTestCount(t, db, `SELECT count(*) FROM orders`); n != 0 {
				t.Fatalf("imported orders: %d", n)
			}
			if tc.table == "roles" {
				if n := importTestCount(t, db, `SELECT count(*) FROM roles WHERE id=1 AND description='changed'`); n != 1 {
					t.Fatal("modified seed lost")
				}
			} else if n := importTestCount(t, db, `SELECT count(*) FROM customer_aliases WHERE alias='alias' AND canonical='customer'`); n != 1 {
				t.Fatal("existing row lost")
			}
		})
	}

	t.Run("late failure rolls back", func(t *testing.T) {
		db, dsn := postgresFixture(t)
		path := importTestSource(t)
		pg := Options{Driver: Postgres, DSN: dsn}
		importTestUp(t, pg)
		if _, err := db.Exec(`ALTER TABLE users ADD CONSTRAINT reject_import_email CHECK (email <> 'migration@example.com')`); err != nil {
			t.Fatal(err)
		}
		pg.Path = path
		if _, _, err := RunMigration(ctx, pg, "up", 0); err == nil {
			t.Fatal("expected constraint failure")
		}
		if n := importTestCount(t, db, `SELECT count(*) FROM orders`); n != 0 {
			t.Fatalf("orders survived rollback: %d", n)
		}
		if n := importTestCount(t, db, `SELECT count(*) FROM roles WHERE id IN (1,2,3) AND is_system=1`); n != 3 {
			t.Fatalf("seeds not restored: %d", n)
		}
		if n := importTestCount(t, db, `SELECT count(*) FROM app_settings WHERE key='warehouse.sqlite_import_source'`); n != 0 {
			t.Fatal("marker survived rollback")
		}
		if _, err := db.Exec(`ALTER TABLE users DROP CONSTRAINT reject_import_email`); err != nil {
			t.Fatal(err)
		}
		importTestUp(t, pg)
		if n := importTestCount(t, db, `SELECT count(*) FROM users WHERE email='migration@example.com' AND role_id=42`); n != 1 {
			t.Fatal("retry did not import user")
		}
	})

	for _, kind := range []string{"missing", "v1"} {
		t.Run(kind+" source", func(t *testing.T) {
			db, dsn := postgresFixture(t)
			path := filepath.Join(t.TempDir(), "source.db")
			if kind == "v1" {
				importTestUp(t, Options{Driver: SQLite, Path: path})
				if _, _, err := RunMigration(ctx, Options{Driver: SQLite, Path: path}, "down", 1); err != nil {
					t.Fatal(err)
				}
			}
			both := Options{Driver: Postgres, DSN: dsn, Path: path}
			if _, _, err := RunMigration(ctx, both, "up", 0); err == nil {
				t.Fatal("expected source failure")
			}
			if kind == "missing" {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("missing source created: %v", err)
				}
			} else {
				src, err := openSQLite(path, "ro")
				if err != nil {
					t.Fatal(err)
				}
				version, err := schemaVersion(ctx, src)
				if err != nil || version != 1 {
					t.Fatalf("source version %d: %v", version, err)
				}
				src.Close()
			}
			if n := importTestCount(t, db, `SELECT count(*) FROM roles WHERE id IN (1,2,3) AND is_system=1`); n != 3 {
				t.Fatalf("target seeds %d", n)
			}
			if n := importTestCount(t, db, `SELECT count(*) FROM app_settings WHERE key='warehouse.sqlite_import_source'`); n != 0 {
				t.Fatal("unexpected marker")
			}
			if current, _, err := RunMigration(ctx, Options{Driver: Postgres, DSN: dsn}, "status", 0); err != nil || current != latestSchema {
				t.Fatalf("target schema %d: %v", current, err)
			}
			both.Path = importTestSource(t)
			importTestUp(t, both)
			if n := importTestCount(t, db, `SELECT count(*) FROM orders WHERE id='ORD-MIGRATION'`); n != 1 {
				t.Fatal("retry missing order")
			}
		})
	}
}
