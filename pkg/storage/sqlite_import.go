package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/normalizer"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const sqliteImportMarker = "warehouse.sqlite_import_source"

// openSQLiteImportSource holds a read-only snapshot until the caller rolls it back.
func openSQLiteImportSource(ctx context.Context, sourcePath string) (*sql.DB, *sql.Tx, string, error) {
	if strings.TrimSpace(sourcePath) == "" || sqliteMemory(sourcePath) {
		return nil, nil, "", fmt.Errorf("SQLite %q path: restore or correct DB_PATH", sourcePath)
	}
	path, err := sqliteFilePath(sourcePath)
	if err != nil || path == "" {
		return nil, nil, "", fmt.Errorf("SQLite %q path: restore or correct DB_PATH", sourcePath)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, nil, "", fmt.Errorf("SQLite %q path: restore or correct DB_PATH", sourcePath)
	}
	if _, err := os.Stat(path); err != nil {
		return nil, nil, "", fmt.Errorf("SQLite %q path: restore or correct DB_PATH: %w", path, err)
	}
	db, err := openSQLite(sourcePath, "ro")
	if err != nil {
		return nil, nil, "", fmt.Errorf("SQLite %q open: %w", path, err)
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		_ = db.Close()
		return nil, nil, "", fmt.Errorf("SQLite %q snapshot: %w", path, err)
	}
	fail := func(err error) (*sql.DB, *sql.Tx, string, error) {
		_ = tx.Rollback()
		_ = db.Close()
		return nil, nil, "", err
	}
	if err := checkSQLiteIntegrity(ctx, tx); err != nil {
		return fail(fmt.Errorf("SQLite %q integrity: %w", path, err))
	}
	version, err := schemaVersion(ctx, tx)
	if err != nil {
		return fail(fmt.Errorf("SQLite %q schema: %w; use a matching binary", path, err))
	}
	if version != latestSchema {
		return fail(fmt.Errorf("SQLite %q schema version %d, required %d; back up and stop writers, then run DB_DRIVER=sqlite DATABASE_URL= DB_PATH=<source> warehouse-server db up", path, version, latestSchema))
	}
	return db, tx, path, nil
}

func readSQLiteImportMarker(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (string, bool, error) {
	var marker string
	err := q.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, sqliteImportMarker).Scan(&marker)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return marker, true, nil
}

var sqliteImportTables = []string{
	"orders", "items", "deliveries", "sync_history", "sync_status_snapshots", "daily_order_status_days", "daily_order_statuses", "customer_aliases", "customer_locations", "app_settings", "workday_policies", "accurate_session", "page_designs", "label_layout_presets", "delivery_drivers", "delivery_runs", "delivery_run_items", "datalogger_sessions", "datalogger_records", "datalogger_profiles", "purchase_order_items", "roles", "role_permissions", "users",
}

func importPostgresError(stage, table string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return fmt.Errorf("PostgreSQL %s %s: SQLSTATE %s", stage, table, pgErr.Code)
	}
	return fmt.Errorf("PostgreSQL %s %s failed", stage, table)
}

func importSQLite(ctx context.Context, target *queryDB, sourcePath string) error {
	db, source, path, err := openSQLiteImportSource(ctx, sourcePath)
	if err != nil {
		return err
	}
	defer db.Close()
	defer source.Rollback()
	rows, err := source.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("SQLite %q foreign key check: %w", path, err)
	}
	if rows.Next() {
		var table string
		var rowid, parent, key any
		err := rows.Scan(&table, &rowid, &parent, &key)
		_ = rows.Close()
		if err != nil {
			return fmt.Errorf("SQLite %q foreign key check failed", path)
		}
		return fmt.Errorf("SQLite %q foreign key violation in table %s", path, table)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("SQLite %q foreign key check failed", path)
	}
	_ = rows.Close()
	var reserved bool
	if err := source.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM app_settings WHERE key=?)`, sqliteImportMarker).Scan(&reserved); err != nil {
		return fmt.Errorf("SQLite %q app_settings check failed", path)
	}
	if reserved {
		return fmt.Errorf("SQLite %q app_settings contains reserved import marker", path)
	}
	tx, err := target.beginWrite(ctx)
	if err != nil {
		return importPostgresError("begin import", "", err)
	}
	defer tx.Rollback()
	marker, exists, err := readSQLiteImportMarker(ctx, tx)
	if err != nil {
		return importPostgresError("read marker", "app_settings", err)
	}
	if exists {
		if marker != path {
			return errors.New("PostgreSQL already imported a different SQLite source")
		}
		return nil
	}
	if err := requireSeedOnly(ctx, tx); err != nil {
		return err
	}
	for _, table := range []string{"roles", "accurate_session", "workday_policies"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+pgx.Identifier{table}.Sanitize()); err != nil {
			return importPostgresError("delete seed", table, err)
		}
	}
	for _, table := range sqliteImportTables {
		if err := copySQLiteTable(ctx, source, tx, table); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO app_settings(key,value) VALUES (?,?)`, sqliteImportMarker, path); err != nil {
		return importPostgresError("write marker", "app_settings", err)
	}
	if err := tx.Commit(); err != nil {
		return importPostgresError("commit import", "", err)
	}
	return nil
}

