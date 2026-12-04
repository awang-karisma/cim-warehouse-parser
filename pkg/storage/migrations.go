package storage

import (
	"context"
	"encoding/json"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"github.com/awang-karisma/warehouse-parser/pkg/normalizer"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/pressly/goose/v3"
)

type Driver string

const (
	SQLite Driver = "sqlite"
	Postgres Driver = "postgres"
)

type Options struct {
	Driver Driver
	Path string
	DSN string
}

//go:embed migrations/sqlite/00001_baseline.sql migrations/postgres/00001_baseline.sql
var migrationResources embed.FS

const latestSchema int64 = 2

type sqliteMigration struct { db *sql.Tx }

func sqliteProvider(db *sql.DB) (*goose.Provider, error) {
	return goose.NewProvider(goose.DialectSQLite3, db, nil,
		goose.WithDisableGlobalRegistry(true),
		goose.WithGoMigrations(goose.NewGoMigration(1, &goose.GoFunc{RunTx: func(ctx context.Context, tx *sql.Tx) error {
			return (&sqliteMigration{db: tx}).migrate()
		}}, &goose.GoFunc{RunTx: func(context.Context, *sql.Tx) error {
			return errors.New("cannot migrate below schema baseline 1")
		}}), goose.NewGoMigration(2, &goose.GoFunc{RunTx: func(ctx context.Context, tx *sql.Tx) error { return sortMigrationUp(ctx, &queryTx{Tx: tx, driver: SQLite}) }}, &goose.GoFunc{RunTx: func(ctx context.Context, tx *sql.Tx) error { return sortMigrationDown(ctx, &queryTx{Tx: tx, driver: SQLite}) }})))
}

func postgresProvider(db *sql.DB) (*goose.Provider, error) {
	return goose.NewProvider(goose.DialectPostgres, db, nil, goose.WithDisableGlobalRegistry(true),
		goose.WithGoMigrations(
			goose.NewGoMigration(1, &goose.GoFunc{RunTx: postgresBaselineUp}, &goose.GoFunc{RunTx: func(context.Context, *sql.Tx) error { return errors.New("cannot migrate below schema baseline 1") }}),
			goose.NewGoMigration(2, &goose.GoFunc{RunTx: func(ctx context.Context, tx *sql.Tx) error { return sortMigrationUp(ctx, &queryTx{Tx: tx, driver: Postgres}) }}, &goose.GoFunc{RunTx: func(ctx context.Context, tx *sql.Tx) error { return sortMigrationDown(ctx, &queryTx{Tx: tx, driver: Postgres}) }}),
		))
}

func postgresBaselineUp(ctx context.Context, tx *sql.Tx) error {
	var occupied bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
		WHERE n.nspname=current_schema() AND c.relkind IN ('r','p','v','m','f','S')
		AND c.relname <> 'goose_db_version'
		AND NOT (c.relkind='S' AND c.oid = pg_get_serial_sequence('goose_db_version', 'id')::regclass)
	)`).Scan(&occupied); err != nil { return err }
	if occupied { return errors.New("PostgreSQL target schema is not empty") }
	schema, err := migrationResources.ReadFile("migrations/postgres/00001_baseline.sql")
	if err != nil { return err }
	if _, err := tx.ExecContext(ctx, string(schema)); err != nil { return err }
	days, err := json.Marshal(normalizer.BaselineWorkDays)
	if err != nil { return err }
	_, err = tx.ExecContext(ctx, `INSERT INTO workday_policies(effective_from, work_days) VALUES ('0001-01-01', $1)`, string(days))
	return err
}

func openPostgres(ctx context.Context, dsn string) (*sql.DB, error) {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") { return nil, errors.New("invalid PostgreSQL database URL") }
	config, err := pgx.ParseConfig(dsn)
	if err != nil { return nil, errors.New("invalid PostgreSQL database URL") }
	config.RuntimeParams["timezone"] = "UTC"
	db := stdlib.OpenDB(*config)
	if err := db.PingContext(ctx); err != nil { _ = db.Close(); return nil, errors.New("failed to connect to PostgreSQL") }
	return db, nil
}

func sortMigrationUp(ctx context.Context, tx *queryTx) error {
	if _, err := tx.ExecContext(ctx, `ALTER TABLE deliveries ADD COLUMN delivery_sort_date TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	type row struct { id int64; raw string }
	var last int64
	first := true
	for {
		var rows *sql.Rows
		var err error
		if first {
			rows, err = tx.QueryContext(ctx, `SELECT id, delivery_date FROM deliveries ORDER BY id LIMIT 500`)
		} else {
			rows, err = tx.QueryContext(ctx, `SELECT id, delivery_date FROM deliveries WHERE id > ? ORDER BY id LIMIT 500`, last)
		}
		if err != nil { return err }
		batch := make([]row, 0, 500)
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.raw); err != nil { _ = rows.Close(); return err }
			batch = append(batch, r)
		}
		if err := rows.Err(); err != nil { _ = rows.Close(); return err }
		if err := rows.Close(); err != nil { return err }
		for _, r := range batch {
			if _, err := tx.ExecContext(ctx, `UPDATE deliveries SET delivery_sort_date = ? WHERE id = ?`, deliverySortKey(r.raw), r.id); err != nil { return err }
		}
		if len(batch) < 500 { break }
		first = false
		last = batch[len(batch)-1].id
	}
	if tx.driver != SQLite { return nil }
	_, err := tx.ExecContext(ctx, `CREATE UNIQUE INDEX idx_customer_aliases_folded_alias ON customer_aliases(lower(alias));
		CREATE UNIQUE INDEX idx_customer_locations_folded_customer ON customer_locations(lower(customer));
		CREATE UNIQUE INDEX idx_users_folded_email ON users(lower(email))`)
	return err
}

