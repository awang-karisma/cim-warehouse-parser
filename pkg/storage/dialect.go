package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const writeAdvisoryLock int64 = 417672133

type queryDB struct {
	*sql.DB
	driver Driver
}

type queryTx struct {
	*sql.Tx
	driver Driver
}

func bindSQL(driver Driver, query string) string {
	if driver == Postgres {
		query = strings.ReplaceAll(query, "WH_BINARY", `"C"`)
		return sqlx.Rebind(sqlx.DOLLAR, query)
	}
	query = strings.ReplaceAll(query, "wh_lower(", "lower(")
	query = strings.ReplaceAll(query, "wh_upper(", "upper(")
	return strings.ReplaceAll(query, "WH_BINARY", "BINARY")
}

func (s *Storage) realSQL(expr string) string {
	if s.db.driver == Postgres {
		return "warehouse_real(" + expr + ")"
	}
	return "CAST(" + expr + " AS REAL)"
}

func (s *Storage) orderDaySQL(expr string) string {
	if s.db.driver == Postgres {
		return "substr(" + expr + ", 1, 10)"
	}
	return "date(" + expr + ")"
}

func escapeLike(value string) string { return strings.ReplaceAll(value, "^", "^^") }

func nullableSortDirection(direction string) string {
	if direction == "DESC" { return "DESC NULLS LAST" }
	return "ASC NULLS FIRST"
}

func (s *Storage) positiveRemainingSQL() string {
	return "(CASE WHEN TRIM(COALESCE(belum_terkirim, '')) != '' THEN " + s.realSQL("belum_terkirim") + " > 0 ELSE (" + s.realSQL("COALESCE(jumlah, '0')") + " - " + s.realSQL("COALESCE(jumlah_terkirim, '0')") + ") > 0 END)"
}

func (db *queryDB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return db.DB.QueryContext(ctx, bindSQL(db.driver, query), args...)
}

func (db *queryDB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return db.DB.QueryRowContext(ctx, bindSQL(db.driver, query), args...)
}

func (db *queryDB) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return db.DB.PrepareContext(ctx, bindSQL(db.driver, query))
}

func (db *queryDB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if db.driver != Postgres {
		return db.DB.ExecContext(ctx, bindSQL(db.driver, query), args...)
	}
	tx, err := db.beginWrite(ctx)
	if err != nil { return nil, err }
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil { return nil, err }
	if err := tx.Commit(); err != nil { return nil, err }
	return result, nil
}


func (db *queryDB) insertID(ctx context.Context, query string, args ...any) (int64, error) {
	if db.driver != Postgres {
		var id int64
		err := db.QueryRowContext(ctx, query, args...).Scan(&id)
		return id, err
	}
	tx, err := db.beginWrite(ctx)
	if err != nil { return 0, err }
	defer tx.Rollback()
	var id int64
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&id); err != nil { return 0, err }
	if err := tx.Commit(); err != nil { return 0, err }
	return id, nil
}
func (db *queryDB) Exec(query string, args ...any) (sql.Result, error) {
	return db.ExecContext(context.Background(), query, args...)
}

func (db *queryDB) beginWrite(ctx context.Context) (*queryTx, error) {
	tx, err := db.DB.BeginTx(ctx, nil)
	if err != nil { return nil, err }
	wrapped := &queryTx{Tx: tx, driver: db.driver}
	if db.driver == Postgres {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, writeAdvisoryLock); err != nil {
			_ = tx.Rollback()
			return nil, fmt.Errorf("acquire storage write lock: %w", err)
		}
	}
	return wrapped, nil
}

func (s *Storage) beginWrite(ctx context.Context) (*queryTx, error) { return s.db.beginWrite(ctx) }

func (s *Storage) beginRead(ctx context.Context) (*queryTx, error) {
	opts := &sql.TxOptions{ReadOnly: true}
	if s.db.driver == Postgres { opts.Isolation = sql.LevelRepeatableRead }
	tx, err := s.db.DB.BeginTx(ctx, opts)
	if err != nil { return nil, err }
	return &queryTx{Tx: tx, driver: s.db.driver}, nil
}

func (tx *queryTx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return tx.Tx.ExecContext(ctx, bindSQL(tx.driver, query), args...)
}

func (tx *queryTx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return tx.Tx.QueryContext(ctx, bindSQL(tx.driver, query), args...)
}

func (tx *queryTx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return tx.Tx.QueryRowContext(ctx, bindSQL(tx.driver, query), args...)
}

func (tx *queryTx) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return tx.Tx.PrepareContext(ctx, bindSQL(tx.driver, query))
}

func isUniqueViolation(err error) bool {
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE { return true }
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