func requireSeedOnly(ctx context.Context, tx *queryTx) error {
	days, err := json.Marshal(normalizer.BaselineWorkDays)
	if err != nil {
		return errors.New("failed to encode workday seed")
	}
	for _, table := range sqliteImportTables {
		var clean bool
		var query string
		var args []any
		switch table {
		case "roles":
			query = `SELECT count(*)=3 AND count(*) FILTER (WHERE (id,name,description,is_system) IN ((1,'guest','',1),(2,'user','',1),(3,'admin','',1)))=3 FROM roles`
		case "accurate_session":
			query = `SELECT count(*)=1 AND count(*) FILTER (WHERE (id,provider,email,device_id,cookies,tenant,official_session)=(1,'web','','','[]','',''))=1 FROM accurate_session`
		case "workday_policies":
			query = `SELECT count(*)=1 AND count(*) FILTER (WHERE effective_from='0001-01-01' AND work_days=?)=1 FROM workday_policies`
			args = []any{string(days)}
		default:
			query = `SELECT NOT EXISTS (SELECT 1 FROM ` + pgx.Identifier{table}.Sanitize() + `)`
		}
		if err := tx.QueryRowContext(ctx, query, args...).Scan(&clean); err != nil {
			return importPostgresError("inspect target", table, err)
		}
		if !clean {
			return fmt.Errorf("PostgreSQL target is not seed-only: %s; provision a separate schema", table)
		}
	}
	return nil
}

type importColumn struct {
	name, kind string
	identity   bool
}