func sortMigrationDown(ctx context.Context, tx *queryTx) error {
	if tx.driver == SQLite {
		if _, err := tx.ExecContext(ctx, `DROP INDEX idx_customer_aliases_folded_alias;
			DROP INDEX idx_customer_locations_folded_customer;
			DROP INDEX idx_users_folded_email`); err != nil { return err }
	}
	_, err := tx.ExecContext(ctx, `ALTER TABLE deliveries DROP COLUMN delivery_sort_date`)
	return err
}

// schemaVersion validates the applied Goose history against the compiled catalog
// without creating metadata. Goose's version zero is just an initialization marker.
func schemaVersion(ctx context.Context, db *sql.DB) (int64, error) {
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='goose_db_version')`).Scan(&exists); err != nil { return 0, err }
	if !exists { return 0, nil }
	return readSchemaHistory(ctx, db)
}

func postgresSchemaVersion(ctx context.Context, db *sql.DB) (int64, error) {
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_tables WHERE schemaname=current_schema() AND tablename='goose_db_version')`).Scan(&exists); err != nil { return 0, err }
	if !exists { return 0, nil }
	return readSchemaHistory(ctx, db)
}

func readSchemaHistory(ctx context.Context, db *sql.DB) (int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT version_id, is_applied FROM goose_db_version ORDER BY id DESC`)
	if err != nil { return 0, err }
	defer rows.Close()
	seen := map[int64]bool{}
	applied := map[int64]bool{}
	for rows.Next() {
		var v int64
		var yes bool
		if err := rows.Scan(&v, &yes); err != nil { return 0, err }
		if v < 0 || v > latestSchema { return 0, fmt.Errorf("unsupported schema version %d", v) }
		if !seen[v] { seen[v] = true; applied[v] = yes }
	}
	if err := rows.Err(); err != nil { return 0, err }
	var current int64
	for v := int64(1); v <= latestSchema; v++ {
		if applied[v] {
			if current != v-1 { return 0, fmt.Errorf("schema migration history has a gap at version %d", v-1) }
			current = v
		}
	}
	return current, nil
}

func sqliteMemory(path string) bool { return strings.HasPrefix(path, ":memory:") || strings.Contains(path, "mode=memory") }

func sqliteFilePath(path string) (string, error) {
	if strings.HasPrefix(path, "file:") {
		u, err := url.Parse(path)
		if err != nil { return "", err }
		if u.Opaque != "" { return u.Opaque, nil }
		return u.Path, nil
	}
	return strings.SplitN(path, "?", 2)[0], nil
}

func openSQLite(path string, readOnly bool) (*sql.DB, error) {
	dsn := path
	if readOnly {
		file, err := sqliteFilePath(path)
		if err != nil { return nil, err }
		file, err = filepath.Abs(file)
		if err != nil { return nil, err }
		dsn = (&url.URL{Scheme: "file", Path: file}).String() + "?mode=ro"
	} else {
		if !strings.Contains(path, "_pragma=journal_mode") && !strings.Contains(path, "_pragma=busy_timeout") {
			sep := "?"; if strings.Contains(dsn, "?") { sep = "&" }
			dsn += sep + "_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
		}
		sep := "?"; if strings.Contains(dsn, "?") { sep = "&" }
		dsn += sep + "_txlock=immediate"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil { return nil, err }
	if sqliteMemory(path) { db.SetMaxOpenConns(1) }
	return db, nil
}

func ensureSQLiteDirectory(path string) error {
	if sqliteMemory(path) { return nil }
	name, err := sqliteFilePath(path); if err != nil { return err }
	return os.MkdirAll(filepath.Dir(name), 0755)
}

// Open opens the configured storage engine. An unversioned SQLite database is
// adopted automatically; subsequent schema upgrades require the offline CLI.
func Open(ctx context.Context, opts Options) (*Storage, error) {
	if opts.Driver == "" { opts.Driver = SQLite }
	if opts.Driver == Postgres {
		db, err := openPostgres(ctx, opts.DSN)
		if err != nil { return nil, err }
		current, err := postgresSchemaVersion(ctx, db)
		if err != nil { _ = db.Close(); return nil, err }
		if current != latestSchema { _ = db.Close(); return nil, fmt.Errorf("schema version %d, required %d; run db up or use a matching binary", current, latestSchema) }
		return &Storage{db: &queryDB{DB: db, driver: Postgres}, location: redactPostgresTarget(opts.DSN)}, nil
	}
	if opts.Driver != SQLite { return nil, fmt.Errorf("unsupported database driver %q", opts.Driver) }
	if err := ensureSQLiteDirectory(opts.Path); err != nil { return nil, err }
	db, err := openSQLite(opts.Path, false); if err != nil { return nil, err }
	fail := func(err error) (*Storage, error) { _ = db.Close(); return nil, err }
	current, err := schemaVersion(ctx, db); if err != nil { return fail(err) }
	if current == 0 {
		provider, err := sqliteProvider(db); if err != nil { return fail(err) }
		if _, err := provider.Up(ctx); err != nil { return fail(err) }
		current, err = schemaVersion(ctx, db); if err != nil { return fail(err) }
	}
	if current != latestSchema { return fail(fmt.Errorf("schema version %d, required %d; run db up or use a matching binary", current, latestSchema)) }
	loc := strings.TrimSpace(opts.Path)
	if loc == "" { loc = "warehouse.db" }
	return &Storage{db: &queryDB{DB: db, driver: SQLite}, location: loc}, nil
}

func redactPostgresTarget(dsn string) string {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return "postgresql"
	}
	host := cfg.Host
	if host == "" {
		host = "localhost"
	}
	target := net.JoinHostPort(host, strconv.Itoa(int(cfg.Port)))
	if cfg.Database != "" {
		target += "/" + cfg.Database
	}
	return target
}

// RunMigration executes an offline schema command.
func RunMigration(ctx context.Context, opts Options, action string, target int64) (int64, int64, error) {
	if opts.Driver == "" { opts.Driver = SQLite }
	if opts.Driver != SQLite && opts.Driver != Postgres { return 0, latestSchema, fmt.Errorf("unsupported database driver %q", opts.Driver) }
	if action != "status" && action != "up" && action != "down" { return 0, latestSchema, fmt.Errorf("unknown migration action %q", action) }
	if action != "down" && target != 0 { return 0, latestSchema, errors.New("target is only valid for down") }
	if action == "down" && target < 1 { return 0, latestSchema, errors.New("cannot migrate below schema baseline 1") }
	if opts.Driver == Postgres { return runPostgresMigration(ctx, opts.DSN, action, target) }
	if sqliteMemory(opts.Path) { return 0, latestSchema, errors.New("in-memory SQLite is not supported by db commands") }
	path, err := sqliteFilePath(opts.Path); if err != nil { return 0, latestSchema, err }
	_, statErr := os.Stat(path)
	if errors.Is(statErr, os.ErrNotExist) {
		if action == "status" { return 0, latestSchema, nil }
		if action == "down" { return 0, latestSchema, errors.New("database does not exist") }
	} else if statErr != nil { return 0, latestSchema, statErr }
	if action == "up" { if err := ensureSQLiteDirectory(opts.Path); err != nil { return 0, latestSchema, err } }
	db, err := openSQLite(opts.Path, action == "status"); if err != nil { return 0, latestSchema, err }; defer db.Close()
	current, err := schemaVersion(ctx, db); if err != nil { return 0, latestSchema, err }
	if action == "status" { return current, latestSchema, nil }
	if action == "down" && target > current { return current, latestSchema, fmt.Errorf("target %d exceeds current version %d", target, current) }
	if action == "down" && target == current { return current, latestSchema, nil }
	provider, err := sqliteProvider(db); if err != nil { return current, latestSchema, err }
	if action == "up" { _, err = provider.Up(ctx) } else { _, err = provider.DownTo(ctx, target) }
	if err != nil { return current, latestSchema, err }
	current, err = schemaVersion(ctx, db)
	return current, latestSchema, err
}

func runPostgresMigration(ctx context.Context, dsn, action string, target int64) (int64, int64, error) {
	db, err := openPostgres(ctx, dsn)
	if err != nil { return 0, latestSchema, err }
	defer db.Close()
	current, err := postgresSchemaVersion(ctx, db)
	if err != nil { return 0, latestSchema, err }
	if action == "status" { return current, latestSchema, nil }
	if action == "down" && target > current { return current, latestSchema, fmt.Errorf("target %d exceeds current version %d", target, current) }
	if action == "down" && target == current { return current, latestSchema, nil }
	provider, err := postgresProvider(db)
	if err != nil { return current, latestSchema, err }
	if action == "up" { _, err = provider.Up(ctx) } else { _, err = provider.DownTo(ctx, target) }
	if err != nil { return current, latestSchema, err }
	current, err = postgresSchemaVersion(ctx, db)
	return current, latestSchema, err
}
func (s *sqliteMigration) migrate() error {
	schema, err := migrationResources.ReadFile("migrations/sqlite/00001_baseline.sql")
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(string(schema)); err != nil {
		return err
	}

	for _, column := range []struct{ table, name, definition string }{
		{"orders", "order_number", "TEXT"},
		{"orders", "ecatalog_number", "TEXT"},
		{"items", "order_number", "TEXT"},
		{"items", "ecatalog_number", "TEXT"},
		{"sync_history", "duration_ms", "INTEGER DEFAULT 0"},
		{"customer_aliases", "area", "TEXT NOT NULL DEFAULT ''"},
		{"accurate_session", "provider", "TEXT NOT NULL DEFAULT 'web'"},
		{"accurate_session", "official_session", "TEXT NOT NULL DEFAULT ''"},
		{"page_designs", "label_layout", "TEXT DEFAULT NULL"},
		{"page_designs", "settings_json", "TEXT NOT NULL DEFAULT '{}'"},
	} {
		var exists bool
		if err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name = ?)`, column.table, column.name).Scan(&exists); err != nil {
			return fmt.Errorf("inspect %s.%s: %w", column.table, column.name, err)
		}
		if !exists {
			if _, err := s.db.Exec(`ALTER TABLE ` + column.table + ` ADD COLUMN ` + column.name + ` ` + column.definition); err != nil {
				return fmt.Errorf("add %s.%s: %w", column.table, column.name, err)
			}
		}
	}
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_orders_order_number ON orders(order_number);
		CREATE INDEX IF NOT EXISTS idx_items_order_number ON items(order_number)`); err != nil {
		return err
	}
	if err := s.migrateCustomerLocations(); err != nil {
		return fmt.Errorf("failed to migrate customer locations: %w", err)
	}
	if err := migrateUserRolesTx(s.db); err != nil {
		return fmt.Errorf("failed to migrate user roles: %w", err)
	}
	seedPolicyJSON, err := json.Marshal(normalizer.BaselineWorkDays)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO workday_policies (effective_from, work_days, changed_at)
		VALUES ('0001-01-01', ?, datetime('now'))`, string(seedPolicyJSON)); err != nil {
		return err
	}

	// Migrate legacy DD/MM/YYYY dates in orders and items tables to ISO YYYY-MM-DD
	if err := s.migrateTanggal(); err != nil {
		return fmt.Errorf("failed to migrate tanggal: %w", err)
	}
	// Normalize any legacy empty or '-' status_order in items table
	if _, err := s.db.Exec(`UPDATE items SET status_order = 'BELUM SELESAI' WHERE TRIM(status_order) IN ('-', '') OR status_order IS NULL`); err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE items SET status_barang = '' WHERE status_barang IS NULL`); err != nil {
		return fmt.Errorf("failed to repair legacy stock status: %w", err)
	}

	// Backfill deliveries from existing items that have no deliveries recorded yet
	bRows, err := s.db.Query(`
		SELECT id, tanggal_pengiriman FROM items
		WHERE id NOT IN (SELECT DISTINCT item_id FROM deliveries)
		  AND tanggal_pengiriman != ''
	`)
	if err != nil {
		return fmt.Errorf("query delivery backfill: %w", err)
	}
	type backfillItem struct {
		id       int64
		dateText string
	}
	var toBackfill []backfillItem
	for bRows.Next() {
		var b backfillItem
		if err := bRows.Scan(&b.id, &b.dateText); err != nil {
			_ = bRows.Close()
			return err
		}
		toBackfill = append(toBackfill, b)
	}
	if err := bRows.Err(); err != nil {
		_ = bRows.Close()
		return err
	}
	if err := bRows.Close(); err != nil {
		return err
	}
	for _, b := range toBackfill {
		for idx, entry := range normalizer.ParseDeliveryEntries(b.dateText) {
			if _, err := s.db.Exec(`INSERT INTO deliveries (item_id, delivery_date, shipped_quantity, shipment_index) VALUES (?, ?, ?, ?)`, b.id, entry.Date, entry.Quantity, idx); err != nil {
				return err
			}
		}
	}

	// Repair deliveries that have legacy dates or unparsed blob formats
	if err := s.repairDeliveries(); err != nil {
		return fmt.Errorf("failed to repair deliveries: %w", err)
	}
	return nil
}

func (s *sqliteMigration) migrateCustomerLocations() error {
	rows, err := s.db.Query(`PRAGMA table_info(customer_locations)`)
	if err != nil {
		return err
	}
	var latNotNull, hasAddress, hasRecName, hasRecPhone bool
	for rows.Next() {
		var cid int
		var name, dataType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		switch name {
		case "latitude":
			latNotNull = notNull == 1
		case "address":
			hasAddress = true
		case "recipient_name":
			hasRecName = true
		case "recipient_phone":
			hasRecPhone = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if latNotNull {
		addrExpr := "''"
		if hasAddress {
			addrExpr = "address"
		}
		recNameExpr := "''"
		if hasRecName {
			recNameExpr = "recipient_name"
		}
		recPhoneExpr := "''"
		if hasRecPhone {
			recPhoneExpr = "recipient_phone"
		}
		tx := s.db
		if _, err := tx.Exec(`
			CREATE TABLE customer_locations_new (
				customer TEXT PRIMARY KEY COLLATE NOCASE,
				latitude REAL,
				longitude REAL,
				address TEXT NOT NULL DEFAULT '',
				recipient_name TEXT NOT NULL DEFAULT '',
				recipient_phone TEXT NOT NULL DEFAULT '',
				updated_at DATETIME NOT NULL DEFAULT (datetime('now'))
			);
		`); err != nil {
			return err
		}
		if _, err := tx.Exec(fmt.Sprintf(`
			INSERT INTO customer_locations_new (customer, latitude, longitude, address, recipient_name, recipient_phone, updated_at)
			SELECT customer, latitude, longitude, %s, %s, %s, updated_at FROM customer_locations;
		`, addrExpr, recNameExpr, recPhoneExpr)); err != nil {
			return err
		}
		if _, err := tx.Exec(`DROP TABLE customer_locations; ALTER TABLE customer_locations_new RENAME TO customer_locations;`); err != nil {
			return err
		}
		return nil
	}
	if !hasAddress {
		if _, err := s.db.Exec(`ALTER TABLE customer_locations ADD COLUMN address TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if !hasRecName {
		if _, err := s.db.Exec(`ALTER TABLE customer_locations ADD COLUMN recipient_name TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if !hasRecPhone {
		if _, err := s.db.Exec(`ALTER TABLE customer_locations ADD COLUMN recipient_phone TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	return nil
}

func (s *sqliteMigration) migrateTanggal() error {
	for _, table := range []string{"orders", "items"} {
		rows, err := s.db.Query(`SELECT DISTINCT tanggal FROM ` + table + ` WHERE tanggal LIKE '%/%'`)
		if err != nil {
			return err
		}
		var dates []string
		for rows.Next() {
			var date string
			if err := rows.Scan(&date); err != nil {
				_ = rows.Close()
				return err
			}
			if strings.TrimSpace(date) != "" {
				dates = append(dates, date)
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for _, date := range dates {
			parsed := normalizer.ParseDate(date)
			if !parsed.IsZero() {
				if _, err := s.db.Exec(`UPDATE `+table+` SET tanggal = ? WHERE tanggal = ?`, parsed.Format("2006-01-02"), date); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// repairDeliveries fixes legacy deliveries that were stored with DD/MM/YYYY dates
// or raw blobs (e.g. including unit text or multiple dates in a single row).
func (s *sqliteMigration) repairDeliveries() error {
	rows, err := s.db.Query(`
		SELECT DISTINCT d.item_id, i.tanggal_pengiriman
		FROM deliveries d
		JOIN items i ON d.item_id = i.id
		WHERE d.delivery_date LIKE '%/%'
		   OR d.delivery_date LIKE '%(%'
		   OR d.delivery_date LIKE '%,%'
	`)
	if err != nil {
		return err
	}
	defer rows.Close()

	type repairItem struct {
		itemID            int64
		tanggalPengiriman string
	}
	var itemsToRepair []repairItem
	for rows.Next() {
		var it repairItem
		if err := rows.Scan(&it.itemID, &it.tanggalPengiriman); err != nil {
			return err
		}
		itemsToRepair = append(itemsToRepair, it)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	if len(itemsToRepair) == 0 {
		return nil
	}

	tx := s.db

	delStmt, err := tx.Prepare(`DELETE FROM deliveries WHERE item_id = ?`)
	if err != nil {
		return err
	}
	defer delStmt.Close()

	insStmt, err := tx.Prepare(`
		INSERT INTO deliveries (item_id, delivery_date, shipped_quantity, shipment_index)
		VALUES (?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer insStmt.Close()

	selStmt, err := tx.Prepare(`
		SELECT delivery_date, shipped_quantity
		FROM deliveries
		WHERE item_id = ?
		ORDER BY shipment_index ASC, id ASC
	`)
	if err != nil {
		return err
	}
	defer selStmt.Close()

	for _, it := range itemsToRepair {
		entries := normalizer.ParseDeliveryEntries(it.tanggalPengiriman)

		dRows, err := selStmt.Query(it.itemID)
		if err != nil {
			return err
		}
		type simpleDel struct {
			date string
			qty  string
		}
		var stored []simpleDel
		for dRows.Next() {
			var sd simpleDel
			if err := dRows.Scan(&sd.date, &sd.qty); err != nil {
				_ = dRows.Close()
				return err
			}
			stored = append(stored, sd)
		}
		if err := dRows.Err(); err != nil {
			_ = dRows.Close()
			return err
		}
		if err := dRows.Close(); err != nil {
			return err
		}

		match := len(stored) == len(entries)
		if match {
			for i := range entries {
				if stored[i].date != entries[i].Date || stored[i].qty != entries[i].Quantity {
					match = false
					break
				}
			}
		}

		if !match {
			if _, err := delStmt.Exec(it.itemID); err != nil {
				return err
			}
			for idx, entry := range entries {
				if _, err := insStmt.Exec(it.itemID, entry.Date, entry.Quantity, idx); err != nil {
					return err
				}
			}
		}
	}

	return nil
}