func copySQLiteTable(ctx context.Context, source *sql.Tx, target *queryTx, table string) error {
	meta, err := target.QueryContext(ctx, `SELECT column_name, data_type, is_identity='YES' FROM information_schema.columns WHERE table_schema=current_schema() AND table_name=? ORDER BY ordinal_position`, table)
	if err != nil {
		return importPostgresError("inspect columns", table, err)
	}
	var columns []importColumn
	for meta.Next() {
		var c importColumn
		if err := meta.Scan(&c.name, &c.kind, &c.identity); err != nil {
			_ = meta.Close()
			return importPostgresError("read columns", table, err)
		}
		switch c.kind {
		case "text", "integer", "bigint", "double precision", "timestamp with time zone":
		default:
			_ = meta.Close()
			return fmt.Errorf("PostgreSQL unsupported type %s for %s.%s", c.kind, table, c.name)
		}
		columns = append(columns, c)
	}
	if err := meta.Err(); err != nil {
		_ = meta.Close()
		return importPostgresError("read columns", table, err)
	}
	_ = meta.Close()
	if len(columns) == 0 {
		return fmt.Errorf("PostgreSQL missing table %s", table)
	}
	names := make([]string, len(columns))
	projections := make([]string, len(columns))
	var identity bool
	for i, c := range columns {
		names[i] = pgx.Identifier{c.name}.Sanitize()
		projections[i] = `src.` + names[i]
		if c.name == "tanggal" && (table == "orders" || table == "items") {
			projections[i] = `CAST(` + projections[i] + ` AS TEXT)`
		}
		if c.identity {
			if c.name != "id" || identity {
				return fmt.Errorf("PostgreSQL invalid identity metadata for %s.%s", table, c.name)
			}
			identity = true
		}
	}
	rows, err := source.QueryContext(ctx, `SELECT `+strings.Join(projections, ",")+` FROM `+pgx.Identifier{table}.Sanitize()+` AS src`)
	if err != nil {
		return fmt.Errorf("SQLite read table %s: %w", table, err)
	}
	defer rows.Close()
	values := make([]any, len(columns))
	dest := make([]any, len(columns))
	for i := range values {
		dest[i] = &values[i]
	}
	args := make([]any, 0, 256*len(columns))
	one := `(` + strings.TrimSuffix(strings.Repeat("?,", len(columns)), ",") + `)`
	prefix := `INSERT INTO ` + pgx.Identifier{table}.Sanitize() + ` (` + strings.Join(names, ",") + `) VALUES `
	fullSQL := prefix + strings.TrimSuffix(strings.Repeat(one+",", 256), ",")
	flush := func() error {
		if len(args) == 0 {
			return nil
		}
		count := len(args) / len(columns)
		query := fullSQL
		if count != 256 {
			query = prefix + strings.TrimSuffix(strings.Repeat(one+",", count), ",")
		}
		if _, err := target.ExecContext(ctx, query, args...); err != nil {
			return importPostgresError("insert", table, err)
		}
		args = args[:0]
		return nil
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return fmt.Errorf("SQLite scan table %s: %w", table, err)
		}
		for i, c := range columns {
			v, ok := sqliteImportValue(values[i], c.kind)
			if !ok {
				return fmt.Errorf("SQLite unexpected value type in %s.%s", table, c.name)
			}
			args = append(args, v)
		}
		if len(args) == cap(args) {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("SQLite read table %s: %w", table, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("SQLite close table %s: %w", table, err)
	}
	if err := flush(); err != nil {
		return err
	}
	if identity {
		return restartImportedIdentity(ctx, source, target, table)
	}
	return nil
}

func sqliteImportValue(value any, kind string) (any, bool) {
	if value == nil {
		return nil, true
	}
	switch kind {
	case "text":
		v, ok := value.(string)
		return v, ok
	case "integer", "bigint":
		v, ok := value.(int64)
		return v, ok
	case "double precision":
		switch v := value.(type) {
		case float64:
			return v, true
		case int64:
			return float64(v), true
		}
	case "timestamp with time zone":
		if v, ok := value.(time.Time); ok {
			return v.UTC(), true
		}
	}
	return nil, false
}

func restartImportedIdentity(ctx context.Context, source *sql.Tx, target *queryTx, table string) error {
	var high int64
	err := source.QueryRowContext(ctx, `SELECT seq FROM sqlite_sequence WHERE name=?`, table).Scan(&high)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("SQLite sequence for %s: %w", table, err)
	}
	var maxID int64
	if err := target.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0) FROM `+pgx.Identifier{table}.Sanitize()).Scan(&maxID); err != nil {
		return importPostgresError("inspect identity", table, err)
	}
	var namespace, sequence string
	var start int64
	if err := target.QueryRowContext(ctx, `SELECT n.nspname,c.relname,s.seqstart FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN pg_sequence s ON s.seqrelid=c.oid WHERE c.oid=pg_get_serial_sequence(quote_ident(current_schema())||'.'||quote_ident(?),'id')::regclass`, table).Scan(&namespace, &sequence, &start); err != nil {
		return importPostgresError("resolve identity", table, err)
	}
	var last int64
	var called bool
	if err := target.QueryRowContext(ctx, `SELECT last_value,is_called FROM `+pgx.Identifier{namespace, sequence}.Sanitize()).Scan(&last, &called); err != nil {
		return importPostgresError("read identity", table, err)
	}
	if high == math.MaxInt64 || maxID == math.MaxInt64 || (called && last == math.MaxInt64) {
		return fmt.Errorf("PostgreSQL identity overflow for %s", table)
	}
	next := max(start, high+1, maxID+1)
	if called {
		last++
	}
	next = max(next, last)
	if next < 1 {
		return fmt.Errorf("PostgreSQL invalid identity for %s", table)
	}
	if _, err := target.ExecContext(ctx, `ALTER TABLE `+pgx.Identifier{table}.Sanitize()+` ALTER COLUMN id RESTART WITH `+strconv.FormatInt(next, 10)); err != nil {
		return importPostgresError("restart identity", table, err)
	}
	return nil
}
