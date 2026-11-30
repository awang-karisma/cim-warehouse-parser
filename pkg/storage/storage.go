// Package storage provides SQLite database persistence and querying
// for warehouse orders, line items, and sync history.
package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/accurate"
	"github.com/awang-karisma/warehouse-parser/pkg/model"
	"github.com/awang-karisma/warehouse-parser/pkg/normalizer"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Storage wraps a SQLite database handle.
type Storage struct {
	db *sql.DB
}

// ErrNotFound is returned when an entity is not found in storage.
var ErrNotFound = errors.New("not found")

// ErrDuplicateDriver is returned when a delivery driver name conflicts case-insensitively.
var ErrDuplicateDriver = errors.New("delivery driver already exists")

// ErrValidation identifies invalid client-provided storage input.
var ErrValidation = errors.New("validation error")

type AliasImportMode string

const (
	AliasMerge   AliasImportMode = "merge"
	AliasReplace AliasImportMode = "replace"
)

type SearchType string

const (
	SearchTypeAll       SearchType = "all"
	SearchTypeOrders    SearchType = "orders"
	SearchTypeItems     SearchType = "items"
	SearchTypeCustomers SearchType = "customers"
)

type SearchCategories uint8

const (
	SearchOrdersCategory SearchCategories = 1 << iota
	SearchItemsCategory
	SearchCustomersCategory
	SearchAllCategories = SearchOrdersCategory | SearchItemsCategory | SearchCustomersCategory
)

type SortDirection string

const (
	SortAscending  SortDirection = "asc"
	SortDescending SortDirection = "desc"
)

type SortField string

const (
	SortDate              SortField = "date"
	SortTanggal           SortField = "tanggal"
	SortStatus            SortField = "status"
	SortID                SortField = "id"
	SortOrderNumber       SortField = "order_number"
	SortEcatalogNumber    SortField = "ecatalog_number"
	SortCustomer          SortField = "customer"
	SortArea              SortField = "area"
	SortItems             SortField = "items"
	SortTotalItems        SortField = "total_items"
	SortStatusOrder       SortField = "status_order"
	SortRowIndex          SortField = "row_index"
	SortNamaBarang        SortField = "nama_barang"
	SortJumlah            SortField = "jumlah"
	SortStatusBarang      SortField = "status_barang"
	SortTanggalPengiriman SortField = "tanggal_pengiriman"
	SortCatatan           SortField = "catatan"
	SortNotes             SortField = "notes"
)

// OrderFilter defines filtering criteria for order queries.
type OrderFilter struct {
	Customer       string `json:"customer"`
	Date           string `json:"date"`
	Tanggal        string `json:"tanggal"`
	DateFrom       string `json:"date_from"`
	DateTo         string `json:"date_to"`
	Area           string `json:"area"`
	Status         string `json:"status"`
	OrderNumber    string `json:"order_number"`
	EcatalogNumber string `json:"ecatalog_number"`
	Sort           string `json:"sort"`
	Order          string `json:"order"`
	Limit          int    `json:"limit"`
	Offset         int    `json:"offset"`
}

type DashboardDailyOrder struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

type DashboardSummary struct {
	TotalOrders     int                   `json:"total_orders"`
	TotalItems      int                   `json:"total_items"`
	UniqueCustomers int                   `json:"unique_customers"`
	UniqueAreas     int                   `json:"unique_areas"`
	StatusCounts    map[string]int        `json:"status_counts"`
	DailyOrders     []DashboardDailyOrder `json:"daily_orders"`
}

type DashboardOperations struct {
	ActiveBacklogOrders int `json:"active_backlog_orders"`
	ShelfReadyItems     int `json:"shelf_ready_items"`
	ActiveRuns          int `json:"active_runs"`
}

// PressureArea represents an area with unfinished and pending item counts.
type PressureArea struct {
	Name            string `json:"name"`
	UnfinishedItems int    `json:"unfinished_items"`
	PendingItems    int    `json:"pending_items"`
}

// PressureCustomer represents a customer with unfinished and pending item counts,
// and unambiguous area if uniform across matched orders.
type PressureCustomer struct {
	Name            string `json:"name"`
	Area            string `json:"area"`
	UnfinishedItems int    `json:"unfinished_items"`
	PendingItems    int    `json:"pending_items"`
}

// DashboardPressure represents operational pressure metrics for the dashboard.
type DashboardPressure struct {
	Areas           []PressureArea     `json:"areas"`
	Customers       []PressureCustomer `json:"customers"`
	AverageLeadTime *float64           `json:"average_lead_time"`
	CompletedItems  int                `json:"completed_items"`
}

type OrderStatusPoint struct {
	Date         string         `json:"date"`
	StatusCounts map[string]int `json:"status_counts"`
}

// ItemFilter defines filtering criteria for item queries.
type ItemFilter struct {
	Customer          string `json:"customer"`
	NamaBarang        string `json:"nama_barang"`
	StatusOrder       string `json:"status_order"`
	StatusBarang      string `json:"status_barang"`
	StatusBarangOther bool   `json:"status_barang_other"`
	ReadyToDispatch   bool   `json:"ready_to_dispatch"`
	Date              string `json:"date"`
	Tanggal           string `json:"tanggal"`
	OrderNumber       string `json:"order_number"`
	EcatalogNumber    string `json:"ecatalog_number"`
	Sort              string `json:"sort"`
	Order             string `json:"order"`
	Limit             int    `json:"limit"`
	Offset            int    `json:"offset"`
}

// Delivery represents a single shipment row in the deliveries table.
type Delivery struct {
	ID              int64  `json:"id"`
	ItemID          int64  `json:"item_id"`
	DeliveryDate    string `json:"delivery_date"`
	ShippedQuantity string `json:"shipped_quantity"`
	ShipmentIndex   int    `json:"shipment_index"`
}

// DeliveryItem joins a delivery row with its original normalized line item.
type DeliveryItem struct {
	DeliveryDate    string               `json:"delivery_date"`
	ShippedQuantity string               `json:"shipped_quantity"`
	ShipmentIndex   int                  `json:"shipment_index"`
	ShipmentCount   int                  `json:"shipment_count"`
	Item            model.NormalizedItem `json:"item"`
}

// DeliveryFilter defines criteria for querying shipments.
type DeliveryFilter struct {
	Customer       string `json:"customer"`
	NamaBarang     string `json:"nama_barang"`
	StatusOrder    string `json:"status_order"`
	Date           string `json:"date"`
	Tanggal        string `json:"tanggal"`
	OrderNumber    string `json:"order_number"`
	EcatalogNumber string `json:"ecatalog_number"`
	Sort           string `json:"sort"`
	Order          string `json:"order"`
	Limit          int    `json:"limit"`
	Offset         int    `json:"offset"`
}

// DeliveryStats contains aggregated delivery shipment metrics.
type DeliveryStats struct {
	TotalScheduled int     `json:"total_scheduled"`
	Completed      int     `json:"completed"`
	Pending        int     `json:"pending"`
	AvgLeadTime    float64 `json:"avg_lead_time"`
}

// Stats contains aggregated metrics about stored orders and items.
type Stats struct {
	TotalOrders     int            `json:"total_orders"`
	TotalItems      int            `json:"total_items"`
	UniqueCustomers int            `json:"unique_customers"`
	UniqueAreas     int            `json:"unique_areas"`
	StatusCounts    map[string]int `json:"status_counts"`
}

// SyncRecord represents an entry in the sync_history table.
type SyncRecord struct {
	ID           int64     `json:"id"`
	SyncedAt     time.Time `json:"synced_at"`
	Status       string    `json:"status"`
	ItemsCount   int       `json:"items_count"`
	OrdersCount  int       `json:"orders_count"`
	ErrorMessage string    `json:"error_message,omitempty"`
	DurationMs   int64     `json:"duration_ms"`
}

// CustomerSummary represents aggregated customer statistics.
type CustomerSummary struct {
	Name          string         `json:"name"`
	Area          string         `json:"area"`
	TotalOrders   int            `json:"total_orders"`
	TotalItems    int            `json:"total_items"`
	LastOrderDate string         `json:"last_order_date"`
	StatusCounts  map[string]int `json:"status_counts"`
	Latitude       *float64       `json:"latitude,omitempty"`
	Longitude      *float64       `json:"longitude,omitempty"`
	Address        *string        `json:"address,omitempty"`
	RecipientName  *string        `json:"recipient_name,omitempty"`
	RecipientPhone *string        `json:"recipient_phone,omitempty"`
}

// CustomerAliasGroup groups variant aliases under a canonical customer name and optional linked area.
type CustomerAliasGroup struct {
	Canonical      string   `json:"canonical"`
	Area           string   `json:"area,omitempty"`
	Aliases        []string `json:"aliases"`
	Latitude       *float64 `json:"latitude,omitempty"`
	Longitude      *float64 `json:"longitude,omitempty"`
	Address        *string  `json:"address,omitempty"`
	RecipientName  *string  `json:"recipient_name,omitempty"`
	RecipientPhone *string  `json:"recipient_phone,omitempty"`
}

// AreaSummary represents aggregated area statistics.
type AreaSummary struct {
	Name            string         `json:"name"`
	TotalOrders     int            `json:"total_orders"`
	TotalItems      int            `json:"total_items"`
	UniqueCustomers int            `json:"unique_customers"`
	StatusCounts    map[string]int `json:"status_counts"`
}

// TableStat represents table row count metrics.
type TableStat struct {
	RowCount int `json:"row_count"`
}

// SearchResult groups search results across orders, items, and customers.
type SearchResult struct {
	Query     string          `json:"query"`
	Orders    SearchOrders    `json:"orders"`
	Items     SearchItems     `json:"items"`
	Customers SearchCustomers `json:"customers"`
}

// SearchOrders contains matched orders and count.
type SearchOrders struct {
	Total   int                 `json:"total"`
	Results []SearchOrderResult `json:"results"`
}

// SearchOrderResult represents an order matching a search query.
type SearchOrderResult struct {
	ID           string   `json:"id"`
	Tanggal      string   `json:"tanggal"`
	Customer     string   `json:"customer"`
	MatchedItems []string `json:"matched_items"`
}

// SearchItems contains matched items and count.
type SearchItems struct {
	Total   int                `json:"total"`
	Results []SearchItemResult `json:"results"`
}

// SearchItemResult represents a line item matching a search query.
type SearchItemResult struct {
	RowIndex    int    `json:"row_index"`
	Customer    string `json:"customer"`
	NamaBarang  string `json:"nama_barang"`
	Jumlah      string `json:"jumlah"`
	StatusOrder string `json:"status_order"`
}

// SearchCustomers contains matched customers and count.
type SearchCustomers struct {
	Total   int                    `json:"total"`
	Results []SearchCustomerResult `json:"results"`
}

// SearchCustomerResult represents a customer matching a search query.
type SearchCustomerResult struct {
	Name        string `json:"name"`
	Area        string `json:"area"`
	TotalOrders int    `json:"total_orders"`
}

// New opens a SQLite database at dbPath with WAL mode and busy timeout pragmas,
// and automatically migrates the required schema.
func New(dbPath string) (*Storage, error) {
	dsn := dbPath
	if !strings.Contains(dbPath, "_pragma=journal_mode") && !strings.Contains(dbPath, "_pragma=busy_timeout") {
		sep := "?"
		if strings.Contains(dbPath, "?") {
			sep = "&"
		}
		dsn = fmt.Sprintf("%s%s_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", dbPath, sep)
	}
	// Acquire the writer lock before read-before-write authorization queries.
	// Explicitly read-only transactions remain deferred.
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	dsn += sep + "_txlock=immediate"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite database: %w", err)
	}

	// For in-memory databases, ensure all queries reuse the same connection instance
	if strings.HasPrefix(dbPath, ":memory:") || strings.Contains(dbPath, "mode=memory") {
		db.SetMaxOpenConns(1)
	}

	s := &Storage{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to migrate tables: %w", err)
	}

	return s, nil
}

// DB returns the underlying sql.DB connection.
func (s *Storage) DB() *sql.DB {
	return s.db
}

// Close closes the database handle.
func (s *Storage) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *Storage) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS orders (
		id TEXT PRIMARY KEY,
		order_number TEXT,
		ecatalog_number TEXT,
		tanggal DATE,
		customer TEXT,
		area TEXT,
		total_items INTEGER,
		updated_at DATETIME
	);

	CREATE TABLE IF NOT EXISTS items (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		row_index INTEGER,
		order_id TEXT,
		order_number TEXT,
		ecatalog_number TEXT,
		tanggal DATE,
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

	CREATE TABLE IF NOT EXISTS sync_history (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		synced_at DATETIME,
		status TEXT,
		items_count INTEGER,
		orders_count INTEGER,
		error_message TEXT,
		duration_ms INTEGER DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS sync_status_snapshots (
		sync_history_id INTEGER PRIMARY KEY REFERENCES sync_history(id) ON DELETE CASCADE,
		snapshot_date TEXT NOT NULL,
		status_counts_json TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_sync_status_snapshots_date_id ON sync_status_snapshots(snapshot_date, sync_history_id);
	CREATE TABLE IF NOT EXISTS daily_order_status_days (
		day TEXT PRIMARY KEY,
		sync_history_id INTEGER NOT NULL REFERENCES sync_history(id) ON DELETE CASCADE
	);
	CREATE TABLE IF NOT EXISTS daily_order_statuses (
		day TEXT NOT NULL REFERENCES daily_order_status_days(day) ON DELETE CASCADE,
		order_key TEXT NOT NULL,
		baseline_status TEXT,
		latest_status TEXT NOT NULL,
		present INTEGER NOT NULL CHECK(present IN (0,1)),
		PRIMARY KEY(day, order_key)
	);

	CREATE INDEX IF NOT EXISTS idx_orders_customer ON orders(customer);
	CREATE INDEX IF NOT EXISTS idx_orders_tanggal ON orders(tanggal);
	CREATE INDEX IF NOT EXISTS idx_orders_area ON orders(area);
	CREATE INDEX IF NOT EXISTS idx_orders_order_number ON orders(order_number);

	CREATE INDEX IF NOT EXISTS idx_items_order_id ON items(order_id);
	CREATE INDEX IF NOT EXISTS idx_items_order_number ON items(order_number);
	CREATE INDEX IF NOT EXISTS idx_items_customer ON items(customer);
	CREATE INDEX IF NOT EXISTS idx_items_nama_barang ON items(nama_barang);
	CREATE INDEX IF NOT EXISTS idx_items_status_order ON items(status_order);
	CREATE INDEX IF NOT EXISTS idx_items_tanggal ON items(tanggal);

	CREATE TABLE IF NOT EXISTS customer_aliases (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		alias TEXT NOT NULL UNIQUE COLLATE NOCASE,
		canonical TEXT NOT NULL,
		area TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX IF NOT EXISTS idx_customer_aliases_alias ON customer_aliases(alias);

	CREATE TABLE IF NOT EXISTS customer_locations (
		customer TEXT PRIMARY KEY COLLATE NOCASE,
		latitude REAL,
		longitude REAL,
		address TEXT NOT NULL DEFAULT '',
		recipient_name TEXT NOT NULL DEFAULT '',
		recipient_phone TEXT NOT NULL DEFAULT '',
		updated_at DATETIME NOT NULL DEFAULT (datetime('now'))
	);

	CREATE TABLE IF NOT EXISTS app_settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL DEFAULT '',
		updated_at DATETIME NOT NULL DEFAULT (datetime('now'))
	);

	CREATE TABLE IF NOT EXISTS deliveries (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		delivery_date TEXT NOT NULL,
		shipped_quantity TEXT NOT NULL,
		shipment_index INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX IF NOT EXISTS idx_deliveries_item_id ON deliveries(item_id);
	CREATE INDEX IF NOT EXISTS idx_deliveries_delivery_date ON deliveries(delivery_date);

	CREATE TABLE IF NOT EXISTS workday_policies (
		effective_from TEXT PRIMARY KEY,
		work_days TEXT NOT NULL,
		changed_at DATETIME NOT NULL DEFAULT (datetime('now'))
	);

	CREATE TABLE IF NOT EXISTS accurate_session (
		id               INTEGER PRIMARY KEY CHECK (id = 1),
		provider         TEXT NOT NULL DEFAULT 'web',
		email            TEXT NOT NULL DEFAULT '',
		device_id        TEXT NOT NULL DEFAULT '',
		cookies          TEXT NOT NULL DEFAULT '[]',
		tenant           TEXT NOT NULL DEFAULT '',
		official_session TEXT NOT NULL DEFAULT ''
	);
	INSERT OR IGNORE INTO accurate_session (id) VALUES (1);

	CREATE TABLE IF NOT EXISTS page_designs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		paper TEXT NOT NULL DEFAULT 'A4',
		paper_width_mm REAL NOT NULL DEFAULT 210,
		paper_height_mm REAL NOT NULL DEFAULT 297,
		label_width_mm REAL NOT NULL,
		label_height_mm REAL NOT NULL,
		cols INTEGER NOT NULL DEFAULT 1,
		rows INTEGER NOT NULL DEFAULT 1,
		gap_x_mm REAL NOT NULL DEFAULT 0,
		gap_y_mm REAL NOT NULL DEFAULT 0,
		margin_top_mm REAL NOT NULL DEFAULT 0,
        margin_left_mm REAL NOT NULL DEFAULT 0,
        is_audit_sheet INTEGER NOT NULL DEFAULT 0,
        label_layout TEXT DEFAULT NULL,
        settings_json TEXT NOT NULL DEFAULT '{}',
        created_at DATETIME NOT NULL DEFAULT (datetime('now')),
        updated_at DATETIME NOT NULL DEFAULT (datetime('now'))
    );
	CREATE TABLE IF NOT EXISTS label_layout_presets (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL UNIQUE COLLATE NOCASE,
		label_layout TEXT NOT NULL,
		created_at DATETIME NOT NULL DEFAULT (datetime('now')),
		updated_at DATETIME NOT NULL DEFAULT (datetime('now'))
	);


	CREATE TABLE IF NOT EXISTS delivery_drivers (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL UNIQUE COLLATE NOCASE,
		phone TEXT NOT NULL DEFAULT '',
		vehicle TEXT NOT NULL DEFAULT '',
		active INTEGER NOT NULL DEFAULT 1,
		created_at DATETIME NOT NULL DEFAULT (datetime('now')),
		updated_at DATETIME NOT NULL DEFAULT (datetime('now'))
	);

	CREATE TABLE IF NOT EXISTS delivery_runs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		title TEXT NOT NULL DEFAULT '',
		driver_id INTEGER NOT NULL DEFAULT 0,
		driver_name TEXT NOT NULL,
		areas TEXT NOT NULL DEFAULT '[]',
		delivery_date TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'PLANNED',
		notes TEXT NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL DEFAULT (datetime('now')),
		updated_at DATETIME NOT NULL DEFAULT (datetime('now'))
	);
	CREATE INDEX IF NOT EXISTS idx_delivery_runs_date ON delivery_runs(delivery_date);
	CREATE INDEX IF NOT EXISTS idx_delivery_runs_status ON delivery_runs(status);

	CREATE TABLE IF NOT EXISTS delivery_run_items (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		run_id INTEGER NOT NULL REFERENCES delivery_runs(id) ON DELETE CASCADE,
		source_key TEXT NOT NULL DEFAULT '',
		row_index INTEGER NOT NULL DEFAULT 0,
		order_id TEXT NOT NULL DEFAULT '',
		order_number TEXT NOT NULL DEFAULT '',
		ecatalog_number TEXT NOT NULL DEFAULT '',
		tanggal TEXT NOT NULL DEFAULT '',
		customer TEXT NOT NULL DEFAULT '',
		area TEXT NOT NULL DEFAULT '',
		nama_barang TEXT NOT NULL,
		satuan TEXT NOT NULL DEFAULT '',
		jumlah TEXT NOT NULL DEFAULT '',
		belum_terkirim TEXT NOT NULL DEFAULT '',
		planned_qty TEXT NOT NULL,
		status_order TEXT NOT NULL DEFAULT '',
		status_barang TEXT NOT NULL DEFAULT '',
		keterangan TEXT NOT NULL DEFAULT '',
		catatan TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		picked INTEGER NOT NULL DEFAULT 0,
		picked_at TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX IF NOT EXISTS idx_delivery_run_items_run_id ON delivery_run_items(run_id);
	CREATE INDEX IF NOT EXISTS idx_delivery_run_items_source_key ON delivery_run_items(source_key);

	CREATE TABLE IF NOT EXISTS datalogger_sessions (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		device_model TEXT NOT NULL DEFAULT '',
		serial_number TEXT NOT NULL DEFAULT '',
		record_count INTEGER NOT NULL DEFAULT 0,
		start_time TEXT NOT NULL DEFAULT '',
		end_time TEXT NOT NULL DEFAULT '',
		temp_min REAL NOT NULL DEFAULT 0,
		temp_max REAL NOT NULL DEFAULT 0,
		has_humidity INTEGER NOT NULL DEFAULT 0,
		created_at DATETIME NOT NULL DEFAULT (datetime('now'))
	);
	CREATE TABLE IF NOT EXISTS datalogger_records (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id INTEGER NOT NULL REFERENCES datalogger_sessions(id) ON DELETE CASCADE,
		timestamp TEXT NOT NULL,
		temperature REAL NOT NULL,
		humidity REAL,
		flags TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX IF NOT EXISTS idx_datalogger_records_session ON datalogger_records(session_id);
	CREATE INDEX IF NOT EXISTS idx_datalogger_records_ts ON datalogger_records(session_id, timestamp);
	CREATE TABLE IF NOT EXISTS datalogger_profiles (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL UNIQUE COLLATE NOCASE,
		config_json TEXT NOT NULL,
		created_at DATETIME NOT NULL DEFAULT (datetime('now')),
		updated_at DATETIME NOT NULL DEFAULT (datetime('now'))
	);
	CREATE TABLE IF NOT EXISTS purchase_order_items (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		row_index INTEGER NOT NULL,
		tanggal TEXT NOT NULL DEFAULT '',
		pemasok TEXT NOT NULL DEFAULT '',
		kode_barang TEXT NOT NULL DEFAULT '',
		nie TEXT NOT NULL DEFAULT '',
		nama_barang TEXT NOT NULL DEFAULT '',
		jumlah TEXT NOT NULL DEFAULT '',
		satuan TEXT NOT NULL DEFAULT '',
		status_order TEXT NOT NULL DEFAULT '',
		keterangan TEXT NOT NULL DEFAULT '',
		clients_json TEXT NOT NULL DEFAULT '[]',
		is_stock INTEGER NOT NULL DEFAULT 0,
		catatan TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX IF NOT EXISTS idx_po_items_tanggal ON purchase_order_items(tanggal);
	CREATE INDEX IF NOT EXISTS idx_po_items_pemasok ON purchase_order_items(pemasok);
	CREATE INDEX IF NOT EXISTS idx_po_items_status ON purchase_order_items(status_order);
	`
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}

	// In case tables were created with an earlier schema version without order_number
	_, _ = s.db.Exec(`ALTER TABLE orders ADD COLUMN order_number TEXT;`)
	_, _ = s.db.Exec(`ALTER TABLE orders ADD COLUMN ecatalog_number TEXT;`)
	_, _ = s.db.Exec(`ALTER TABLE items ADD COLUMN order_number TEXT;`)
	_, _ = s.db.Exec(`ALTER TABLE items ADD COLUMN ecatalog_number TEXT;`)
	_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_orders_order_number ON orders(order_number);`)
	_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_items_order_number ON items(order_number);`)
	_, _ = s.db.Exec(`ALTER TABLE sync_history ADD COLUMN duration_ms INTEGER DEFAULT 0;`)
	_, _ = s.db.Exec(`ALTER TABLE customer_aliases ADD COLUMN area TEXT NOT NULL DEFAULT '';`)

	_, _ = s.db.Exec(`ALTER TABLE accurate_session ADD COLUMN provider TEXT NOT NULL DEFAULT 'web';`)
	_, _ = s.db.Exec(`ALTER TABLE accurate_session ADD COLUMN official_session TEXT NOT NULL DEFAULT '';`)
	_, _ = s.db.Exec(`ALTER TABLE page_designs ADD COLUMN label_layout TEXT DEFAULT NULL;`)
	pageDesignColumns, err := s.db.Query(`PRAGMA table_info(page_designs)`)
	if err != nil {
		return fmt.Errorf("failed to inspect page design schema: %w", err)
	}
	hasSettingsJSON := false
	for pageDesignColumns.Next() {
		var cid int
		var name, dataType string
		var notNull, primaryKey int
		var defaultValue any
		if err := pageDesignColumns.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			pageDesignColumns.Close()
			return fmt.Errorf("failed to scan page design schema: %w", err)
		}
		if name == "settings_json" {
			hasSettingsJSON = true
		}
	}
	if err := pageDesignColumns.Err(); err != nil {
		pageDesignColumns.Close()
		return fmt.Errorf("failed to read page design schema: %w", err)
	}
	if err := pageDesignColumns.Close(); err != nil {
		return fmt.Errorf("failed to close page design schema rows: %w", err)
	}
	if !hasSettingsJSON {
		if _, err := s.db.Exec(`ALTER TABLE page_designs ADD COLUMN settings_json TEXT NOT NULL DEFAULT '{}'`); err != nil {
			return fmt.Errorf("failed to add page design settings column: %w", err)
		}
	}
	if err := s.migrateCustomerLocations(); err != nil {
		return fmt.Errorf("failed to migrate customer locations: %w", err)
	}
	if err := s.migrateUserRoles(); err != nil {
		return fmt.Errorf("failed to migrate user roles: %w", err)
	}
	seedPolicyJSON, _ := json.Marshal(normalizer.BaselineWorkDays)
	_, _ = s.db.Exec(`
		INSERT OR IGNORE INTO workday_policies (effective_from, work_days, changed_at)
		VALUES ('0001-01-01', ?, datetime('now'));
	`, string(seedPolicyJSON))

	// Migrate legacy DD/MM/YYYY dates in orders and items tables to ISO YYYY-MM-DD
	if err := s.migrateTanggal(); err != nil {
		return fmt.Errorf("failed to migrate tanggal: %w", err)
	}
	// Normalize any legacy empty or '-' status_order in items table
	_, _ = s.db.Exec(`UPDATE items SET status_order = 'BELUM SELESAI' WHERE TRIM(status_order) IN ('-', '') OR status_order IS NULL;`)
	if _, err := s.db.Exec(`UPDATE items SET status_barang = '' WHERE status_barang IS NULL`); err != nil {
		return fmt.Errorf("failed to repair legacy stock status: %w", err)
	}

	// Backfill deliveries from existing items that have no deliveries recorded yet
	bRows, err := s.db.Query(`
		SELECT id, tanggal_pengiriman FROM items
		WHERE id NOT IN (SELECT DISTINCT item_id FROM deliveries)
		  AND tanggal_pengiriman != ''
	`)
	if err == nil {
		type backfillItem struct {
			id       int64
			dateText string
		}
		var toBackfill []backfillItem
		for bRows.Next() {
			var b backfillItem
			if err := bRows.Scan(&b.id, &b.dateText); err == nil {
				toBackfill = append(toBackfill, b)
			}
		}
		bRows.Close()

		if len(toBackfill) > 0 {
			bStmt, err := s.db.Prepare(`
				INSERT INTO deliveries (item_id, delivery_date, shipped_quantity, shipment_index)
				VALUES (?, ?, ?, ?)
			`)
			if err == nil {
				defer bStmt.Close()
				for _, b := range toBackfill {
					entries := normalizer.ParseDeliveryEntries(b.dateText)
					for idx, entry := range entries {
						_, _ = bStmt.Exec(b.id, entry.Date, entry.Quantity, idx)
					}
				}
			}
		}
	}

	// Repair deliveries that have legacy dates or unparsed blob formats
	if err := s.repairDeliveries(); err != nil {
		return fmt.Errorf("failed to repair deliveries: %w", err)
	}
	return nil
}

func (s *Storage) migrateCustomerLocations() error {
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
		tx, err := s.db.BeginTx(context.Background(), nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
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
		return tx.Commit()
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

func parseStoredDate(val any) time.Time {
	if val == nil {
		return time.Time{}
	}
	switch v := val.(type) {
	case time.Time:
		if v.IsZero() {
			return time.Time{}
		}
		return time.Date(v.Year(), v.Month(), v.Day(), 0, 0, 0, 0, time.UTC)
	case *time.Time:
		if v == nil || v.IsZero() {
			return time.Time{}
		}
		return time.Date(v.Year(), v.Month(), v.Day(), 0, 0, 0, 0, time.UTC)
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return time.Time{}
		}
		return normalizer.ParseDate(trimmed)
	case []byte:
		trimmed := strings.TrimSpace(string(v))
		if trimmed == "" {
			return time.Time{}
		}
		return normalizer.ParseDate(trimmed)
	}
	return time.Time{}
}

func (s *Storage) migrateTanggal() error {
	// 1. Orders
	oRows, err := s.db.Query(`SELECT DISTINCT tanggal FROM orders WHERE tanggal LIKE '%/%'`)
	if err == nil {
		var legacyDates []string
		for oRows.Next() {
			var d string
			if err := oRows.Scan(&d); err == nil && strings.TrimSpace(d) != "" {
				legacyDates = append(legacyDates, d)
			}
		}
		_ = oRows.Close()

		if len(legacyDates) > 0 {
			stmt, err := s.db.Prepare(`UPDATE orders SET tanggal = ? WHERE tanggal = ?`)
			if err == nil {
				defer stmt.Close()
				for _, legacy := range legacyDates {
					parsed := normalizer.ParseDate(legacy)
					if !parsed.IsZero() {
						iso := parsed.Format("2006-01-02")
						_, _ = stmt.Exec(iso, legacy)
					}
				}
			}
		}
	}

	// 2. Items
	iRows, err := s.db.Query(`SELECT DISTINCT tanggal FROM items WHERE tanggal LIKE '%/%'`)
	if err == nil {
		var legacyDates []string
		for iRows.Next() {
			var d string
			if err := iRows.Scan(&d); err == nil && strings.TrimSpace(d) != "" {
				legacyDates = append(legacyDates, d)
			}
		}
		_ = iRows.Close()

		if len(legacyDates) > 0 {
			stmt, err := s.db.Prepare(`UPDATE items SET tanggal = ? WHERE tanggal = ?`)
			if err == nil {
				defer stmt.Close()
				for _, legacy := range legacyDates {
					parsed := normalizer.ParseDate(legacy)
					if !parsed.IsZero() {
						iso := parsed.Format("2006-01-02")
						_, _ = stmt.Exec(iso, legacy)
					}
				}
			}
		}
	}
	return nil
}

// repairDeliveries fixes legacy deliveries that were stored with DD/MM/YYYY dates
// or raw blobs (e.g. including unit text or multiple dates in a single row).
func (s *Storage) repairDeliveries() error {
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
		if err := rows.Scan(&it.itemID, &it.tanggalPengiriman); err == nil {
			itemsToRepair = append(itemsToRepair, it)
		}
	}
	_ = rows.Close()

	if len(itemsToRepair) == 0 {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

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
			continue
		}
		type simpleDel struct {
			date string
			qty  string
		}
		var stored []simpleDel
		for dRows.Next() {
			var sd simpleDel
			if err := dRows.Scan(&sd.date, &sd.qty); err == nil {
				stored = append(stored, sd)
			}
		}
		dRows.Close()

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

	return tx.Commit()
}

// SyncMirror replaces all existing items and orders with remote items and orders
// in a single atomic transaction. If anything fails, changes are rolled back.
func (s *Storage) SyncMirror(ctx context.Context, items []model.NormalizedItem, orders []model.Order) error {
	return s.syncMirrorAt(ctx, items, orders, time.Now().UTC())
}

func (s *Storage) syncMirrorAt(ctx context.Context, items []model.NormalizedItem, orders []model.Order, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	oldStates, err := readOrderStates(ctx, tx)
	if err != nil {
		return fmt.Errorf("failed to read previous order states: %w", err)
	}
	// Clear existing deliveries, items and orders
	if _, err := tx.ExecContext(ctx, "DELETE FROM deliveries"); err != nil {
		return fmt.Errorf("failed to clear existing deliveries: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM items"); err != nil {
		return fmt.Errorf("failed to clear existing items: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM orders"); err != nil {
		return fmt.Errorf("failed to clear existing orders: %w", err)
	}

	// Auto-group orders if orders slice is empty but items are provided
	if len(orders) == 0 && len(items) > 0 {
		orders = normalizer.GroupOrders(items)
	}
	// Build map of known areas per customer across orders and items in batch
	customerAreaMap := make(map[string]string)
	for _, ord := range orders {
		normArea := normalizer.NormalizeArea(ord.Area)
		if normArea != "" && ord.Customer != "" {
			custKey := strings.ToLower(strings.TrimSpace(ord.Customer))
			if _, exists := customerAreaMap[custKey]; !exists {
				customerAreaMap[custKey] = normArea
			}
		}
		for _, oi := range ord.Items {
			normArea := normalizer.NormalizeArea(oi.Area)
			if normArea != "" && ord.Customer != "" {
				custKey := strings.ToLower(strings.TrimSpace(ord.Customer))
				if _, exists := customerAreaMap[custKey]; !exists {
					customerAreaMap[custKey] = normArea
				}
			}
		}
	}
	for _, it := range items {
		normArea := normalizer.NormalizeArea(it.Area)
		if normArea != "" && it.Customer != "" {
			custKey := strings.ToLower(strings.TrimSpace(it.Customer))
			if _, exists := customerAreaMap[custKey]; !exists {
				customerAreaMap[custKey] = normArea
			}
		}
	}

	// Ensure all orders have resolved area if known
	for i := range orders {
		if normalizer.NormalizeArea(orders[i].Area) == "" && orders[i].Customer != "" {
			custKey := strings.ToLower(strings.TrimSpace(orders[i].Customer))
			if knownArea, ok := customerAreaMap[custKey]; ok && knownArea != "" {
				orders[i].Area = knownArea
				for j := range orders[i].Items {
					if orders[i].Items[j].Area == "" {
						orders[i].Items[j].Area = orders[i].Area
					}
				}
			}
		} else if orders[i].Area != "" {
			for j := range orders[i].Items {
				if orders[i].Items[j].Area == "" {
					orders[i].Items[j].Area = orders[i].Area
				}
			}
		}
	}

	// Ensure all items have resolved area if known
	for i := range items {
		if normalizer.NormalizeArea(items[i].Area) == "" && items[i].Customer != "" {
			custKey := strings.ToLower(strings.TrimSpace(items[i].Customer))
			if knownArea, ok := customerAreaMap[custKey]; ok && knownArea != "" {
				items[i].Area = knownArea
			}
		}
	}

	// Build map from row index to order ID
	orderIDByRowIndex := make(map[int]string, len(items))
	for _, ord := range orders {
		for _, oi := range ord.Items {
			if oi.RowIndex > 0 {
				orderIDByRowIndex[oi.RowIndex] = ord.ID
			}
		}
	}

	// Helper to resolve order ID for a normalized item
	resolveOrderID := func(it model.NormalizedItem) string {
		if it.RowIndex > 0 {
			if id, ok := orderIDByRowIndex[it.RowIndex]; ok {
				return id
			}
		}
		for _, ord := range orders {
			if ord.Customer == it.Customer && ord.Tanggal.Equal(it.Tanggal) {
				return ord.ID
			}
		}
		return ""
	}

	// Calculate item counts per order
	orderItemCounts := make(map[string]int, len(orders))
	for _, ord := range orders {
		orderItemCounts[ord.ID] = len(ord.Items)
	}
	if len(items) > 0 {
		counts := make(map[string]int)
		for _, it := range items {
			ordID := resolveOrderID(it)
			if ordID != "" {
				counts[ordID]++
			}
		}
		for ordID, count := range counts {
			orderItemCounts[ordID] = count
		}
	}

	now = now.UTC()

	orderByID := make(map[string]model.Order, len(orders))
	for _, ord := range orders {
		orderByID[ord.ID] = ord
	}

	// Insert orders
	orderStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO orders (id, order_number, ecatalog_number, tanggal, customer, area, total_items, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("failed to prepare order insert statement: %w", err)
	}
	defer orderStmt.Close()

	for _, ord := range orders {
		total := orderItemCounts[ord.ID]
		if total == 0 && len(ord.Items) > 0 {
			total = len(ord.Items)
		}
		cleanArea := normalizer.NormalizeArea(ord.Area)
		if cleanArea == "" && ord.Customer != "" {
			custKey := strings.ToLower(strings.TrimSpace(ord.Customer))
			if knownArea, ok := customerAreaMap[custKey]; ok && knownArea != "" {
				cleanArea = knownArea
			}
		}
		tanggalStr := ""
		if !ord.Tanggal.IsZero() {
			tanggalStr = ord.Tanggal.UTC().Format("2006-01-02")
		}
		if _, err := orderStmt.ExecContext(ctx, ord.ID, ord.OrderNumber, ord.EcatalogNumber, tanggalStr, ord.Customer, cleanArea, total, now); err != nil {
			return fmt.Errorf("failed to insert order %s: %w", ord.ID, err)
		}
	}

	// Insert items
	itemStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO items (
			row_index, order_id, order_number, ecatalog_number, tanggal, customer, area,
			nama_barang, jumlah, satuan, tanggal_pengiriman,
			lead_time_pengiriman, jumlah_terkirim, belum_terkirim,
			status_order, status_barang, keterangan, catatan
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("failed to prepare item insert statement: %w", err)
	}
	defer itemStmt.Close()

	deliveryStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO deliveries (item_id, delivery_date, shipped_quantity, shipment_index)
		VALUES (?, ?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("failed to prepare delivery statement: %w", err)
	}
	defer deliveryStmt.Close()

	totalItemsCount := 0
	if len(items) > 0 {
		totalItemsCount = len(items)
		for _, it := range items {
			ordID := resolveOrderID(it)
			orderNum := it.OrderNumber
			ecatNum := it.EcatalogNumber
			if ord, ok := orderByID[ordID]; ok {
				if orderNum == "" {
					orderNum = ord.OrderNumber
				}
				if ecatNum == "" {
					ecatNum = ord.EcatalogNumber
				}
			}
			cleanArea := normalizer.NormalizeArea(it.Area)
			if cleanArea == "" {
				if ord, ok := orderByID[ordID]; ok {
					cleanArea = normalizer.NormalizeArea(ord.Area)
				}
			}
			if cleanArea == "" && it.Customer != "" {
				custKey := strings.ToLower(strings.TrimSpace(it.Customer))
				if knownArea, ok := customerAreaMap[custKey]; ok && knownArea != "" {
					cleanArea = knownArea
				}
			}
			tanggalStr := ""
			if !it.Tanggal.IsZero() {
				tanggalStr = it.Tanggal.UTC().Format("2006-01-02")
			}
			res, err := itemStmt.ExecContext(ctx,
				it.RowIndex, ordID, orderNum, ecatNum, tanggalStr, it.Customer, cleanArea,
				it.NamaBarang, it.Jumlah, it.Satuan, it.TanggalPengiriman,
				it.LeadTimePengiriman, it.JumlahTerkirim, it.BelumTerkirim,
				normalizer.NormalizeStatusOrder(it.StatusOrder), it.StatusBarang, it.Keterangan, it.Catatan,
			)
			if err != nil {
				return fmt.Errorf("failed to insert item (row %d): %w", it.RowIndex, err)
			}
			itemID, err := res.LastInsertId()
			if err != nil {
				return fmt.Errorf("failed to get item insert id (row %d): %w", it.RowIndex, err)
			}
			delEntries := normalizer.ParseDeliveryEntries(it.TanggalPengiriman)
			for dIdx, dEntry := range delEntries {
				if _, err := deliveryStmt.ExecContext(ctx, itemID, dEntry.Date, dEntry.Quantity, dIdx); err != nil {
					return fmt.Errorf("failed to insert delivery (item %d, entry %d): %w", itemID, dIdx, err)
				}
			}
		}
	} else {
		// Populate from orders if items slice is empty
		for _, ord := range orders {
			for _, oi := range ord.Items {
				totalItemsCount++
				orderNum := oi.OrderNumber
				if orderNum == "" {
					orderNum = ord.OrderNumber
				}
				ecatNum := oi.EcatalogNumber
				if ecatNum == "" {
					ecatNum = ord.EcatalogNumber
				}
				cleanArea := normalizer.NormalizeArea(oi.Area)
				if cleanArea == "" {
					cleanArea = normalizer.NormalizeArea(ord.Area)
				}
				if cleanArea == "" && ord.Customer != "" {
					custKey := strings.ToLower(strings.TrimSpace(ord.Customer))
					if knownArea, ok := customerAreaMap[custKey]; ok && knownArea != "" {
						cleanArea = knownArea
					}
				}
				tanggalStr := ""
				if !ord.Tanggal.IsZero() {
					tanggalStr = ord.Tanggal.UTC().Format("2006-01-02")
				}
				res, err := itemStmt.ExecContext(ctx,
					oi.RowIndex, ord.ID, orderNum, ecatNum, tanggalStr, ord.Customer, cleanArea,
					oi.NamaBarang, oi.Jumlah, oi.Satuan, oi.TanggalPengiriman,
					oi.LeadTimePengiriman, oi.JumlahTerkirim, oi.BelumTerkirim,
					normalizer.NormalizeStatusOrder(oi.StatusOrder), oi.StatusBarang, oi.Keterangan, oi.Catatan,
				)
				if err != nil {
					return fmt.Errorf("failed to insert order item (order %s, row %d): %w", ord.ID, oi.RowIndex, err)
				}
				itemID, err := res.LastInsertId()
				if err != nil {
					return fmt.Errorf("failed to get order item insert id (order %s, row %d): %w", ord.ID, oi.RowIndex, err)
				}
				delEntries := normalizer.ParseDeliveryEntries(oi.TanggalPengiriman)
				for dIdx, dEntry := range delEntries {
					if _, err := deliveryStmt.ExecContext(ctx, itemID, dEntry.Date, dEntry.Quantity, dIdx); err != nil {
						return fmt.Errorf("failed to insert delivery (item %d, entry %d): %w", itemID, dIdx, err)
					}
				}
			}
		}
	}

	// Record sync history in the same transaction
	// Record sync history and its derived status snapshot atomically.
	result, err := tx.ExecContext(ctx, `
		INSERT INTO sync_history (synced_at, status, items_count, orders_count, error_message)
		VALUES (?, ?, ?, ?, ?)
	`, now, "SUCCESS", totalItemsCount, len(orders), "")
	if err != nil {
		return fmt.Errorf("failed to record sync history: %w", err)
	}
	syncID, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("failed to read sync history ID: %w", err)
	}
	newStates, err := readOrderStates(ctx, tx)
	if err != nil {
		return fmt.Errorf("failed to read current order states: %w", err)
	}
	statusCounts, err := orderStatusCounts(ctx, tx)
	if err != nil {
		return fmt.Errorf("failed to derive order status snapshot: %w", err)
	}
	countsJSON, err := json.Marshal(statusCounts)
	if err != nil {
		return fmt.Errorf("failed to encode order status snapshot: %w", err)
	}
	location, err := time.LoadLocation("Asia/Makassar")
	if err != nil {
		return fmt.Errorf("failed to load snapshot timezone: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO sync_status_snapshots (sync_history_id, snapshot_date, status_counts_json)
		VALUES (?, ?, ?)
	`, syncID, now.In(location).Format("2006-01-02"), string(countsJSON)); err != nil {
		return fmt.Errorf("failed to record order status snapshot: %w", err)
	}
	if err := recordDailyOrderStatuses(ctx, tx, syncID, now.In(location).Format("2006-01-02"), oldStates, newStates); err != nil {
		return fmt.Errorf("failed to record daily order status outcomes: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit sync transaction: %w", err)
	}

	return nil
}

type orderState struct {
	ID, Number, Date, Customer, Status string
	FirstRow                           int
}

func readOrderStates(ctx context.Context, tx *sql.Tx) ([]orderState, error) {
	rows, err := tx.QueryContext(ctx, `SELECT o.id, o.order_number, o.tanggal, o.customer, i.status_order, COALESCE(i.row_index, 0) FROM orders o LEFT JOIN items i ON i.order_id = o.id ORDER BY o.id, i.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := make([]orderState, 0)
	statusLists := make([][]string, 0)
	for rows.Next() {
		var state orderState
		var status sql.NullString
		if err := rows.Scan(&state.ID, &state.Number, &state.Date, &state.Customer, &status, &state.FirstRow); err != nil {
			return nil, err
		}
		if len(states) == 0 || states[len(states)-1].ID != state.ID {
			states = append(states, state)
			statusLists = append(statusLists, nil)
		}
		idx := len(states) - 1
		if states[idx].FirstRow <= 0 && state.FirstRow > 0 {
			states[idx].FirstRow = state.FirstRow
		}
		statusLists[idx] = append(statusLists[idx], strings.ToUpper(strings.TrimSpace(status.String)))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	priority := []string{"BELUM SELESAI", "PROSES", "PENDING"}
	for i, statuses := range statusLists {
		allCancelled := len(statuses) > 0
		for _, status := range statuses {
			if model.OrderStatus(status) != model.OrderCancelled && model.OrderStatus(status) != model.OrderCancel {
				allCancelled = false
				break
			}
		}
		if allCancelled {
			states[i].Status = "BATAL"
			continue
		}
		for _, preferred := range priority {
			for _, status := range statuses {
				if status == preferred {
					states[i].Status = preferred
					break
				}
			}
			if states[i].Status != "" {
				break
			}
		}
		if states[i].Status == "" {
			for _, status := range statuses {
				if status != "" && model.OrderStatus(status) != model.OrderCancelled && model.OrderStatus(status) != model.OrderCancel {
					states[i].Status = status
					break
				}
			}
		}
		if states[i].Status == "" {
			states[i].Status = "PENDING"
		}
	}
	return states, nil
}

func orderStatusCounts(ctx context.Context, tx *sql.Tx) (map[string]int, error) {
	states, err := readOrderStates(ctx, tx)
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int)
	for _, state := range states {
		counts[state.Status]++
	}
	return counts, nil
}

func identityTuple(kind string, values ...string) string {
	encoded, _ := json.Marshal(append([]string{kind}, values...))
	return string(encoded)
}

func orderFallbackKey(state orderState) string {
	customer := strings.ToLower(strings.TrimSpace(state.Customer))
	if state.FirstRow > 0 {
		return identityTuple("row", state.Date, customer, strconv.Itoa(state.FirstRow))
	}
	return identityTuple("id", state.Date, customer, state.ID)
}

func dailyOrderKeys(oldStates, newStates []orderState) (map[string]string, map[string]string, error) {
	counts := make(map[string][2]int)
	for _, state := range oldStates {
		number := strings.ToUpper(strings.TrimSpace(state.Number))
		if number != "" {
			value := counts[number]
			value[0]++
			counts[number] = value
		}
	}
	for _, state := range newStates {
		number := strings.ToUpper(strings.TrimSpace(state.Number))
		if number != "" {
			value := counts[number]
			value[1]++
			counts[number] = value
		}
	}
	keys := func(states []orderState, side int) (map[string]string, error) {
		result := make(map[string]string, len(states))
		seenFallback := make(map[string]string, len(states))
		seen := make(map[string]string, len(states))
		for _, state := range states {
			fallback := orderFallbackKey(state)
			if prior, exists := seenFallback[fallback]; exists {
				return nil, fmt.Errorf("duplicate fallback order identity for %q and %q", prior, state.ID)
			}
			seenFallback[fallback] = state.ID
			customer := strings.ToLower(strings.TrimSpace(state.Customer))
			number := strings.ToUpper(strings.TrimSpace(state.Number))
			key := ""
			if number != "" && counts[number][side] == 1 && counts[number][1-side] == 1 {
				key = identityTuple("number", number, state.Date, customer)
			} else if state.FirstRow > 0 {
				key = identityTuple("row", state.Date, customer, strconv.Itoa(state.FirstRow))
			} else {
				key = identityTuple("id", state.Date, customer, state.ID)
			}
			if prior, exists := seen[key]; exists {
				return nil, fmt.Errorf("duplicate order identity for %q and %q", prior, state.ID)
			}
			seen[key] = state.ID
			result[state.ID] = key
		}
		return result, nil
	}
	oldKeys, err := keys(oldStates, 0)
	if err != nil {
		return nil, nil, err
	}
	newKeys, err := keys(newStates, 1)
	if err != nil {
		return nil, nil, err
	}
	return oldKeys, newKeys, nil
}

func recordDailyOrderStatuses(ctx context.Context, tx *sql.Tx, syncID int64, day string, oldStates, newStates []orderState) error {
	oldKeys, newKeys, err := dailyOrderKeys(oldStates, newStates)
	if err != nil {
		return err
	}
	existingKeys := make(map[string]struct{})
	existingRows, err := tx.QueryContext(ctx, `SELECT order_key FROM daily_order_statuses WHERE day=?`, day)
	if err != nil {
		return err
	}
	for existingRows.Next() {
		var key string
		if err := existingRows.Scan(&key); err != nil {
			existingRows.Close()
			return err
		}
		existingKeys[key] = struct{}{}
	}
	if err := existingRows.Err(); err != nil {
		existingRows.Close()
		return err
	}
	if err := existingRows.Close(); err != nil {
		return err
	}
	for _, state := range oldStates {
		if _, ok := existingKeys[orderFallbackKey(state)]; ok {
			oldKeys[state.ID] = orderFallbackKey(state)
		}
	}
	for _, state := range newStates {
		if _, ok := existingKeys[orderFallbackKey(state)]; ok {
			newKeys[state.ID] = orderFallbackKey(state)
		}
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM daily_order_status_days WHERE day = ?)`, day).Scan(&exists); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO daily_order_status_days(day, sync_history_id) VALUES(?, ?) ON CONFLICT(day) DO UPDATE SET sync_history_id=excluded.sync_history_id`, day, syncID); err != nil {
		return err
	}
	if exists == 0 {
		for _, state := range oldStates {
			if _, err := tx.ExecContext(ctx, `INSERT INTO daily_order_statuses(day, order_key, baseline_status, latest_status, present) VALUES(?, ?, ?, ?, 0)`, day, oldKeys[state.ID], state.Status, state.Status); err != nil {
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE daily_order_statuses SET present=0 WHERE day=?`, day); err != nil {
		return err
	}
	for _, state := range newStates {
		if _, err := tx.ExecContext(ctx, `INSERT INTO daily_order_statuses(day, order_key, baseline_status, latest_status, present) VALUES(?, ?, NULL, ?, 1) ON CONFLICT(day, order_key) DO UPDATE SET baseline_status=COALESCE(daily_order_statuses.baseline_status, excluded.baseline_status), latest_status=excluded.latest_status, present=1`, day, newKeys[state.ID], state.Status); err != nil {
			return err
		}
	}
	return nil
}

// RecordSync records a standalone sync history entry (e.g. for sync failures).
func (s *Storage) RecordSync(ctx context.Context, status string, itemsCount, ordersCount int, errMsg string, durationMs int64) error {
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sync_history (synced_at, status, items_count, orders_count, error_message, duration_ms)
		VALUES (?, ?, ?, ?, ?, ?)
	`, now, status, itemsCount, ordersCount, errMsg, durationMs)
	if err != nil {
		return fmt.Errorf("failed to record sync: %w", err)
	}
	return nil
}

// UpdateLastSyncDuration updates the duration of the most recent sync record.
func (s *Storage) UpdateLastSyncDuration(ctx context.Context, durationMs int64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE sync_history SET duration_ms = ? WHERE id = (SELECT MAX(id) FROM sync_history)", durationMs)
	if err != nil {
		return fmt.Errorf("failed to update last sync duration: %w", err)
	}
	return nil
}

// GetCustomerAliases returns a map of lowercase alias (and lowercase canonical) to CustomerAlias.
func (s *Storage) GetCustomerAliases(ctx context.Context) (map[string]model.CustomerAlias, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT LOWER(alias), canonical, COALESCE(area, '') FROM customer_aliases")
	if err != nil {
		return nil, fmt.Errorf("failed to query customer aliases: %w", err)
	}
	defer rows.Close()

	aliases := make(map[string]model.CustomerAlias)
	for rows.Next() {
		var a, c, area string
		if err := rows.Scan(&a, &c, &area); err != nil {
			return nil, fmt.Errorf("failed to scan customer alias: %w", err)
		}
		cleanArea := strings.TrimSpace(area)
		if norm := normalizer.NormalizeArea(cleanArea); norm != "" {
			cleanArea = norm
		}
		aliases[a] = model.CustomerAlias{
			Alias:     a,
			Canonical: c,
			Area:      cleanArea,
		}
		cLower := strings.ToLower(strings.TrimSpace(c))
		if _, exists := aliases[cLower]; !exists && cleanArea != "" {
			aliases[cLower] = model.CustomerAlias{
				Canonical: c,
				Area:      cleanArea,
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error reading customer alias rows: %w", err)
	}
	return aliases, nil
}

// GetCustomerAliasesGrouped returns customer aliases grouped by canonical name, ordered by canonical then alias.
func (s *Storage) GetCustomerAliasesGrouped(ctx context.Context) ([]CustomerAliasGroup, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT alias, canonical, COALESCE(area, '') FROM customer_aliases ORDER BY canonical COLLATE NOCASE, alias COLLATE NOCASE")
	if err != nil {
		return nil, fmt.Errorf("failed to query grouped customer aliases: %w", err)
	}
	defer rows.Close()

	groupsMap := make(map[string][]string)
	areaMap := make(map[string]string)
	var canonicalOrder []string

	for rows.Next() {
		var alias, canonical, area string
		if err := rows.Scan(&alias, &canonical, &area); err != nil {
			return nil, fmt.Errorf("failed to scan customer alias: %w", err)
		}
		if _, exists := groupsMap[canonical]; !exists {
			canonicalOrder = append(canonicalOrder, canonical)
		}
		groupsMap[canonical] = append(groupsMap[canonical], alias)
		if area != "" && areaMap[canonical] == "" {
			areaMap[canonical] = area
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error reading grouped customer alias rows: %w", err)
	}

	type locDetails struct {
		lat            *float64
		lng            *float64
		address        string
		recipientName  string
		recipientPhone string
	}
	locMap := make(map[string]locDetails)
	locRows, err := s.db.QueryContext(ctx, "SELECT customer, latitude, longitude, address, recipient_name, recipient_phone FROM customer_locations")
	if err != nil {
		return nil, fmt.Errorf("failed to query customer locations: %w", err)
	}
	defer locRows.Close()
	for locRows.Next() {
		var cust string
		var lat, lng sql.NullFloat64
		var addr, recName, recPhone string
		if err := locRows.Scan(&cust, &lat, &lng, &addr, &recName, &recPhone); err != nil {
			return nil, fmt.Errorf("failed to scan customer location: %w", err)
		}
		var d locDetails
		if lat.Valid && lng.Valid {
			vLat := lat.Float64
			vLng := lng.Float64
			d.lat = &vLat
			d.lng = &vLng
		}
		d.address = addr
		d.recipientName = recName
		d.recipientPhone = recPhone
		locMap[strings.ToLower(strings.TrimSpace(cust))] = d
	}
	if err := locRows.Err(); err != nil {
		return nil, fmt.Errorf("error reading customer location rows: %w", err)
	}

	result := make([]CustomerAliasGroup, 0, len(canonicalOrder))
	for _, c := range canonicalOrder {
		grp := CustomerAliasGroup{
			Canonical: c,
			Area:      areaMap[c],
			Aliases:   groupsMap[c],
		}
		if d, ok := locMap[strings.ToLower(strings.TrimSpace(c))]; ok {
			grp.Latitude = d.lat
			grp.Longitude = d.lng
			if d.address != "" {
				v := d.address
				grp.Address = &v
			}
			if d.recipientName != "" {
				v := d.recipientName
				grp.RecipientName = &v
			}
			if d.recipientPhone != "" {
				v := d.recipientPhone
				grp.RecipientPhone = &v
			}
		}
		result = append(result, grp)
	}
	return result, nil
}

// ImportCustomerAliasesResult contains counts and non-fatal errors from importing customer aliases.
type ImportCustomerAliasesResult struct {
	Imported int      `json:"imported"`
	Skipped  int      `json:"skipped"`
	Errors   []string `json:"errors,omitempty"`
}

// GetCustomerAliasesFlat returns all customer alias mappings ordered by canonical and alias.
func (s *Storage) GetCustomerAliasesFlat(ctx context.Context) ([]model.CustomerAlias, error) {
	query := "SELECT alias, canonical, COALESCE(area, '') FROM customer_aliases ORDER BY canonical COLLATE NOCASE, alias COLLATE NOCASE"
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query customer aliases: %w", err)
	}
	defer rows.Close()

	var result []model.CustomerAlias
	for rows.Next() {
		var a model.CustomerAlias
		if err := rows.Scan(&a.Alias, &a.Canonical, &a.Area); err != nil {
			return nil, fmt.Errorf("failed to scan customer alias: %w", err)
		}
		result = append(result, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read customer aliases: %w", err)
	}
	return result, nil
}

// CustomerLocation represents saved WGS84 coordinates and delivery contact details for a customer.
type CustomerLocation struct {
	Customer       string   `json:"customer"`
	Latitude       *float64 `json:"latitude,omitempty"`
	Longitude      *float64 `json:"longitude,omitempty"`
	Address        string   `json:"address,omitempty"`
	RecipientName  string   `json:"recipient_name,omitempty"`
	RecipientPhone string   `json:"recipient_phone,omitempty"`
}

// CustomerAliasesDocument represents the versioned JSON interchange document for customer aliases.
type CustomerAliasesDocument struct {
	Version   int                  `json:"version"`
	Aliases   []CustomerAliasEntry `json:"aliases"`
	Locations []CustomerLocation   `json:"locations,omitempty"`
}

// CustomerAliasEntry represents a single customer alias mapping in CustomerAliasesDocument.
type CustomerAliasEntry struct {
	Alias     string `json:"alias"`
	Canonical string `json:"canonical"`
	Area      string `json:"area"`
}

// ValidationError indicates a client-provided customer alias payload or parameter failed validation.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

// Unwrap identifies validation failures while preserving the specific message.
func (e *ValidationError) Unwrap() error {
	return ErrValidation
}

func validateCoordinates(lat, lng float64) error {
	if math.IsNaN(lat) || math.IsInf(lat, 0) || math.IsNaN(lng) || math.IsInf(lng, 0) ||
		lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return &ValidationError{Message: "latitude must be between -90 and 90 and longitude between -180 and 180"}
	}
	return nil
}

// SetCustomerDetails creates, updates, or clears WGS84 coordinates and contact details for a customer.
func (s *Storage) SetCustomerDetails(ctx context.Context, customer string, lat, lng *float64, address, recipientName, recipientPhone string) error {
	trimmed := strings.TrimSpace(customer)
	if trimmed == "" {
		return &ValidationError{Message: "customer cannot be empty"}
	}
	if (lat == nil) != (lng == nil) {
		return &ValidationError{Message: "latitude and longitude must both be provided or both be null"}
	}
	trimmedAddr := strings.TrimSpace(address)
	trimmedRecName := strings.TrimSpace(recipientName)
	trimmedRecPhone := strings.TrimSpace(recipientPhone)
	if lat == nil && lng == nil && trimmedAddr == "" && trimmedRecName == "" && trimmedRecPhone == "" {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM customer_locations WHERE customer = ? COLLATE NOCASE`, trimmed); err != nil {
			return fmt.Errorf("failed to clear customer details: %w", err)
		}
		return nil
	}
	var latArg, lngArg any
	if lat != nil && lng != nil {
		if err := validateCoordinates(*lat, *lng); err != nil {
			return err
		}
		latArg = *lat
		lngArg = *lng
	}
	query := `
		INSERT INTO customer_locations (customer, latitude, longitude, address, recipient_name, recipient_phone, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, datetime('now'))
		ON CONFLICT(customer) DO UPDATE SET
			customer = excluded.customer,
			latitude = excluded.latitude,
			longitude = excluded.longitude,
			address = excluded.address,
			recipient_name = excluded.recipient_name,
			recipient_phone = excluded.recipient_phone,
			updated_at = datetime('now')
	`
	if _, err := s.db.ExecContext(ctx, query, trimmed, latArg, lngArg, trimmedAddr, trimmedRecName, trimmedRecPhone); err != nil {
		return fmt.Errorf("failed to set customer details: %w", err)
	}
	return nil
}

// SetCustomerLocation creates, updates, or clears WGS84 coordinates for a customer while preserving contact details.
func (s *Storage) SetCustomerLocation(ctx context.Context, customer string, lat, lng *float64) error {
	trimmed := strings.TrimSpace(customer)
	if trimmed == "" {
		return &ValidationError{Message: "customer cannot be empty"}
	}
	var addr, recName, recPhone string
	err := s.db.QueryRowContext(ctx, `SELECT address, recipient_name, recipient_phone FROM customer_locations WHERE customer = ? COLLATE NOCASE`, trimmed).Scan(&addr, &recName, &recPhone)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("failed to load existing customer details: %w", err)
	}
	return s.SetCustomerDetails(ctx, trimmed, lat, lng, addr, recName, recPhone)
}

// GetCustomerLocationRow returns the stored location and contact details for a customer if present.
func (s *Storage) GetCustomerLocationRow(ctx context.Context, customer string) (*CustomerLocation, error) {
	trimmed := strings.TrimSpace(customer)
	if trimmed == "" {
		return nil, &ValidationError{Message: "customer cannot be empty"}
	}
	var loc CustomerLocation
	var lat, lng sql.NullFloat64
	err := s.db.QueryRowContext(ctx,
		"SELECT customer, latitude, longitude, address, recipient_name, recipient_phone FROM customer_locations WHERE customer = ? COLLATE NOCASE",
		trimmed,
	).Scan(&loc.Customer, &lat, &lng, &loc.Address, &loc.RecipientName, &loc.RecipientPhone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to query customer location: %w", err)
	}
	if lat.Valid && lng.Valid {
		vLat := lat.Float64
		vLng := lng.Float64
		loc.Latitude = &vLat
		loc.Longitude = &vLng
	}
	return &loc, nil
}

// GetCustomerLocations returns all saved customer locations and contact details ordered by customer name.
func (s *Storage) GetCustomerLocations(ctx context.Context) ([]CustomerLocation, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT customer, latitude, longitude, address, recipient_name, recipient_phone FROM customer_locations ORDER BY customer COLLATE NOCASE")
	if err != nil {
		return nil, fmt.Errorf("failed to query customer locations: %w", err)
	}
	defer rows.Close()

	var result []CustomerLocation
	for rows.Next() {
		var loc CustomerLocation
		var lat, lng sql.NullFloat64
		if err := rows.Scan(&loc.Customer, &lat, &lng, &loc.Address, &loc.RecipientName, &loc.RecipientPhone); err != nil {
			return nil, fmt.Errorf("failed to scan customer location: %w", err)
		}
		if lat.Valid && lng.Valid {
			vLat := lat.Float64
			vLng := lng.Float64
			loc.Latitude = &vLat
			loc.Longitude = &vLng
		}
		result = append(result, loc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error reading customer location rows: %w", err)
	}
	return result, nil
}

// ExportCustomerAliasesJSON returns the version-1 JSON document of all customer aliases ordered by canonical and alias.
func (s *Storage) ExportCustomerAliasesJSON(ctx context.Context) ([]byte, error) {
	aliases, err := s.GetCustomerAliasesFlat(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get customer aliases for export: %w", err)
	}
	locations, err := s.GetCustomerLocations(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get customer locations for export: %w", err)
	}

	entries := make([]CustomerAliasEntry, 0, len(aliases))
	for _, a := range aliases {
		entries = append(entries, CustomerAliasEntry{
			Alias:     a.Alias,
			Canonical: a.Canonical,
			Area:      a.Area,
		})
	}

	doc := CustomerAliasesDocument{
		Version:   1,
		Aliases:   entries,
		Locations: locations,
	}

	return json.Marshal(doc)
}

func applyCustomerAliasTx(ctx context.Context, tx *sql.Tx, trimmedAlias, trimmedCanonical, trimmedArea string) error {
	query := `
		INSERT INTO customer_aliases (alias, canonical, area)
		VALUES (?, ?, ?)
		ON CONFLICT(alias) DO UPDATE SET canonical = excluded.canonical, area = excluded.area
	`
	if _, err := tx.ExecContext(ctx, query, trimmedAlias, trimmedCanonical, trimmedArea); err != nil {
		return fmt.Errorf("failed to set customer alias: %w", err)
	}

	canonicalArea := ""
	if trimmedArea == "" {
		for _, table := range []string{"orders", "items"} {
			query := `SELECT COALESCE(MAX(NULLIF(TRIM(area), '')), '') FROM ` + table + ` WHERE customer = ? COLLATE BINARY`
			if err := tx.QueryRowContext(ctx, query, trimmedCanonical).Scan(&canonicalArea); err != nil {
				return fmt.Errorf("failed to find canonical customer area in %s: %w", table, err)
			}
			if canonicalArea != "" {
				break
			}
		}
	}
	for _, table := range []string{"orders", "items"} {
		query := `UPDATE ` + table + ` SET customer = ?, area = CASE WHEN ? != '' THEN ? WHEN TRIM(COALESCE(area, '')) = '' THEN ? ELSE area END WHERE customer = ? COLLATE NOCASE`
		if _, err := tx.ExecContext(ctx, query, trimmedCanonical, trimmedArea, trimmedArea, canonicalArea, trimmedAlias); err != nil {
			return fmt.Errorf("failed to canonicalize customer alias in %s: %w", table, err)
		}
	}
	if strings.EqualFold(trimmedAlias, trimmedCanonical) {
		if _, err := tx.ExecContext(ctx, `UPDATE customer_locations SET customer = ?, updated_at = datetime('now') WHERE customer = ? COLLATE NOCASE`, trimmedCanonical, trimmedAlias); err != nil {
			return fmt.Errorf("failed to update customer location casing: %w", err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE OR IGNORE customer_locations SET customer = ?, updated_at = datetime('now') WHERE customer = ? COLLATE NOCASE`, trimmedCanonical, trimmedAlias); err != nil {
			return fmt.Errorf("failed to migrate customer location: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM customer_locations WHERE customer = ? COLLATE NOCASE`, trimmedAlias); err != nil {
			return fmt.Errorf("failed to clean up migrated customer location: %w", err)
		}
	}
	return nil
}

// SetCustomerAlias creates or updates an alias mapping and canonicalizes existing rows.
func (s *Storage) SetCustomerAlias(ctx context.Context, alias, canonical, area string) error {
	trimmedAlias := strings.TrimSpace(alias)
	trimmedCanonical := strings.TrimSpace(canonical)
	trimmedArea := strings.TrimSpace(area)
	if norm := normalizer.NormalizeArea(trimmedArea); norm != "" {
		trimmedArea = norm
	}
	if trimmedAlias == "" || trimmedCanonical == "" {
		return fmt.Errorf("alias and canonical cannot be empty")
	}
	if trimmedAlias == trimmedCanonical {
		return fmt.Errorf("alias cannot be equal to canonical name")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin customer alias transaction: %w", err)
	}
	defer tx.Rollback()

	if err := applyCustomerAliasTx(ctx, tx, trimmedAlias, trimmedCanonical, trimmedArea); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit customer alias transaction: %w", err)
	}
	return nil
}

// ImportCustomerAliasesJSON validates and imports a customer aliases JSON document using merge or replace mode.
func (s *Storage) ImportCustomerAliasesJSON(ctx context.Context, data []byte, mode string) (ImportCustomerAliasesResult, error) {
	var res ImportCustomerAliasesResult
	normMode := strings.ToLower(strings.TrimSpace(mode))
	if AliasImportMode(normMode) != AliasMerge && AliasImportMode(normMode) != AliasReplace {
		return res, &ValidationError{Message: fmt.Sprintf("invalid import mode %q: must be merge or replace", mode)}
	}

	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return res, &ValidationError{Message: "payload cannot be empty"}
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	var rawDoc struct {
		Version *int `json:"version"`
		Aliases *[]struct {
			Alias     *string `json:"alias"`
			Canonical *string `json:"canonical"`
			Area      *string `json:"area"`
		} `json:"aliases"`
		Locations *[]struct {
			Customer       *string  `json:"customer"`
			Latitude       *float64 `json:"latitude"`
			Longitude      *float64 `json:"longitude"`
			Address        *string  `json:"address"`
			RecipientName  *string  `json:"recipient_name"`
			RecipientPhone *string  `json:"recipient_phone"`
		} `json:"locations"`
	}

	if err := dec.Decode(&rawDoc); err != nil {
		return res, &ValidationError{Message: fmt.Sprintf("malformed json: %v", err)}
	}

	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return res, &ValidationError{Message: "unexpected trailing content after json document"}
	}

	if rawDoc.Version == nil {
		return res, &ValidationError{Message: "missing required field 'version'"}
	}
	if *rawDoc.Version != 1 {
		return res, &ValidationError{Message: fmt.Sprintf("unsupported version %d: expected version 1", *rawDoc.Version)}
	}
	if rawDoc.Aliases == nil {
		return res, &ValidationError{Message: "missing required field 'aliases'"}
	}

	type validatedAlias struct {
		alias     string
		canonical string
		area      string
	}
	validatedList := make([]validatedAlias, 0, len(*rawDoc.Aliases))

	for idx, entry := range *rawDoc.Aliases {
		if entry.Alias == nil || strings.TrimSpace(*entry.Alias) == "" {
			return res, &ValidationError{Message: fmt.Sprintf("record %d: alias cannot be empty", idx+1)}
		}
		if entry.Canonical == nil || strings.TrimSpace(*entry.Canonical) == "" {
			return res, &ValidationError{Message: fmt.Sprintf("record %d: canonical cannot be empty", idx+1)}
		}
		trimmedAlias := strings.TrimSpace(*entry.Alias)
		trimmedCanonical := strings.TrimSpace(*entry.Canonical)
		if trimmedAlias == trimmedCanonical {
			return res, &ValidationError{Message: fmt.Sprintf("record %d: alias %q cannot be equal to canonical name", idx+1, trimmedAlias)}
		}
		trimmedArea := ""
		if entry.Area != nil {
			trimmedArea = strings.TrimSpace(*entry.Area)
			if norm := normalizer.NormalizeArea(trimmedArea); norm != "" {
				trimmedArea = norm
			}
		}
		validatedList = append(validatedList, validatedAlias{
			alias:     trimmedAlias,
			canonical: trimmedCanonical,
			area:      trimmedArea,
		})
	}

	var validatedLocations []CustomerLocation
	if rawDoc.Locations != nil {
		locDedup := make(map[string]CustomerLocation)
		var locOrder []string
		for idx, entry := range *rawDoc.Locations {
			if entry.Customer == nil || strings.TrimSpace(*entry.Customer) == "" {
				return res, &ValidationError{Message: fmt.Sprintf("location %d: customer cannot be empty", idx+1)}
			}
			if (entry.Latitude == nil) != (entry.Longitude == nil) {
				return res, &ValidationError{Message: fmt.Sprintf("location %d: latitude and longitude must both be provided or both be omitted", idx+1)}
			}
			var latPtr, lngPtr *float64
			if entry.Latitude != nil && entry.Longitude != nil {
				if err := validateCoordinates(*entry.Latitude, *entry.Longitude); err != nil {
					return res, &ValidationError{Message: fmt.Sprintf("location %d: %s", idx+1, err.Error())}
				}
				vLat := *entry.Latitude
				vLng := *entry.Longitude
				latPtr = &vLat
				lngPtr = &vLng
			}
			var addr, recName, recPhone string
			if entry.Address != nil {
				addr = strings.TrimSpace(*entry.Address)
			}
			if entry.RecipientName != nil {
				recName = strings.TrimSpace(*entry.RecipientName)
			}
			if entry.RecipientPhone != nil {
				recPhone = strings.TrimSpace(*entry.RecipientPhone)
			}
			if latPtr == nil && addr == "" && recName == "" && recPhone == "" {
				return res, &ValidationError{Message: fmt.Sprintf("location %d: latitude and longitude or contact details are required", idx+1)}
			}
			trimmedCustomer := strings.TrimSpace(*entry.Customer)
			key := strings.ToLower(trimmedCustomer)
			if _, exists := locDedup[key]; !exists {
				locOrder = append(locOrder, key)
			}
			locDedup[key] = CustomerLocation{
				Customer:       trimmedCustomer,
				Latitude:       latPtr,
				Longitude:      lngPtr,
				Address:        addr,
				RecipientName:  recName,
				RecipientPhone: recPhone,
			}
		}
		validatedLocations = make([]CustomerLocation, 0, len(locOrder))
		for _, key := range locOrder {
			validatedLocations = append(validatedLocations, locDedup[key])
		}
	}

	// Dedup case-insensitively, last-wins, preserving insertion order
	deduped := make(map[string]validatedAlias)
	var order []string
	for _, item := range validatedList {
		key := strings.ToLower(item.alias)
		if _, exists := deduped[key]; !exists {
			order = append(order, key)
		}
		deduped[key] = item
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return res, fmt.Errorf("failed to begin customer alias import transaction: %w", err)
	}
	defer tx.Rollback()

	if AliasImportMode(normMode) == AliasReplace {
		if _, err := tx.ExecContext(ctx, "DELETE FROM customer_aliases"); err != nil {
			return res, fmt.Errorf("failed to clear customer aliases for replace import: %w", err)
		}
		if rawDoc.Locations != nil {
			if _, err := tx.ExecContext(ctx, "DELETE FROM customer_locations"); err != nil {
				return res, fmt.Errorf("failed to clear customer locations for replace import: %w", err)
			}
		}
	}

	for _, key := range order {
		item := deduped[key]
		if err := applyCustomerAliasTx(ctx, tx, item.alias, item.canonical, item.area); err != nil {
			return res, err
		}
		res.Imported++
	}

	for _, loc := range validatedLocations {
		var latArg, lngArg any
		if loc.Latitude != nil && loc.Longitude != nil {
			latArg = *loc.Latitude
			lngArg = *loc.Longitude
		}
		locQuery := `
			INSERT INTO customer_locations (customer, latitude, longitude, address, recipient_name, recipient_phone, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, datetime('now'))
			ON CONFLICT(customer) DO UPDATE SET
				customer = excluded.customer,
				latitude = excluded.latitude,
				longitude = excluded.longitude,
				address = excluded.address,
				recipient_name = excluded.recipient_name,
				recipient_phone = excluded.recipient_phone,
				updated_at = datetime('now')
		`
		if _, err := tx.ExecContext(ctx, locQuery, loc.Customer, latArg, lngArg, loc.Address, loc.RecipientName, loc.RecipientPhone); err != nil {
			return res, fmt.Errorf("failed to import customer location: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return res, fmt.Errorf("failed to commit customer alias import transaction: %w", err)
	}

	return res, nil
}

// DeleteCustomerAlias deletes a customer alias mapping case-insensitively.
func (s *Storage) DeleteCustomerAlias(ctx context.Context, alias string) error {
	trimmedAlias := strings.TrimSpace(alias)
	if trimmedAlias == "" {
		return fmt.Errorf("alias cannot be empty")
	}

	query := `DELETE FROM customer_aliases WHERE alias = ? COLLATE NOCASE`
	if _, err := s.db.ExecContext(ctx, query, trimmedAlias); err != nil {
		return fmt.Errorf("failed to delete customer alias: %w", err)
	}
	return nil
}

// customerMatchPatterns returns the search pattern for the query plus all related
// canonical and alias patterns where alias or canonical matches the query.
func (s *Storage) customerMatchPatterns(ctx context.Context, query string) ([]string, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil, nil
	}

	pattern := "%" + trimmed + "%"
	seen := make(map[string]struct{})
	var patterns []string

	addPattern := func(p string) {
		pLower := strings.ToLower(p)
		if _, ok := seen[pLower]; !ok {
			seen[pLower] = struct{}{}
			patterns = append(patterns, p)
		}
	}

	addPattern(pattern)

	rows, err := s.db.QueryContext(ctx, `
		SELECT alias, canonical FROM customer_aliases
		WHERE alias LIKE ? OR canonical LIKE ?
	`, pattern, pattern)
	if err != nil {
		return patterns, nil // fallback to base pattern if query fails
	}
	defer rows.Close()

	for rows.Next() {
		var a, c string
		if err := rows.Scan(&a, &c); err == nil {
			if c != "" {
				addPattern("%" + c + "%")
			}
			if a != "" {
				addPattern("%" + a + "%")
			}
		}
	}

	return patterns, nil
}

func normalizedSortDirection(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), string(SortAscending)) {
		return "ASC"
	}
	return "DESC"
}

const (
	orderStatusRankSubquery = `COALESCE((
		SELECT CASE UPPER(TRIM(status_order))
			WHEN 'BELUM SELESAI' THEN 0
			WHEN 'PROSES' THEN 1
			WHEN 'PENDING' THEN 2
			ELSE 3
		END
		FROM items
		WHERE items.order_id = orders.id
		ORDER BY
			CASE UPPER(TRIM(status_order))
				WHEN 'BELUM SELESAI' THEN 0
				WHEN 'PROSES' THEN 1
				WHEN 'PENDING' THEN 2
				ELSE 3
			END ASC,
			LOWER(status_order) ASC
		LIMIT 1
	), 4)`

	orderStatusNameSubquery = `COALESCE((
		SELECT LOWER(status_order)
		FROM items
		WHERE items.order_id = orders.id
		ORDER BY
			CASE UPPER(TRIM(status_order))
				WHEN 'BELUM SELESAI' THEN 0
				WHEN 'PROSES' THEN 1
				WHEN 'PENDING' THEN 2
				ELSE 3
			END ASC,
			LOWER(status_order) ASC
		LIMIT 1
	), '')`

	itemStatusRankExpr = `(CASE UPPER(TRIM(status_order))
		WHEN 'BELUM SELESAI' THEN 0
		WHEN 'PROSES' THEN 1
		WHEN 'PENDING' THEN 2
		ELSE 3
	END)`
)

func orderSortSQL(sortField, direction string) string {
	dir := normalizedSortDirection(direction)
	cleanField := strings.ToLower(strings.TrimSpace(sortField))
	switch cleanField {
	case "", string(SortDate), string(SortTanggal):
		return fmt.Sprintf("tanggal %s, %s ASC, %s ASC, orders.id ASC", dir, orderStatusRankSubquery, orderStatusNameSubquery)
	case string(SortStatus):
		return fmt.Sprintf("%s %s, %s %s, tanggal DESC, orders.id ASC", orderStatusRankSubquery, dir, orderStatusNameSubquery, dir)
	case string(SortID):
		return fmt.Sprintf("orders.id %s, tanggal DESC", dir)
	case string(SortOrderNumber), string(SortEcatalogNumber):
		return fmt.Sprintf("COALESCE(NULLIF(order_number, ''), ecatalog_number, '') COLLATE NOCASE %s, tanggal DESC, orders.id ASC", dir)
	case string(SortCustomer):
		return fmt.Sprintf("customer COLLATE NOCASE %s, tanggal DESC, orders.id ASC", dir)
	case string(SortArea):
		return fmt.Sprintf("area COLLATE NOCASE %s, tanggal DESC, orders.id ASC", dir)
	case string(SortItems), string(SortTotalItems):
		return fmt.Sprintf("CAST(COALESCE(total_items, (SELECT COUNT(*) FROM items WHERE items.order_id = orders.id)) AS INTEGER) %s, tanggal DESC, orders.id ASC", dir)
	default:
		return fmt.Sprintf("tanggal DESC, %s ASC, %s ASC, orders.id ASC", orderStatusRankSubquery, orderStatusNameSubquery)
	}
}

func itemSortSQL(sortField, direction string) string {
	dir := normalizedSortDirection(direction)
	cleanField := strings.ToLower(strings.TrimSpace(sortField))
	switch cleanField {
	case "", string(SortDate), string(SortTanggal):
		return fmt.Sprintf("tanggal %s, %s ASC, LOWER(status_order) ASC, id ASC", dir, itemStatusRankExpr)
	case string(SortStatus), string(SortStatusOrder):
		return fmt.Sprintf("%s %s, LOWER(status_order) %s, tanggal DESC, id ASC", itemStatusRankExpr, dir, dir)
	case string(SortRowIndex):
		return fmt.Sprintf("row_index %s, tanggal DESC, id ASC", dir)
	case string(SortOrderNumber), string(SortEcatalogNumber):
		return fmt.Sprintf("COALESCE(NULLIF(order_number, ''), ecatalog_number, '') COLLATE NOCASE %s, tanggal DESC, id ASC", dir)
	case string(SortCustomer):
		return fmt.Sprintf("customer COLLATE NOCASE %s, tanggal DESC, id ASC", dir)
	case string(SortArea):
		return fmt.Sprintf("area COLLATE NOCASE %s, tanggal DESC, id ASC", dir)
	case string(SortNamaBarang):
		return fmt.Sprintf("nama_barang COLLATE NOCASE %s, tanggal DESC, id ASC", dir)
	case string(SortJumlah):
		return fmt.Sprintf("CAST(jumlah AS REAL) %s, tanggal DESC, id ASC", dir)
	case string(SortStatusBarang):
		return fmt.Sprintf("status_barang COLLATE NOCASE %s, tanggal DESC, id ASC", dir)
	case string(SortTanggalPengiriman):
		return fmt.Sprintf("tanggal_pengiriman COLLATE NOCASE %s, tanggal DESC, id ASC", dir)
	case string(SortCatatan), string(SortNotes):
		return fmt.Sprintf("catatan COLLATE NOCASE %s, tanggal DESC, id ASC", dir)
	default:
		return fmt.Sprintf("tanggal DESC, %s ASC, LOWER(status_order) ASC, id ASC", itemStatusRankExpr)
	}
}
func deliverySortSQL(sortField, direction string) string {
	dir := normalizedSortDirection(direction)
	dateExpr := `CASE
		WHEN d.delivery_date GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]*'
		THEN substr(d.delivery_date, 1, 10)
		WHEN d.delivery_date GLOB '[0-9][0-9]/[0-9][0-9]/[0-9][0-9][0-9][0-9]'
		THEN substr(d.delivery_date, 7, 4) || '-' || substr(d.delivery_date, 4, 2) || '-' || substr(d.delivery_date, 1, 2)
		WHEN d.delivery_date GLOB '[0-9]/[0-9][0-9]/[0-9][0-9][0-9][0-9]'
		THEN substr(d.delivery_date, 6, 4) || '-' || substr(d.delivery_date, 3, 2) || '-0' || substr(d.delivery_date, 1, 1)
		WHEN d.delivery_date GLOB '[0-9][0-9]/[0-9]/[0-9][0-9][0-9][0-9]'
		THEN substr(d.delivery_date, 6, 4) || '-0' || substr(d.delivery_date, 4, 1) || '-' || substr(d.delivery_date, 1, 2)
		WHEN d.delivery_date GLOB '[0-9]/[1-9]/[0-9][0-9][0-9][0-9]'
		THEN substr(d.delivery_date, 5, 4) || '-0' || substr(d.delivery_date, 3, 1) || '-0' || substr(d.delivery_date, 1, 1)
		ELSE ''
	END`
	validOrder := fmt.Sprintf("CASE WHEN (%s) = '' THEN 1 ELSE 0 END ASC", dateExpr)
	cleanField := strings.ToLower(strings.TrimSpace(sortField))
	switch cleanField {
	case string(SortCustomer):
		return fmt.Sprintf("i.customer COLLATE NOCASE %s, %s, %s DESC, d.id DESC", dir, validOrder, dateExpr)
	case string(SortStatus), string(SortStatusOrder):
		return fmt.Sprintf("i.status_order COLLATE NOCASE %s, %s, %s DESC, d.id DESC", dir, validOrder, dateExpr)
	default:
		return fmt.Sprintf("%s, %s %s, d.id %s", validOrder, dateExpr, dir, dir)
	}
}

// GetOrders retrieves orders matching the filter criteria with pagination support.
// Returns matched orders slice, total count before pagination, and any error.
func (s *Storage) GetOrders(ctx context.Context, filter OrderFilter) ([]model.Order, int, error) {
	var conditions []string
	var args []any

	if filter.Customer != "" {
		patterns, err := s.customerMatchPatterns(ctx, filter.Customer)
		if err != nil {
			return nil, 0, err
		}
		custConds := make([]string, len(patterns))
		for i, p := range patterns {
			custConds[i] = "customer LIKE ?"
			args = append(args, p)
		}
		conditions = append(conditions, "("+strings.Join(custConds, " OR ")+")")
	}

	date := filter.Date
	if date == "" {
		date = filter.Tanggal
	}
	if date != "" {
		rawDate := strings.TrimSpace(date)
		parsed := normalizer.ParseDate(rawDate)
		if !parsed.IsZero() {
			conditions = append(conditions, "tanggal = ?")
			args = append(args, parsed.Format("2006-01-02"))
		} else {
			conditions = append(conditions, "1 = 0")
		}
	}
	if filter.DateFrom != "" {
		conditions = append(conditions, "tanggal >= ?")
		args = append(args, filter.DateFrom)
	}
	if filter.DateTo != "" {
		conditions = append(conditions, "tanggal <= ?")
		args = append(args, filter.DateTo)
	}

	if filter.Area != "" {
		trimmedArea := strings.TrimSpace(filter.Area)
		if norm := normalizer.NormalizeArea(trimmedArea); norm != "" {
			trimmedArea = norm
		}
		if trimmedArea != "" && trimmedArea != "-" {
			conditions = append(conditions, "LOWER(area) LIKE ?")
			args = append(args, "%"+strings.ToLower(trimmedArea)+"%")
		}
	}

	orderNum := filter.OrderNumber
	if orderNum == "" {
		orderNum = filter.EcatalogNumber
	}
	if orderNum != "" {
		conditions = append(conditions, "order_number = ?")
		args = append(args, orderNum)
	}
	if filter.Status != "" {
		trimmedStatus := strings.TrimSpace(filter.Status)
		if strings.EqualFold(trimmedStatus, "BATAL") {
			conditions = append(conditions, "(id IN (SELECT DISTINCT order_id FROM items WHERE UPPER(TRIM(COALESCE(status_order, ''))) IN ('BATAL', 'CANCEL')) AND id NOT IN (SELECT DISTINCT order_id FROM items WHERE UPPER(TRIM(COALESCE(status_order, ''))) NOT IN ('BATAL', 'CANCEL')))")
		} else {
			conditions = append(conditions, "id IN (SELECT DISTINCT order_id FROM items WHERE UPPER(TRIM(status_order)) = UPPER(TRIM(?)))")
			args = append(args, filter.Status)
		}
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = " WHERE " + strings.Join(conditions, " AND ")
	}

	countQuery := "SELECT COUNT(*) FROM orders" + whereClause
	var total int
	if err := s.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count orders: %w", err)
	}
	if total == 0 {
		return []model.Order{}, 0, nil
	}

	selectQuery := "SELECT id, order_number, ecatalog_number, tanggal, customer, area FROM orders" + whereClause + " ORDER BY " + orderSortSQL(filter.Sort, filter.Order)
	queryArgs := append([]any{}, args...)
	if filter.Limit > 0 {
		selectQuery += " LIMIT ?"
		queryArgs = append(queryArgs, filter.Limit)
		if filter.Offset > 0 {
			selectQuery += " OFFSET ?"
			queryArgs = append(queryArgs, filter.Offset)
		}
	} else if filter.Offset > 0 {
		selectQuery += " LIMIT -1 OFFSET ?"
		queryArgs = append(queryArgs, filter.Offset)
	}

	rows, err := s.db.QueryContext(ctx, selectQuery, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query orders: %w", err)
	}
	defer rows.Close()

	var orders []model.Order
	var orderIDs []string
	for rows.Next() {
		var ord model.Order
		var orderNumber, ecatalogNumber sql.NullString
		var tanggalVal any
		if err := rows.Scan(&ord.ID, &orderNumber, &ecatalogNumber, &tanggalVal, &ord.Customer, &ord.Area); err != nil {
			return nil, 0, fmt.Errorf("failed to scan order row: %w", err)
		}
		ord.OrderNumber = orderNumber.String
		ord.EcatalogNumber = ecatalogNumber.String
		ord.Tanggal = parseStoredDate(tanggalVal)
		ord.Items = []model.OrderItem{}
		orders = append(orders, ord)
		orderIDs = append(orderIDs, ord.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("error reading order rows: %w", err)
	}

	// Fetch items for the retrieved orders
	if len(orderIDs) > 0 {
		placeholders := make([]string, len(orderIDs))
		idArgs := make([]any, len(orderIDs))
		for i, id := range orderIDs {
			placeholders[i] = "?"
			idArgs[i] = id
		}
		itemQuery := fmt.Sprintf(`
			SELECT order_id, row_index, order_number, ecatalog_number, nama_barang, jumlah, satuan, tanggal_pengiriman,
			       lead_time_pengiriman, jumlah_terkirim, belum_terkirim, status_order,
			       status_barang, keterangan, catatan, area
			FROM items
			WHERE order_id IN (%s)
			ORDER BY id
		`, strings.Join(placeholders, ","))

		itemRows, err := s.db.QueryContext(ctx, itemQuery, idArgs...)
		if err == nil {
			defer itemRows.Close()
			orderItemMap := make(map[string][]model.OrderItem)
			for itemRows.Next() {
				var orderID string
				var oi model.OrderItem
				var itemOrderNum, itemEcatNum, itemArea sql.NullString
				if err := itemRows.Scan(
					&orderID, &oi.RowIndex, &itemOrderNum, &itemEcatNum, &oi.NamaBarang, &oi.Jumlah, &oi.Satuan,
					&oi.TanggalPengiriman, &oi.LeadTimePengiriman, &oi.JumlahTerkirim,
					&oi.BelumTerkirim, &oi.StatusOrder, &oi.StatusBarang,
					&oi.Keterangan, &oi.Catatan, &itemArea,
				); err == nil {
					oi.OrderNumber = itemOrderNum.String
					oi.EcatalogNumber = itemEcatNum.String
					oi.Area = itemArea.String
					orderItemMap[orderID] = append(orderItemMap[orderID], oi)
				}
			}
			for i := range orders {
				if its, ok := orderItemMap[orders[i].ID]; ok {
					for j := range its {
						if its[j].Area == "" && orders[i].Area != "" {
							its[j].Area = orders[i].Area
						}
					}
					orders[i].Items = its
				}
			}
		}
	}

	return orders, total, nil
}

// GetOrderByID retrieves an order and its associated line items by order ID.
func (s *Storage) GetOrderByID(ctx context.Context, id string) (*model.Order, error) {
	var ord model.Order
	var orderNumber, ecatalogNumber sql.NullString
	var tanggalVal any
	err := s.db.QueryRowContext(ctx, `
		SELECT id, order_number, ecatalog_number, tanggal, customer, area
		FROM orders
		WHERE id = ?
	`, id).Scan(&ord.ID, &orderNumber, &ecatalogNumber, &tanggalVal, &ord.Customer, &ord.Area)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("order %q not found: %w: %w", id, ErrNotFound, err)
		}
		return nil, fmt.Errorf("failed to query order %q: %w", id, err)
	}
	ord.OrderNumber = orderNumber.String
	ord.EcatalogNumber = ecatalogNumber.String
	ord.Tanggal = parseStoredDate(tanggalVal)

	rows, err := s.db.QueryContext(ctx, `
		SELECT row_index, order_number, ecatalog_number, nama_barang, jumlah, satuan, tanggal_pengiriman,
		       lead_time_pengiriman, jumlah_terkirim, belum_terkirim, status_order,
		       status_barang, keterangan, catatan, area
		FROM items
		WHERE order_id = ?
		ORDER BY id
	`, id)
	if err != nil {
		return nil, fmt.Errorf("failed to query items for order %q: %w", id, err)
	}
	defer rows.Close()

	ord.Items = []model.OrderItem{}
	for rows.Next() {
		var it model.OrderItem
		var itemOrderNum, itemEcatNum, itemArea sql.NullString
		if err := rows.Scan(
			&it.RowIndex, &itemOrderNum, &itemEcatNum, &it.NamaBarang, &it.Jumlah, &it.Satuan,
			&it.TanggalPengiriman, &it.LeadTimePengiriman, &it.JumlahTerkirim,
			&it.BelumTerkirim, &it.StatusOrder, &it.StatusBarang,
			&it.Keterangan, &it.Catatan, &itemArea,
		); err != nil {
			return nil, fmt.Errorf("failed to scan item for order %q: %w", id, err)
		}
		it.OrderNumber = itemOrderNum.String
		it.EcatalogNumber = itemEcatNum.String
		it.Area = itemArea.String
		if it.Area == "" && ord.Area != "" {
			it.Area = ord.Area
		}
		ord.Items = append(ord.Items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error reading items for order %q: %w", id, err)
	}

	return &ord, nil
}

// GetItems retrieves normalized items matching the filter criteria with pagination support.
// Returns matched items slice, total count before pagination, and any error.
func (s *Storage) GetItems(ctx context.Context, filter ItemFilter) ([]model.NormalizedItem, int, error) {
	var conditions []string
	var args []any

	if filter.Customer != "" {
		patterns, err := s.customerMatchPatterns(ctx, filter.Customer)
		if err != nil {
			return nil, 0, err
		}
		custConds := make([]string, len(patterns))
		for i, p := range patterns {
			custConds[i] = "customer LIKE ?"
			args = append(args, p)
		}
		conditions = append(conditions, "("+strings.Join(custConds, " OR ")+")")
	}
	if filter.NamaBarang != "" {
		conditions = append(conditions, "nama_barang LIKE ?")
		args = append(args, "%"+filter.NamaBarang+"%")
	}
	if filter.StatusOrder != "" {
		conditions = append(conditions, "UPPER(TRIM(status_order)) = UPPER(TRIM(?))")
		args = append(args, filter.StatusOrder)
	}
	if filter.StatusBarangOther || strings.EqualFold(filter.StatusBarang, "other") {
		conditions = append(conditions, "TRIM(COALESCE(status_barang, '')) != '' AND UPPER(TRIM(status_barang)) NOT IN ('PROSES ORDER', 'STOK GUDANG', 'STOK KOSONG', 'DELIVERY VENDOR', 'DONE')")
	} else if filter.StatusBarang != "" && !strings.EqualFold(filter.StatusBarang, "all") {
		conditions = append(conditions, "UPPER(TRIM(status_barang)) = UPPER(TRIM(?))")
		args = append(args, strings.TrimSpace(filter.StatusBarang))
	}
	if filter.ReadyToDispatch {
		conditions = append(conditions, "UPPER(TRIM(COALESCE(status_barang, ''))) = 'STOK GUDANG'")
		conditions = append(conditions, "UPPER(TRIM(COALESCE(status_order, ''))) NOT IN ('SELESAI', 'COMPLETED', 'BATAL', 'CANCEL', 'PENDING')")
		conditions = append(conditions, "(CASE WHEN TRIM(COALESCE(belum_terkirim, '')) != '' THEN CAST(belum_terkirim AS REAL) > 0 ELSE (CAST(COALESCE(jumlah, '0') AS REAL) - CAST(COALESCE(jumlah_terkirim, '0') AS REAL)) > 0 END)")
	}

	date := filter.Date
	if date == "" {
		date = filter.Tanggal
	}
	if date != "" {
		rawDate := strings.TrimSpace(date)
		parsed := normalizer.ParseDate(rawDate)
		if !parsed.IsZero() {
			conditions = append(conditions, "tanggal = ?")
			args = append(args, parsed.Format("2006-01-02"))
		} else {
			conditions = append(conditions, "1 = 0")
		}
	}

	orderNum := filter.OrderNumber
	if orderNum == "" {
		orderNum = filter.EcatalogNumber
	}
	if orderNum != "" {
		conditions = append(conditions, "order_number = ?")
		args = append(args, orderNum)
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = " WHERE " + strings.Join(conditions, " AND ")
	}

	countQuery := "SELECT COUNT(*) FROM items" + whereClause
	var total int
	if err := s.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count items: %w", err)
	}
	if total == 0 {
		return []model.NormalizedItem{}, 0, nil
	}

	selectQuery := `
		SELECT row_index, COALESCE(order_id, ''), order_number, ecatalog_number, tanggal, customer, area, nama_barang, jumlah, satuan,
		       tanggal_pengiriman, lead_time_pengiriman, jumlah_terkirim, belum_terkirim,
		       status_order, status_barang, keterangan, catatan
		FROM items
	` + whereClause + " ORDER BY " + itemSortSQL(filter.Sort, filter.Order)

	queryArgs := append([]any{}, args...)
	if filter.Limit > 0 {
		selectQuery += " LIMIT ?"
		queryArgs = append(queryArgs, filter.Limit)
		if filter.Offset > 0 {
			selectQuery += " OFFSET ?"
			queryArgs = append(queryArgs, filter.Offset)
		}
	} else if filter.Offset > 0 {
		selectQuery += " LIMIT -1 OFFSET ?"
		queryArgs = append(queryArgs, filter.Offset)
	}

	rows, err := s.db.QueryContext(ctx, selectQuery, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query items: %w", err)
	}
	defer rows.Close()

	var items []model.NormalizedItem
	for rows.Next() {
		var it model.NormalizedItem
		var itemOrderNum, itemEcatNum sql.NullString
		var tanggalVal any
		if err := rows.Scan(
			&it.RowIndex, &it.OrderID, &itemOrderNum, &itemEcatNum, &tanggalVal, &it.Customer, &it.Area, &it.NamaBarang,
			&it.Jumlah, &it.Satuan, &it.TanggalPengiriman, &it.LeadTimePengiriman,
			&it.JumlahTerkirim, &it.BelumTerkirim, &it.StatusOrder, &it.StatusBarang,
			&it.Keterangan, &it.Catatan,
		); err != nil {
			return nil, 0, fmt.Errorf("failed to scan item row: %w", err)
		}
		it.OrderNumber = itemOrderNum.String
		it.EcatalogNumber = itemEcatNum.String
		it.Tanggal = parseStoredDate(tanggalVal)
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("error reading item rows: %w", err)
	}

	return items, total, nil
}

// GetDeliveries retrieves delivery shipment rows joined with their source item matching filters with pagination.
func (s *Storage) GetDeliveries(ctx context.Context, filter DeliveryFilter) ([]DeliveryItem, int, error) {
	var conditions []string
	var args []any

	if filter.Customer != "" {
		patterns, err := s.customerMatchPatterns(ctx, filter.Customer)
		if err != nil {
			return nil, 0, err
		}
		custConds := make([]string, len(patterns))
		for i, p := range patterns {
			custConds[i] = "i.customer LIKE ?"
			args = append(args, p)
		}
		conditions = append(conditions, "("+strings.Join(custConds, " OR ")+")")
	}
	if filter.NamaBarang != "" {
		conditions = append(conditions, "i.nama_barang LIKE ?")
		args = append(args, "%"+filter.NamaBarang+"%")
	}
	if filter.StatusOrder != "" {
		conditions = append(conditions, "i.status_order LIKE ?")
		args = append(args, "%"+filter.StatusOrder+"%")
	}

	date := filter.Date
	if date == "" {
		date = filter.Tanggal
	}
	if date != "" {
		dateConds := []string{"d.delivery_date LIKE ?", "i.tanggal LIKE ?"}
		args = append(args, "%"+date+"%", "%"+date+"%")
		if parsed := model.ParseDate(date); !parsed.IsZero() {
			isoDate := parsed.Format("2006-01-02")
			if isoDate != date {
				dateConds = append(dateConds, "d.delivery_date LIKE ?", "i.tanggal LIKE ?")
				args = append(args, "%"+isoDate+"%", "%"+isoDate+"%")
			}
		}
		conditions = append(conditions, "("+strings.Join(dateConds, " OR ")+")")
	}

	orderNum := filter.OrderNumber
	if orderNum == "" {
		orderNum = filter.EcatalogNumber
	}
	if orderNum != "" {
		conditions = append(conditions, "i.order_number = ?")
		args = append(args, orderNum)
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = " WHERE " + strings.Join(conditions, " AND ")
	}

	countQuery := "SELECT COUNT(*) FROM deliveries d JOIN items i ON d.item_id = i.id" + whereClause
	var total int
	if err := s.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count deliveries: %w", err)
	}
	if total == 0 {
		return []DeliveryItem{}, 0, nil
	}

	selectQuery := `
		SELECT d.delivery_date, d.shipped_quantity, d.shipment_index,
		       (SELECT COUNT(*) FROM deliveries d2 WHERE d2.item_id = i.id) as shipment_count,
		       COALESCE(i.row_index, 0), COALESCE(i.order_id, ''), COALESCE(i.order_number, ''), COALESCE(i.ecatalog_number, ''),
		       COALESCE(i.tanggal, ''), COALESCE(i.customer, ''), COALESCE(i.area, ''),
		       COALESCE(i.nama_barang, ''), COALESCE(i.jumlah, ''), COALESCE(i.satuan, ''),
		       COALESCE(i.tanggal_pengiriman, ''), COALESCE(i.lead_time_pengiriman, ''),
		       COALESCE(i.jumlah_terkirim, ''), COALESCE(i.belum_terkirim, ''),
		       COALESCE(i.status_order, ''), COALESCE(i.status_barang, ''),
		       COALESCE(i.keterangan, ''), COALESCE(i.catatan, '')
		FROM deliveries d
		JOIN items i ON d.item_id = i.id
	` + whereClause + " ORDER BY " + deliverySortSQL(filter.Sort, filter.Order)

	queryArgs := append([]any{}, args...)
	if filter.Limit > 0 {
		selectQuery += " LIMIT ?"
		queryArgs = append(queryArgs, filter.Limit)
		if filter.Offset > 0 {
			selectQuery += " OFFSET ?"
			queryArgs = append(queryArgs, filter.Offset)
		}
	} else if filter.Offset > 0 {
		selectQuery += " LIMIT -1 OFFSET ?"
		queryArgs = append(queryArgs, filter.Offset)
	}

	rows, err := s.db.QueryContext(ctx, selectQuery, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query deliveries: %w", err)
	}
	defer rows.Close()

	var deliveries []DeliveryItem
	for rows.Next() {
		var di DeliveryItem
		var ordID string
		var tanggalVal any
		if err := rows.Scan(
			&di.DeliveryDate, &di.ShippedQuantity, &di.ShipmentIndex, &di.ShipmentCount,
			&di.Item.RowIndex, &ordID, &di.Item.OrderNumber, &di.Item.EcatalogNumber, &tanggalVal, &di.Item.Customer, &di.Item.Area,
			&di.Item.NamaBarang, &di.Item.Jumlah, &di.Item.Satuan, &di.Item.TanggalPengiriman,
			&di.Item.LeadTimePengiriman, &di.Item.JumlahTerkirim, &di.Item.BelumTerkirim,
			&di.Item.StatusOrder, &di.Item.StatusBarang, &di.Item.Keterangan, &di.Item.Catatan,
		); err != nil {
			return nil, 0, fmt.Errorf("failed to scan delivery row: %w", err)
		}
		di.Item.Tanggal = parseStoredDate(tanggalVal)
		di.Item.OrderID = ordID
		if t := model.ParseDate(di.DeliveryDate); !t.IsZero() {
			di.DeliveryDate = t.Format("2006-01-02")
		}
		deliveries = append(deliveries, di)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("error reading delivery rows: %w", err)
	}

	return deliveries, total, nil
}

// GetDeliveryStats returns aggregated shipment KPI metrics across all deliveries.
func (s *Storage) GetDeliveryStats(ctx context.Context) (*DeliveryStats, error) {
	stats := &DeliveryStats{}
	err := s.db.QueryRowContext(ctx, `
		SELECT
			COUNT(d.id),
			COALESCE(SUM(CASE WHEN UPPER(TRIM(i.status_order)) IN ('SELESAI', 'COMPLETED')
				AND (TRIM(i.belum_terkirim) = '0' OR TRIM(i.belum_terkirim) = '')
				THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN UPPER(TRIM(i.status_order)) NOT IN ('SELESAI', 'COMPLETED')
				OR (TRIM(i.belum_terkirim) != '0' AND TRIM(i.belum_terkirim) != '')
				THEN 1 ELSE 0 END), 0),
			COALESCE(AVG(CASE
				WHEN TRIM(i.lead_time_pengiriman) != '' AND CAST(i.lead_time_pengiriman AS REAL) >= 0
				THEN CAST(i.lead_time_pengiriman AS REAL)
			END), 0)
		FROM deliveries d
		JOIN items i ON d.item_id = i.id
	`).Scan(&stats.TotalScheduled, &stats.Completed, &stats.Pending, &stats.AvgLeadTime)
	if err != nil {
		return nil, fmt.Errorf("failed to get delivery stats: %w", err)
	}
	return stats, nil
}

func (s *Storage) GetDashboardSummary(ctx context.Context, from, to string) (*DashboardSummary, error) {
	summary := &DashboardSummary{StatusCounts: make(map[string]int), DailyOrders: []DashboardDailyOrder{}}
	if err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT o.id), COUNT(i.id),
		       COUNT(DISTINCT NULLIF(o.customer, '')), COUNT(DISTINCT NULLIF(o.area, ''))
		FROM orders o LEFT JOIN items i ON i.order_id = o.id
		WHERE o.tanggal >= ? AND o.tanggal <= ?
	`, from, to).Scan(&summary.TotalOrders, &summary.TotalItems, &summary.UniqueCustomers, &summary.UniqueAreas); err != nil {
		return nil, fmt.Errorf("failed to query dashboard summary totals: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.status_order, COUNT(*) FROM orders o JOIN items i ON i.order_id = o.id
		WHERE o.tanggal >= ? AND o.tanggal <= ? AND i.status_order != '' GROUP BY i.status_order
	`, from, to)
	if err != nil {
		return nil, fmt.Errorf("failed to query dashboard item statuses: %w", err)
	}
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to scan dashboard item status: %w", err)
		}
		summary.StatusCounts[status] = count
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("failed to read dashboard item statuses: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("failed to close dashboard item statuses: %w", err)
	}
	dailyRows, err := s.db.QueryContext(ctx, `
		SELECT date(tanggal), COUNT(*) FROM orders WHERE tanggal >= ? AND tanggal <= ?
		GROUP BY date(tanggal) ORDER BY date(tanggal) ASC
	`, from, to)
	if err != nil {
		return nil, fmt.Errorf("failed to query dashboard daily orders: %w", err)
	}
	defer dailyRows.Close()
	for dailyRows.Next() {
		var point DashboardDailyOrder
		if err := dailyRows.Scan(&point.Date, &point.Count); err != nil {
			return nil, fmt.Errorf("failed to scan dashboard daily order: %w", err)
		}
		summary.DailyOrders = append(summary.DailyOrders, point)
	}
	if err := dailyRows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read dashboard daily orders: %w", err)
	}
	return summary, nil
}

// GetDashboardOperations returns high-level operational counts for active backlog orders,
// shelf-ready items, and active delivery runs.
func (s *Storage) GetDashboardOperations(ctx context.Context) (*DashboardOperations, error) {
	ops := &DashboardOperations{}
	query := `
		SELECT
			(SELECT COUNT(DISTINCT id) FROM orders WHERE id IN (
				SELECT DISTINCT order_id FROM items WHERE UPPER(TRIM(COALESCE(status_order, ''))) = 'BELUM SELESAI'
			)),
			(SELECT COUNT(*) FROM items
			 WHERE UPPER(TRIM(COALESCE(status_barang, ''))) = 'STOK GUDANG'
			   AND UPPER(TRIM(COALESCE(status_order, ''))) NOT IN ('SELESAI', 'COMPLETED', 'BATAL', 'CANCEL', 'PENDING')
			   AND (CASE WHEN TRIM(COALESCE(belum_terkirim, '')) != '' THEN CAST(belum_terkirim AS REAL) > 0 ELSE (CAST(COALESCE(jumlah, '0') AS REAL) - CAST(COALESCE(jumlah_terkirim, '0') AS REAL)) > 0 END)
			),
			(SELECT COUNT(*) FROM delivery_runs
			 WHERE UPPER(TRIM(COALESCE(status, ''))) IN ('PLANNED', 'PICKING', 'READY', 'DISPATCHED')
			)
	`
	if err := s.db.QueryRowContext(ctx, query).Scan(
		&ops.ActiveBacklogOrders,
		&ops.ShelfReadyItems,
		&ops.ActiveRuns,
	); err != nil {
		return nil, fmt.Errorf("failed to query dashboard operations: %w", err)
	}
	return ops, nil
}

// GetDashboardPressure computes order-date-filtered area/customer unfinished ranks and average lead time.
func (s *Storage) GetDashboardPressure(ctx context.Context, from, to string) (*DashboardPressure, error) {
	pressure := &DashboardPressure{
		Areas:          []PressureArea{},
		Customers:      []PressureCustomer{},
		CompletedItems: 0,
	}

	// 1. Fetch matched orders within date range
	orderRows, err := s.db.QueryContext(ctx, `
		SELECT id, COALESCE(customer, ''), COALESCE(area, '')
		FROM orders
		WHERE tanggal >= ? AND tanggal <= ?
	`, from, to)
	if err != nil {
		return nil, fmt.Errorf("failed to query matched orders for pressure: %w", err)
	}
	defer orderRows.Close()

	type orderInfo struct {
		customer string
		area     string
	}
	type customerAreaState struct {
		area      string
		ambiguous bool
	}
	ordersMap := make(map[string]orderInfo)
	customerAreas := make(map[string]customerAreaState)
	for orderRows.Next() {
		var id string
		var o orderInfo
		if err := orderRows.Scan(&id, &o.customer, &o.area); err != nil {
			return nil, fmt.Errorf("failed to scan matched order for pressure: %w", err)
		}
		ordersMap[id] = o
		name := strings.TrimSpace(o.customer)
		if name != "" {
			area := normalizer.NormalizeArea(o.area)
			state, exists := customerAreas[name]
			if exists && state.area != area {
				state.ambiguous = true
			}
			if !exists {
				state.area = area
			}
			customerAreas[name] = state
		}
	}
	if err := orderRows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read matched orders for pressure: %w", err)
	}
	orderRows.Close()

	// If no matched orders exist in the date range, return initialized empty pressure
	if len(ordersMap) == 0 {
		return pressure, nil
	}

	// Every item belongs to one order; no delivery join or item deduplication is needed.
	itemRows, err := s.db.QueryContext(ctx, `
		SELECT i.order_id, COALESCE(i.customer, ''), COALESCE(i.area, ''),
		       COALESCE(i.status_order, ''), COALESCE(i.lead_time_pengiriman, '')
		FROM orders o
		JOIN items i ON i.order_id = o.id
		WHERE o.tanggal >= ? AND o.tanggal <= ?
	`, from, to)
	if err != nil {
		return nil, fmt.Errorf("failed to query matched items for pressure: %w", err)
	}
	defer itemRows.Close()

	type areaCounts struct {
		unfinished int
		pending    int
	}
	type customerCounts struct {
		unfinished int
		pending    int
	}

	areaData := make(map[string]*areaCounts)
	customerData := make(map[string]*customerCounts)
	var completedLeadTimeSum float64
	var completedCount int

	for itemRows.Next() {
		var orderID, itemCust, itemArea, statusOrder, leadTimeStr string
		if err := itemRows.Scan(&orderID, &itemCust, &itemArea, &statusOrder, &leadTimeStr); err != nil {
			return nil, fmt.Errorf("failed to scan matched item for pressure: %w", err)
		}

		ord, hasOrd := ordersMap[orderID]

		effArea := normalizer.NormalizeArea(itemArea)
		if effArea == "" && hasOrd {
			effArea = normalizer.NormalizeArea(ord.area)
		}

		effCust := strings.TrimSpace(itemCust)
		if effCust == "" && hasOrd {
			effCust = strings.TrimSpace(ord.customer)
		}

		normStatus := strings.ToUpper(strings.TrimSpace(normalizer.NormalizeStatusOrder(statusOrder)))

		isUnfinished := normStatus == "BELUM SELESAI" || normStatus == "PROSES"
		isPending := normStatus == "PENDING"
		isCompleted := normStatus == "SELESAI" || normStatus == "COMPLETED"

		if effArea != "" {
			ac, ok := areaData[effArea]
			if !ok {
				ac = &areaCounts{}
				areaData[effArea] = ac
			}
			if isUnfinished {
				ac.unfinished++
			} else if isPending {
				ac.pending++
			}
		}

		if effCust != "" {
			cc, ok := customerData[effCust]
			if !ok {
				cc = &customerCounts{}
				customerData[effCust] = cc
			}
			if isUnfinished {
				cc.unfinished++
			} else if isPending {
				cc.pending++
			}
		}

		if isCompleted {
			cleanLT := strings.TrimSpace(leadTimeStr)
			if cleanLT != "" {
				if val, err := strconv.ParseFloat(cleanLT, 64); err == nil {
					if !math.IsNaN(val) && !math.IsInf(val, 0) && val >= 0 {
						completedLeadTimeSum += val
						completedCount++
					}
				}
			}
		}
	}
	if err := itemRows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read matched items for pressure: %w", err)
	}
	itemRows.Close()

	for name, ac := range areaData {
		if ac.unfinished > 0 {
			pressure.Areas = append(pressure.Areas, PressureArea{
				Name:            name,
				UnfinishedItems: ac.unfinished,
				PendingItems:    ac.pending,
			})
		}
	}
	sort.Slice(pressure.Areas, func(i, j int) bool {
		if pressure.Areas[i].UnfinishedItems != pressure.Areas[j].UnfinishedItems {
			return pressure.Areas[i].UnfinishedItems > pressure.Areas[j].UnfinishedItems
		}
		nameI := strings.ToLower(pressure.Areas[i].Name)
		nameJ := strings.ToLower(pressure.Areas[j].Name)
		if nameI != nameJ {
			return nameI < nameJ
		}
		return pressure.Areas[i].Name < pressure.Areas[j].Name
	})

	var rankedCustomers []PressureCustomer
	for name, cc := range customerData {
		if cc.unfinished > 0 {
			state := customerAreas[name]
			resolvedArea := ""
			if !state.ambiguous {
				resolvedArea = state.area
			}

			rankedCustomers = append(rankedCustomers, PressureCustomer{
				Name:            name,
				Area:            resolvedArea,
				UnfinishedItems: cc.unfinished,
				PendingItems:    cc.pending,
			})
		}
	}
	sort.Slice(rankedCustomers, func(i, j int) bool {
		if rankedCustomers[i].UnfinishedItems != rankedCustomers[j].UnfinishedItems {
			return rankedCustomers[i].UnfinishedItems > rankedCustomers[j].UnfinishedItems
		}
		nameI := strings.ToLower(rankedCustomers[i].Name)
		nameJ := strings.ToLower(rankedCustomers[j].Name)
		if nameI != nameJ {
			return nameI < nameJ
		}
		return rankedCustomers[i].Name < rankedCustomers[j].Name
	})

	if len(rankedCustomers) > 5 {
		pressure.Customers = rankedCustomers[:5]
	} else if len(rankedCustomers) > 0 {
		pressure.Customers = rankedCustomers
	}

	pressure.CompletedItems = completedCount
	if completedCount > 0 {
		avg := completedLeadTimeSum / float64(completedCount)
		pressure.AverageLeadTime = &avg
	} else {
		pressure.AverageLeadTime = nil
	}

	return pressure, nil
}

func (s *Storage) GetOrderStatusTrend(ctx context.Context, from, to string) ([]OrderStatusPoint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT snapshot_date, status_counts_json FROM sync_status_snapshots snapshot
		WHERE snapshot_date >= ? AND snapshot_date <= ?
		  AND sync_history_id = (SELECT MAX(latest.sync_history_id) FROM sync_status_snapshots latest
		                       WHERE latest.snapshot_date = snapshot.snapshot_date)
		ORDER BY snapshot_date ASC
	`, from, to)
	if err != nil {
		return nil, fmt.Errorf("failed to query order status trend: %w", err)
	}
	defer rows.Close()
	points := make([]OrderStatusPoint, 0)
	for rows.Next() {
		var point OrderStatusPoint
		var countsJSON string
		if err := rows.Scan(&point.Date, &countsJSON); err != nil {
			return nil, fmt.Errorf("failed to scan order status trend: %w", err)
		}
		if err := json.Unmarshal([]byte(countsJSON), &point.StatusCounts); err != nil {
			return nil, fmt.Errorf("failed to decode order status snapshot for %s: %w", point.Date, err)
		}
		if point.StatusCounts == nil {
			point.StatusCounts = map[string]int{}
		}
		points = append(points, point)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read order status trend: %w", err)
	}
	return points, nil
}

type OrderStatusChangePoint struct {
	Date                string         `json:"date"`
	EnteredStatusCounts map[string]int `json:"entered_status_counts"`
}

func (s *Storage) GetDailyOrderStatusChanges(ctx context.Context, from, to string) ([]OrderStatusChangePoint, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT d.day, o.latest_status, COUNT(o.order_key) FROM daily_order_status_days d LEFT JOIN daily_order_statuses o ON o.day=d.day AND o.present=1 AND (o.baseline_status IS NULL OR o.baseline_status <> o.latest_status) WHERE d.day >= ? AND d.day <= ? GROUP BY d.day, o.latest_status ORDER BY d.day ASC`, from, to)
	if err != nil {
		return nil, fmt.Errorf("failed to query daily order status changes: %w", err)
	}
	defer rows.Close()
	points := make([]OrderStatusChangePoint, 0)
	byDate := make(map[string]int)
	for rows.Next() {
		var date string
		var status sql.NullString
		var count int
		if err := rows.Scan(&date, &status, &count); err != nil {
			return nil, fmt.Errorf("failed to scan daily order status changes: %w", err)
		}
		idx, exists := byDate[date]
		if !exists {
			idx = len(points)
			byDate[date] = idx
			points = append(points, OrderStatusChangePoint{Date: date, EnteredStatusCounts: map[string]int{}})
		}
		if status.Valid {
			points[idx].EnteredStatusCounts[status.String] = count
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read daily order status changes: %w", err)
	}
	return points, nil
}

// GetStats returns aggregated statistics including order count, item count,
// unique customer count, unique area count, and status breakdown.
func (s *Storage) GetStats(ctx context.Context) (*Stats, error) {
	stats := &Stats{
		StatusCounts: make(map[string]int),
	}

	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM orders").Scan(&stats.TotalOrders); err != nil {
		return nil, fmt.Errorf("failed to count orders: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM items").Scan(&stats.TotalItems); err != nil {
		return nil, fmt.Errorf("failed to count items: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(DISTINCT customer) FROM orders WHERE customer != ''").Scan(&stats.UniqueCustomers); err != nil {
		return nil, fmt.Errorf("failed to count unique customers: %w", err)
	}
	_ = s.db.QueryRowContext(ctx, "SELECT COUNT(DISTINCT area) FROM orders WHERE area != ''").Scan(&stats.UniqueAreas)

	rows, err := s.db.QueryContext(ctx, "SELECT status_order, COUNT(*) FROM items WHERE status_order != '' GROUP BY status_order")
	if err != nil {
		return nil, fmt.Errorf("failed to query status counts: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("failed to scan status count: %w", err)
		}
		stats.StatusCounts[status] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error reading status count rows: %w", err)
	}

	return stats, nil
}

// GetLastSync returns the most recent sync history record, or nil if no sync has occurred.
func (s *Storage) GetLastSync(ctx context.Context) (*SyncRecord, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, synced_at, status, items_count, orders_count, error_message, COALESCE(duration_ms, 0)
		FROM sync_history
		ORDER BY id DESC
		LIMIT 1
	`)
	var rec SyncRecord
	var errMsg sql.NullString
	if err := row.Scan(&rec.ID, &rec.SyncedAt, &rec.Status, &rec.ItemsCount, &rec.OrdersCount, &errMsg, &rec.DurationMs); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to query last sync: %w", err)
	}
	rec.ErrorMessage = errMsg.String
	return &rec, nil
}

// GetSyncHistory retrieves sync history records with pagination support.
func (s *Storage) GetSyncHistory(ctx context.Context, limit, offset int) ([]SyncRecord, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sync_history").Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count sync history: %w", err)
	}
	if total == 0 {
		return []SyncRecord{}, 0, nil
	}

	query := "SELECT id, synced_at, status, items_count, orders_count, error_message, COALESCE(duration_ms, 0) FROM sync_history ORDER BY id DESC"
	var args []any
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
		if offset > 0 {
			query += " OFFSET ?"
			args = append(args, offset)
		}
	} else if offset > 0 {
		query += " LIMIT -1 OFFSET ?"
		args = append(args, offset)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query sync history: %w", err)
	}
	defer rows.Close()

	var records []SyncRecord
	for rows.Next() {
		var rec SyncRecord
		var errMsg sql.NullString
		if err := rows.Scan(&rec.ID, &rec.SyncedAt, &rec.Status, &rec.ItemsCount, &rec.OrdersCount, &errMsg, &rec.DurationMs); err != nil {
			return nil, 0, fmt.Errorf("failed to scan sync record: %w", err)
		}
		rec.ErrorMessage = errMsg.String
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("error reading sync history rows: %w", err)
	}
	if records == nil {
		records = []SyncRecord{}
	}
	return records, total, nil
}

// GetCustomers returns customer summaries with aggregated metrics and status counts.
func (s *Storage) GetCustomers(ctx context.Context, search, area string, limit, offset int) ([]CustomerSummary, int, error) {
	var conditions []string
	var args []any

	conditions = append(conditions, "o.customer != ''")
	if search != "" {
		patterns, err := s.customerMatchPatterns(ctx, search)
		if err != nil {
			return nil, 0, err
		}
		custConds := make([]string, len(patterns))
		for i, p := range patterns {
			custConds[i] = "o.customer LIKE ?"
			args = append(args, p)
		}
		conditions = append(conditions, "("+strings.Join(custConds, " OR ")+")")
	}
	if area != "" {
		trimmedArea := strings.TrimSpace(area)
		if norm := normalizer.NormalizeArea(trimmedArea); norm != "" {
			trimmedArea = norm
		}
		if trimmedArea != "" && trimmedArea != "-" {
			conditions = append(conditions, "LOWER(o.area) LIKE ?")
			args = append(args, "%"+strings.ToLower(trimmedArea)+"%")
		}
	}

	whereClause := " WHERE " + strings.Join(conditions, " AND ")

	countQuery := "SELECT COUNT(DISTINCT o.customer) FROM orders o" + whereClause
	var total int
	if err := s.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count customers: %w", err)
	}
	if total == 0 {
		return []CustomerSummary{}, 0, nil
	}

	query := `
		SELECT o.customer, COALESCE(MAX(o.area), ''), COUNT(DISTINCT o.id) as total_orders,
		       COUNT(i.id) as total_items, COALESCE(MAX(o.tanggal), '') as last_order_date,
		       MAX(cl.latitude), MAX(cl.longitude),
		       COALESCE(MAX(cl.address), ''), COALESCE(MAX(cl.recipient_name), ''), COALESCE(MAX(cl.recipient_phone), '')
		FROM orders o
		LEFT JOIN items i ON i.order_id = o.id
		LEFT JOIN customer_locations cl ON cl.customer = o.customer COLLATE NOCASE
	` + whereClause + " GROUP BY o.customer ORDER BY total_orders DESC"
	queryArgs := append([]any{}, args...)
	if limit > 0 {
		query += " LIMIT ?"
		queryArgs = append(queryArgs, limit)
		if offset > 0 {
			query += " OFFSET ?"
			queryArgs = append(queryArgs, offset)
		}
	} else if offset > 0 {
		query += " LIMIT -1 OFFSET ?"
		queryArgs = append(queryArgs, offset)
	}

	rows, err := s.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query customers: %w", err)
	}
	defer rows.Close()

	var customers []CustomerSummary
	var customerNames []string
	for rows.Next() {
		var cs CustomerSummary
		var lat, lng sql.NullFloat64
		var addr, recName, recPhone string
		if err := rows.Scan(&cs.Name, &cs.Area, &cs.TotalOrders, &cs.TotalItems, &cs.LastOrderDate, &lat, &lng, &addr, &recName, &recPhone); err != nil {
			return nil, 0, fmt.Errorf("failed to scan customer summary: %w", err)
		}
		if lat.Valid && lng.Valid {
			vLat := lat.Float64
			vLng := lng.Float64
			cs.Latitude = &vLat
			cs.Longitude = &vLng
		}
		if addr != "" {
			cs.Address = &addr
		}
		if recName != "" {
			cs.RecipientName = &recName
		}
		if recPhone != "" {
			cs.RecipientPhone = &recPhone
		}
		cs.StatusCounts = make(map[string]int)
		customers = append(customers, cs)
		customerNames = append(customerNames, cs.Name)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("error reading customer rows: %w", err)
	}

	// Fetch status counts for these customers
	if len(customerNames) > 0 {
		placeholders := make([]string, len(customerNames))
		statusArgs := make([]any, len(customerNames))
		for idx, name := range customerNames {
			placeholders[idx] = "?"
			statusArgs[idx] = name
		}
		statusQuery := fmt.Sprintf(`
			SELECT customer, status_order, COUNT(*)
			FROM items
			WHERE customer IN (%s) AND status_order != ''
			GROUP BY customer, status_order
		`, strings.Join(placeholders, ","))

		sRows, err := s.db.QueryContext(ctx, statusQuery, statusArgs...)
		if err == nil {
			defer sRows.Close()
			statusMap := make(map[string]map[string]int)
			for sRows.Next() {
				var cust, st string
				var count int
				if err := sRows.Scan(&cust, &st, &count); err == nil {
					if statusMap[cust] == nil {
						statusMap[cust] = make(map[string]int)
					}
					statusMap[cust][st] = count
				}
			}
			for i := range customers {
				if sm, ok := statusMap[customers[i].Name]; ok {
					customers[i].StatusCounts = sm
				}
			}
		}
	}

	if customers == nil {
		customers = []CustomerSummary{}
	}
	return customers, total, nil
}

// GetCustomerByName returns aggregated summary and contact details for a single customer (case-insensitive).
func (s *Storage) GetCustomerByName(ctx context.Context, name string) (*CustomerSummary, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: customer name cannot be empty", ErrNotFound)
	}

	var cs CustomerSummary
	var lat, lng sql.NullFloat64
	var addr, recName, recPhone string
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(o.customer), ''), COALESCE(MAX(o.area), ''), COUNT(DISTINCT o.id),
		       COUNT(i.id), COALESCE(MAX(o.tanggal), ''),
		       MAX(cl.latitude), MAX(cl.longitude),
		       COALESCE(MAX(cl.address), ''), COALESCE(MAX(cl.recipient_name), ''), COALESCE(MAX(cl.recipient_phone), '')
		FROM orders o
		LEFT JOIN items i ON i.order_id = o.id
		LEFT JOIN customer_locations cl ON cl.customer = o.customer COLLATE NOCASE
		WHERE o.customer = ? COLLATE NOCASE
	`, trimmed).Scan(&cs.Name, &cs.Area, &cs.TotalOrders, &cs.TotalItems, &cs.LastOrderDate, &lat, &lng, &addr, &recName, &recPhone)
	if err != nil {
		return nil, fmt.Errorf("failed to query customer: %w", err)
	}
	if cs.TotalOrders == 0 || cs.Name == "" {
		return nil, fmt.Errorf("%w: customer %q not found", ErrNotFound, trimmed)
	}
	if lat.Valid && lng.Valid {
		vLat := lat.Float64
		vLng := lng.Float64
		cs.Latitude = &vLat
		cs.Longitude = &vLng
	}
	if addr != "" {
		cs.Address = &addr
	}
	if recName != "" {
		cs.RecipientName = &recName
	}
	if recPhone != "" {
		cs.RecipientPhone = &recPhone
	}
	cs.StatusCounts = make(map[string]int)

	sRows, err := s.db.QueryContext(ctx, `
		SELECT status_order, COUNT(*)
		FROM items
		WHERE customer = ? COLLATE NOCASE AND status_order != ''
		GROUP BY status_order
	`, trimmed)
	if err != nil {
		return nil, fmt.Errorf("failed to query customer status counts: %w", err)
	}
	defer sRows.Close()
	for sRows.Next() {
		var st string
		var count int
		if err := sRows.Scan(&st, &count); err != nil {
			return nil, fmt.Errorf("failed to scan customer status count: %w", err)
		}
		cs.StatusCounts[st] = count
	}
	if err := sRows.Err(); err != nil {
		return nil, fmt.Errorf("error reading customer status counts: %w", err)
	}

	return &cs, nil
}

// GetAppSetting returns a stored setting value or empty string if unset.
func (s *Storage) GetAppSetting(ctx context.Context, key string) (string, error) {
	var val string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to get app setting %q: %w", key, err)
	}
	return val, nil
}

// SetAppSetting upserts a single application setting value.
func (s *Storage) SetAppSetting(ctx context.Context, key, value string) error {
	trimmedKey := strings.TrimSpace(key)
	if trimmedKey == "" {
		return &ValidationError{Message: "setting key cannot be empty"}
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO app_settings (key, value, updated_at)
		VALUES (?, ?, datetime('now'))
		ON CONFLICT(key) DO UPDATE SET
			value = excluded.value,
			updated_at = datetime('now')
	`, trimmedKey, value)
	if err != nil {
		return fmt.Errorf("failed to set app setting %q: %w", trimmedKey, err)
	}
	return nil
}

// GetAppSettings retrieves a map of stored values for the requested keys.
func (s *Storage) GetAppSettings(ctx context.Context, keys []string) (map[string]string, error) {
	result := make(map[string]string, len(keys))
	if len(keys) == 0 {
		return result, nil
	}
	placeholders := make([]string, len(keys))
	args := make([]any, len(keys))
	for i, k := range keys {
		placeholders[i] = "?"
		args[i] = k
		result[k] = ""
	}
	query := fmt.Sprintf(`SELECT key, value FROM app_settings WHERE key IN (%s)`, strings.Join(placeholders, ","))
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query app settings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, fmt.Errorf("failed to scan app setting: %w", err)
		}
		result[k] = v
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error reading app settings: %w", err)
	}
	return result, nil
}

// SetAppSettings atomically upserts multiple application settings in one transaction.
func (s *Storage) SetAppSettings(ctx context.Context, settings map[string]string) error {
	if len(settings) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin app settings transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO app_settings (key, value, updated_at)
		VALUES (?, ?, datetime('now'))
		ON CONFLICT(key) DO UPDATE SET
			value = excluded.value,
			updated_at = datetime('now')
	`)
	if err != nil {
		return fmt.Errorf("failed to prepare app setting upsert: %w", err)
	}
	defer stmt.Close()

	for k, v := range settings {
		trimmedKey := strings.TrimSpace(k)
		if trimmedKey == "" {
			return &ValidationError{Message: "setting key cannot be empty"}
		}
		if _, err := stmt.ExecContext(ctx, trimmedKey, v); err != nil {
			return fmt.Errorf("failed to set app setting %q: %w", trimmedKey, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit app settings transaction: %w", err)
	}
	return nil
}

// GetAreas returns area summaries with aggregated metrics and status counts.
func (s *Storage) GetAreas(ctx context.Context) ([]AreaSummary, error) {
	query := `
		SELECT o.area, COUNT(DISTINCT o.id), COUNT(i.id), COUNT(DISTINCT o.customer)
		FROM orders o LEFT JOIN items i ON i.order_id = o.id
		WHERE o.area != ''
		GROUP BY o.area
		ORDER BY COUNT(DISTINCT o.id) DESC
	`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query areas: %w", err)
	}
	defer rows.Close()

	var areas []AreaSummary
	for rows.Next() {
		var as AreaSummary
		if err := rows.Scan(&as.Name, &as.TotalOrders, &as.TotalItems, &as.UniqueCustomers); err != nil {
			return nil, fmt.Errorf("failed to scan area summary: %w", err)
		}
		as.StatusCounts = make(map[string]int)
		areas = append(areas, as)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error reading area rows: %w", err)
	}

	// Status counts per area
	sRows, err := s.db.QueryContext(ctx, `
		SELECT area, status_order, COUNT(*)
		FROM items
		WHERE area != '' AND status_order != ''
		GROUP BY area, status_order
	`)
	if err == nil {
		defer sRows.Close()
		areaStatus := make(map[string]map[string]int)
		for sRows.Next() {
			var a, st string
			var count int
			if err := sRows.Scan(&a, &st, &count); err == nil {
				if areaStatus[a] == nil {
					areaStatus[a] = make(map[string]int)
				}
				areaStatus[a][st] = count
			}
		}
		for i := range areas {
			if sm, ok := areaStatus[areas[i].Name]; ok {
				areas[i].StatusCounts = sm
			}
		}
	}

	if areas == nil {
		areas = []AreaSummary{}
	}
	return areas, nil
}

// SearchAll searches only the selected categories while keeping all response keys.
func (s *Storage) SearchAll(ctx context.Context, query string, categories SearchCategories, limit int) (*SearchResult, error) {
	if limit <= 0 {
		limit = 10
	}

	result := &SearchResult{
		Query: query,
		Orders: SearchOrders{
			Results: make([]SearchOrderResult, 0),
		},
		Items: SearchItems{
			Results: make([]SearchItemResult, 0),
		},
		Customers: SearchCustomers{
			Results: make([]SearchCustomerResult, 0),
		},
	}

	likePattern := "%" + query + "%"
	custPatterns, _ := s.customerMatchPatterns(ctx, query)
	if len(custPatterns) == 0 {
		custPatterns = []string{likePattern}
	}

	var custConds []string
	var custArgs []any
	for _, p := range custPatterns {
		custConds = append(custConds, "customer LIKE ?")
		custArgs = append(custArgs, p)
	}
	custClause := "(" + strings.Join(custConds, " OR ") + ")"

	// 1. Orders
	if categories&SearchOrdersCategory != 0 {
		countQuery := fmt.Sprintf(`
			SELECT COUNT(*) FROM orders
			WHERE %s OR id IN (SELECT DISTINCT order_id FROM items WHERE nama_barang LIKE ?)
		`, custClause)
		countArgs := append(append([]any{}, custArgs...), likePattern)
		_ = s.db.QueryRowContext(ctx, countQuery, countArgs...).Scan(&result.Orders.Total)

		if result.Orders.Total > 0 {
			ordersQuery := fmt.Sprintf(`
				SELECT id, customer, tanggal FROM orders
				WHERE %s OR id IN (SELECT DISTINCT order_id FROM items WHERE nama_barang LIKE ?)
				ORDER BY id LIMIT ?
			`, custClause)
			queryArgs := append(append(append([]any{}, custArgs...), likePattern), limit)
			oRows, err := s.db.QueryContext(ctx, ordersQuery, queryArgs...)
			if err == nil {
				for oRows.Next() {
					var ord SearchOrderResult
					ord.MatchedItems = make([]string, 0)
					if err := oRows.Scan(&ord.ID, &ord.Customer, &ord.Tanggal); err == nil {
						result.Orders.Results = append(result.Orders.Results, ord)
					}
				}
				oRows.Close()

				for idx := range result.Orders.Results {
					ordID := result.Orders.Results[idx].ID
					iRows, iErr := s.db.QueryContext(ctx, `
						SELECT DISTINCT nama_barang FROM items
						WHERE order_id = ? AND nama_barang LIKE ? LIMIT 5
					`, ordID, likePattern)
					if iErr == nil {
						for iRows.Next() {
							var nb string
							if err := iRows.Scan(&nb); err == nil {
								result.Orders.Results[idx].MatchedItems = append(result.Orders.Results[idx].MatchedItems, nb)
							}
						}
						iRows.Close()
					}
				}
			}
		}
	}

	// 2. Items
	if categories&SearchItemsCategory != 0 {
		countQuery := fmt.Sprintf(`
			SELECT COUNT(*) FROM items
			WHERE nama_barang LIKE ? OR %s
		`, custClause)
		countArgs := append([]any{likePattern}, custArgs...)
		_ = s.db.QueryRowContext(ctx, countQuery, countArgs...).Scan(&result.Items.Total)

		if result.Items.Total > 0 {
			itemsQuery := fmt.Sprintf(`
				SELECT row_index, customer, nama_barang, jumlah, status_order
				FROM items
				WHERE nama_barang LIKE ? OR %s
				ORDER BY row_index LIMIT ?
			`, custClause)
			queryArgs := append(append([]any{likePattern}, custArgs...), limit)
			iRows, err := s.db.QueryContext(ctx, itemsQuery, queryArgs...)
			if err == nil {
				defer iRows.Close()
				for iRows.Next() {
					var it SearchItemResult
					if err := iRows.Scan(&it.RowIndex, &it.Customer, &it.NamaBarang, &it.Jumlah, &it.StatusOrder); err == nil {
						result.Items.Results = append(result.Items.Results, it)
					}
				}
			}
		}
	}

	// 3. Customers
	if categories&SearchCustomersCategory != 0 {
		countQuery := fmt.Sprintf(`
			SELECT COUNT(DISTINCT customer) FROM orders
			WHERE %s AND customer != ''
		`, custClause)
		_ = s.db.QueryRowContext(ctx, countQuery, custArgs...).Scan(&result.Customers.Total)

		if result.Customers.Total > 0 {
			cQuery := fmt.Sprintf(`
				SELECT customer, COALESCE(MAX(area), ''), COUNT(DISTINCT id)
				FROM orders
				WHERE %s AND customer != ''
				GROUP BY customer
				ORDER BY COUNT(DISTINCT id) DESC LIMIT ?
			`, custClause)
			queryArgs := append(append([]any{}, custArgs...), limit)
			cRows, err := s.db.QueryContext(ctx, cQuery, queryArgs...)
			if err == nil {
				defer cRows.Close()
				for cRows.Next() {
					var c SearchCustomerResult
					if err := cRows.Scan(&c.Name, &c.Area, &c.TotalOrders); err == nil {
						result.Customers.Results = append(result.Customers.Results, c)
					}
				}
			}
		}
	}

	return result, nil
}

// GetTableStats returns row counts for orders, items, and sync_history tables.
func (s *Storage) GetTableStats(ctx context.Context) (map[string]TableStat, error) {
	stats := make(map[string]TableStat)
	tables := []string{"orders", "items", "sync_history"}
	for _, tbl := range tables {
		var count int
		query := fmt.Sprintf("SELECT COUNT(*) FROM %s", tbl)
		if err := s.db.QueryRowContext(ctx, query).Scan(&count); err != nil {
			return nil, fmt.Errorf("failed to count %s: %w", tbl, err)
		}
		stats[tbl] = TableStat{RowCount: count}
	}
	return stats, nil
}

// HasSynced returns true if the database has at least one successful sync history record.
func (s *Storage) HasSynced(ctx context.Context) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sync_history WHERE status = 'SUCCESS'").Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// UpsertUser inserts a new user with 'guest' role or updates name/picture/updated_at if existing.
func (s *Storage) UpsertUser(ctx context.Context, email, name, picture string) (*model.User, error) {
	trimmedEmail := strings.TrimSpace(email)
	if trimmedEmail == "" {
		return nil, fmt.Errorf("email cannot be empty")
	}
	trimmedName := strings.TrimSpace(name)
	trimmedPicture := strings.TrimSpace(picture)
	now := time.Now().UTC()

	query := `
		INSERT INTO users (email, name, picture, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(email) DO UPDATE SET
			name = excluded.name,
			picture = excluded.picture,
			updated_at = excluded.updated_at
	`
	if _, err := s.db.ExecContext(ctx, query, trimmedEmail, trimmedName, trimmedPicture, now, now); err != nil {
		return nil, fmt.Errorf("failed to upsert user: %w", err)
	}
	return s.GetUserByEmail(ctx, trimmedEmail)
}

// GetUserByEmail retrieves a user by email case-insensitively, returning nil, nil if not found.
func (s *Storage) GetUserByEmail(ctx context.Context, email string) (*model.User, error) {
	trimmedEmail := strings.TrimSpace(email)
	if trimmedEmail == "" {
		return nil, nil
	}
	row := s.db.QueryRowContext(ctx, `
		SELECT u.id, u.email, u.name, u.picture, r.name, u.locale, u.created_at, u.updated_at
		FROM users u JOIN roles r ON r.id = u.role_id
		WHERE u.email = ? COLLATE NOCASE
	`, trimmedEmail)

	var u model.User
	if err := row.Scan(&u.ID, &u.Email, &u.Name, &u.Picture, &u.Role, &u.Locale, &u.CreatedAt, &u.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get user by email: %w", err)
	}
	return &u, nil
}

// UpdateUserLocale updates a user's preferred locale and updated_at.
func (s *Storage) UpdateUserLocale(ctx context.Context, email, locale string) error {
	trimmedEmail := strings.TrimSpace(email)
	if trimmedEmail == "" {
		return fmt.Errorf("email cannot be empty")
	}
	trimmedLocale := strings.ToLower(strings.TrimSpace(locale))
	if model.Locale(trimmedLocale) != model.LocaleEnglish && model.Locale(trimmedLocale) != model.LocaleIndonesian {
		return fmt.Errorf("invalid locale %q: must be en or id", locale)
	}
	now := time.Now().UTC()
	res, err := s.db.ExecContext(ctx, `UPDATE users SET locale = ?, updated_at = ? WHERE email = ? COLLATE NOCASE`, trimmedLocale, now, trimmedEmail)
	if err != nil {
		return fmt.Errorf("failed to update user locale: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

// ClearData atomically clears items, orders, deliveries, and sync_history.
// Customer aliases, users, roles, and workday policies are preserved.
func (s *Storage) ClearData(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	tables := []string{"deliveries", "items", "orders", "purchase_order_items", "daily_order_statuses", "daily_order_status_days", "sync_status_snapshots", "sync_history"}
	for _, table := range tables {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s", table)); err != nil {
			return fmt.Errorf("failed to clear table %s: %w", table, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit clear transaction: %w", err)
	}

	return nil
}

// GetWorkdayPolicies returns all configured workday policies ordered by effective date ascending.
func (s *Storage) GetWorkdayPolicies(ctx context.Context) ([]model.WorkdayPolicy, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT effective_from, work_days
		FROM workday_policies
		ORDER BY effective_from ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to query workday policies: %w", err)
	}
	defer rows.Close()

	policies := make([]model.WorkdayPolicy, 0)
	for rows.Next() {
		var p model.WorkdayPolicy
		var workDaysJSON string
		if err := rows.Scan(&p.EffectiveFrom, &workDaysJSON); err != nil {
			return nil, fmt.Errorf("failed to scan workday policy: %w", err)
		}
		if err := json.Unmarshal([]byte(workDaysJSON), &p.WorkDays); err != nil {
			return nil, fmt.Errorf("failed to unmarshal work days JSON: %w", err)
		}
		policies = append(policies, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating workday policies: %w", err)
	}
	if len(policies) == 0 {
		return normalizer.BaselineWorkdayPolicies, nil
	}
	return policies, nil
}

// SetWorkdayPolicy sets or replaces a workday policy for a specific effective date,
// then immediately recalculates the lead_time_pengiriman for all stored items inside the same transaction.
// If any error occurs, the entire transaction rolls back.
func (s *Storage) SetWorkdayPolicy(ctx context.Context, effectiveFrom string, workDays []string) error {
	trimmedEffective := strings.TrimSpace(effectiveFrom)
	if trimmedEffective == "" {
		return fmt.Errorf("effective_from cannot be empty")
	}
	if len(workDays) == 0 {
		return fmt.Errorf("work_days cannot be empty")
	}

	workDaysJSON, err := json.Marshal(workDays)
	if err != nil {
		return fmt.Errorf("failed to marshal work days: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	// Upsert the policy for effectiveFrom; replaces existing rule for the same date
	_, err = tx.ExecContext(ctx, `
		INSERT INTO workday_policies (effective_from, work_days, changed_at)
		VALUES (?, ?, datetime('now'))
		ON CONFLICT(effective_from) DO UPDATE SET
			work_days = excluded.work_days,
			changed_at = excluded.changed_at
	`, trimmedEffective, string(workDaysJSON))
	if err != nil {
		return fmt.Errorf("failed to upsert workday policy: %w", err)
	}

	// Read all policies within transaction to compute against updated history
	pRows, err := tx.QueryContext(ctx, `
		SELECT effective_from, work_days
		FROM workday_policies
		ORDER BY effective_from ASC
	`)
	if err != nil {
		return fmt.Errorf("failed to load policies in transaction: %w", err)
	}
	var allPolicies []model.WorkdayPolicy
	for pRows.Next() {
		var p model.WorkdayPolicy
		var rawJSON string
		if err := pRows.Scan(&p.EffectiveFrom, &rawJSON); err != nil {
			pRows.Close()
			return fmt.Errorf("failed to scan policy: %w", err)
		}
		if err := json.Unmarshal([]byte(rawJSON), &p.WorkDays); err != nil {
			pRows.Close()
			return fmt.Errorf("failed to parse policy work days: %w", err)
		}
		allPolicies = append(allPolicies, p)
	}
	pRows.Close()
	if err := pRows.Err(); err != nil {
		return fmt.Errorf("error reading policies: %w", err)
	}

	// Recompute lead_time_pengiriman for every stored item
	itemRows, err := tx.QueryContext(ctx, `
		SELECT id, tanggal, tanggal_pengiriman, jumlah, jumlah_terkirim, status_order
		FROM items
	`)
	if err != nil {
		return fmt.Errorf("failed to query items for recalculation: %w", err)
	}
	defer itemRows.Close()

	type itemToUpdate struct {
		id          int64
		newLeadTime string
	}
	var updates []itemToUpdate

	for itemRows.Next() {
		var id int64
		var tanggalStr, delivText, qtyText, sentText, statusText sql.NullString
		if err := itemRows.Scan(&id, &tanggalStr, &delivText, &qtyText, &sentText, &statusText); err != nil {
			return fmt.Errorf("failed to scan item: %w", err)
		}
		var orderDate time.Time
		if tanggalStr.Valid {
			orderDate = model.ParseDate(tanggalStr.String)
		}
		newLead := normalizer.CalculateLeadTime(
			orderDate,
			delivText.String,
			qtyText.String,
			sentText.String,
			statusText.String,
			allPolicies,
		)
		updates = append(updates, itemToUpdate{id: id, newLeadTime: newLead})
	}
	if err := itemRows.Err(); err != nil {
		return fmt.Errorf("error scanning items: %w", err)
	}
	itemRows.Close()

	if len(updates) > 0 {
		stmt, err := tx.PrepareContext(ctx, `UPDATE items SET lead_time_pengiriman = ? WHERE id = ?`)
		if err != nil {
			return fmt.Errorf("failed to prepare item update: %w", err)
		}
		defer stmt.Close()

		for _, u := range updates {
			if _, err := stmt.ExecContext(ctx, u.newLeadTime, u.id); err != nil {
				return fmt.Errorf("failed to update item %d lead time: %w", u.id, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit workday policy update: %w", err)
	}

	return nil
}

// SaveAccurateSession serializes session state for either provider to JSON and updates the singleton row.
func (s *Storage) SaveAccurateSession(providerID, email, deviceID string, jar *accurate.MemoryJar, tenant *accurate.TenantSession, official *accurate.OfficialSessionState) error {
	cookiesJSON := "[]"
	if jar != nil {
		allCookies := jar.AllCookies()
		data, err := json.Marshal(allCookies)
		if err != nil {
			return err
		}
		cookiesJSON = string(data)
	}

	tenantJSON := ""
	if tenant != nil {
		data, err := json.Marshal(tenant)
		if err != nil {
			return err
		}
		tenantJSON = string(data)
	}

	officialJSON := ""
	if official != nil {
		data, err := json.Marshal(official)
		if err != nil {
			return err
		}
		officialJSON = string(data)
	}

	if providerID == "" {
		providerID = "web"
	}

	_, err := s.db.Exec(
		`UPDATE accurate_session SET provider = ?, email = ?, device_id = ?, cookies = ?, tenant = ?, official_session = ? WHERE id = 1`,
		providerID, email, deviceID, cookiesJSON, tenantJSON, officialJSON,
	)
	return err
}

// LoadAccurateSession reads the singleton session row and deserializes provider ID and connection state.
func (s *Storage) LoadAccurateSession() (providerID, email, deviceID string, cookies []*accurate.Cookie, tenant *accurate.TenantSession, official *accurate.OfficialSessionState, err error) {
	var cookiesJSON, tenantJSON, officialJSON string
	row := s.db.QueryRow(`SELECT provider, email, device_id, cookies, tenant, official_session FROM accurate_session WHERE id = 1`)
	if err := row.Scan(&providerID, &email, &deviceID, &cookiesJSON, &tenantJSON, &officialJSON); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "web", "", "", nil, nil, nil, nil
		}
		return "web", "", "", nil, nil, nil, err
	}

	if cookiesJSON != "" && cookiesJSON != "[]" {
		if err := json.Unmarshal([]byte(cookiesJSON), &cookies); err != nil {
			return providerID, email, deviceID, nil, nil, nil, fmt.Errorf("failed to decode cookies: %w", err)
		}
	}

	if tenantJSON != "" {
		tenant = &accurate.TenantSession{}
		if err := json.Unmarshal([]byte(tenantJSON), tenant); err != nil {
			return providerID, email, deviceID, nil, nil, nil, fmt.Errorf("failed to decode tenant session: %w", err)
		}
	}

	if officialJSON != "" {
		official = &accurate.OfficialSessionState{}
		if err := json.Unmarshal([]byte(officialJSON), official); err != nil {
			return providerID, email, deviceID, nil, nil, nil, fmt.Errorf("failed to decode official session: %w", err)
		}
	}

	return providerID, email, deviceID, cookies, tenant, official, nil
}

// ClearAccurateSession clears all stored session data while preserving the singleton row.
func (s *Storage) ClearAccurateSession() error {
	_, err := s.db.Exec(`UPDATE accurate_session SET email = '', device_id = '', cookies = '[]', tenant = '', official_session = '' WHERE id = 1`)
	return err
}

// GetLabelLayoutPresets lists reusable label element layouts by name.
func (s *Storage) GetLabelLayoutPresets(ctx context.Context) ([]model.LabelLayoutPreset, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, label_layout, created_at, updated_at
		FROM label_layout_presets
		ORDER BY name COLLATE NOCASE
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to query label layout presets: %w", err)
	}
	defer rows.Close()

	presets := make([]model.LabelLayoutPreset, 0)
	for rows.Next() {
		var preset model.LabelLayoutPreset
		if err := rows.Scan(&preset.ID, &preset.Name, &preset.LabelLayout, &preset.CreatedAt, &preset.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan label layout preset: %w", err)
		}
		presets = append(presets, preset)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate label layout presets: %w", err)
	}
	return presets, nil
}

// CreateLabelLayoutPreset creates a reusable label element arrangement.
func (s *Storage) CreateLabelLayoutPreset(ctx context.Context, preset model.LabelLayoutPreset) (int64, error) {
	result, err := s.db.ExecContext(ctx,
		`INSERT INTO label_layout_presets (name, label_layout) VALUES (?, ?)`,
		preset.Name, preset.LabelLayout,
	)
	if err != nil {
		return 0, fmt.Errorf("failed to insert label layout preset: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("failed to get label layout preset ID: %w", err)
	}
	return id, nil
}

// UpdateLabelLayoutPreset updates an existing reusable label element arrangement.
func (s *Storage) UpdateLabelLayoutPreset(ctx context.Context, id int64, preset model.LabelLayoutPreset) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE label_layout_presets
		SET name = ?, label_layout = ?, updated_at = datetime('now')
		WHERE id = ?
	`, preset.Name, preset.LabelLayout, id)
	if err != nil {
		return fmt.Errorf("failed to update label layout preset %d: %w", id, err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get label layout preset rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("label layout preset %d: %w", id, ErrNotFound)
	}
	return nil
}

// DeleteLabelLayoutPreset deletes a reusable label element arrangement.
func (s *Storage) DeleteLabelLayoutPreset(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM label_layout_presets WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("failed to delete label layout preset %d: %w", id, err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get label layout preset rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("label layout preset %d: %w", id, ErrNotFound)
	}
	return nil
}

func normalizedBarcodePresetSettings(settings *model.BarcodePresetSettings) model.BarcodePresetSettings {
	defaults := model.DefaultBarcodePresetSettings()
	if settings == nil {
		return defaults
	}
	normalized := *settings
	if normalized.Symbology == "" {
		normalized.Symbology = defaults.Symbology
	}
	if normalized.BarcodeHeight == "" {
		normalized.BarcodeHeight = defaults.BarcodeHeight
	}
	if normalized.FontSize == "" {
		normalized.FontSize = defaults.FontSize
	}
	if normalized.QtyMode == "" {
		normalized.QtyMode = defaults.QtyMode
	}
	if normalized.SkipCount == nil {
		normalized.SkipCount = defaults.SkipCount
	}
	if normalized.ShowScreenBorder == nil {
		normalized.ShowScreenBorder = defaults.ShowScreenBorder
	}
	if normalized.Zoom == nil {
		normalized.Zoom = defaults.Zoom
	}
	return normalized
}

func decodeBarcodePresetSettings(raw sql.NullString) (*model.BarcodePresetSettings, error) {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" || strings.TrimSpace(raw.String) == "{}" {
		settings := normalizedBarcodePresetSettings(nil)
		return &settings, nil
	}
	var settings model.BarcodePresetSettings
	if err := json.Unmarshal([]byte(raw.String), &settings); err != nil {
		return nil, fmt.Errorf("failed to decode page design settings: %w", err)
	}
	normalized := normalizedBarcodePresetSettings(&settings)
	return &normalized, nil
}

func encodeBarcodePresetSettings(settings *model.BarcodePresetSettings) (string, error) {
	normalized := normalizedBarcodePresetSettings(settings)
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return "", fmt.Errorf("failed to encode page design settings: %w", err)
	}
	return string(encoded), nil
}

// GetPageDesigns returns all custom page designs ordered alphabetically by name.
func (s *Storage) GetPageDesigns(ctx context.Context) ([]model.PageDesign, error) {
	query := `
        SELECT id, name, paper, paper_width_mm, paper_height_mm,
               label_width_mm, label_height_mm, cols, rows,
               gap_x_mm, gap_y_mm, margin_top_mm, margin_left_mm,
               is_audit_sheet, label_layout, settings_json, created_at, updated_at
        FROM page_designs
        ORDER BY name COLLATE NOCASE
    `
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query page designs: %w", err)
	}
	defer rows.Close()

	var designs []model.PageDesign
	for rows.Next() {
		var d model.PageDesign
		var isAuditSheetInt int
		var labelLayout sql.NullString
		var settingsJSON sql.NullString
		if err := rows.Scan(
			&d.ID, &d.Name, &d.Paper, &d.PaperWidthMM, &d.PaperHeightMM,
			&d.LabelWidthMM, &d.LabelHeightMM, &d.Cols, &d.Rows,
			&d.GapXMM, &d.GapYMM, &d.MarginTopMM, &d.MarginLeftMM,
			&isAuditSheetInt, &labelLayout, &settingsJSON, &d.CreatedAt, &d.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan page design: %w", err)
		}
		d.IsAuditSheet = isAuditSheetInt == 1
		d.Settings, err = decodeBarcodePresetSettings(settingsJSON)
		if err != nil {
			return nil, fmt.Errorf("failed to decode page design %d settings: %w", d.ID, err)
		}
		if labelLayout.Valid {
			d.LabelLayout = &labelLayout.String
		}
		designs = append(designs, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating page designs: %w", err)
	}
	if designs == nil {
		designs = []model.PageDesign{}
	}
	return designs, nil
}

// GetPageDesignByID returns a single page design by ID, or ErrNotFound if it does not exist.
func (s *Storage) GetPageDesignByID(ctx context.Context, id int64) (*model.PageDesign, error) {
	query := `
        SELECT id, name, paper, paper_width_mm, paper_height_mm,
               label_width_mm, label_height_mm, cols, rows,
               gap_x_mm, gap_y_mm, margin_top_mm, margin_left_mm,
               is_audit_sheet, label_layout, settings_json, created_at, updated_at
        FROM page_designs
        WHERE id = ?
    `
	row := s.db.QueryRowContext(ctx, query, id)
	var d model.PageDesign
	var isAuditSheetInt int
	var labelLayout sql.NullString
	var settingsJSON sql.NullString
	if err := row.Scan(
		&d.ID, &d.Name, &d.Paper, &d.PaperWidthMM, &d.PaperHeightMM,
		&d.LabelWidthMM, &d.LabelHeightMM, &d.Cols, &d.Rows,
		&d.GapXMM, &d.GapYMM, &d.MarginTopMM, &d.MarginLeftMM,
		&isAuditSheetInt, &labelLayout, &settingsJSON, &d.CreatedAt, &d.UpdatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("page design %d: %w", id, ErrNotFound)
		}
		return nil, fmt.Errorf("failed to scan page design %d: %w", id, err)
	}
	d.IsAuditSheet = isAuditSheetInt == 1
	settings, err := decodeBarcodePresetSettings(settingsJSON)
	if err != nil {
		return nil, fmt.Errorf("failed to decode page design %d settings: %w", d.ID, err)
	}
	d.Settings = settings
	if labelLayout.Valid {
		d.LabelLayout = &labelLayout.String
	}
	return &d, nil
}

// CreatePageDesign inserts a new page design into storage and returns its generated ID.
func (s *Storage) CreatePageDesign(ctx context.Context, d model.PageDesign) (int64, error) {
	query := `
        INSERT INTO page_designs (
            name, paper, paper_width_mm, paper_height_mm,
            label_width_mm, label_height_mm, cols, rows,
            gap_x_mm, gap_y_mm, margin_top_mm, margin_left_mm,
            is_audit_sheet, label_layout, settings_json
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
    `
	isAuditSheetInt := 0
	if d.IsAuditSheet {
		isAuditSheetInt = 1
	}
	settingsJSON, err := encodeBarcodePresetSettings(d.Settings)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, query,
		d.Name, d.Paper, d.PaperWidthMM, d.PaperHeightMM,
		d.LabelWidthMM, d.LabelHeightMM, d.Cols, d.Rows,
		d.GapXMM, d.GapYMM, d.MarginTopMM, d.MarginLeftMM,
		isAuditSheetInt, d.LabelLayout, settingsJSON,
	)
	if err != nil {
		return 0, fmt.Errorf("failed to insert page design: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("failed to get page design insert id: %w", err)
	}
	return id, nil
}

// UpdatePageDesign updates an existing page design by ID. Returns ErrNotFound if the row does not exist.
func (s *Storage) UpdatePageDesign(ctx context.Context, id int64, d model.PageDesign) error {
	query := `
        UPDATE page_designs SET
            name = ?, paper = ?, paper_width_mm = ?, paper_height_mm = ?,
            label_width_mm = ?, label_height_mm = ?, cols = ?, rows = ?,
            gap_x_mm = ?, gap_y_mm = ?, margin_top_mm = ?, margin_left_mm = ?,
            is_audit_sheet = ?, label_layout = ?, settings_json = ?, updated_at = datetime('now')
        WHERE id = ?
    `
	isAuditSheetInt := 0
	if d.IsAuditSheet {
		isAuditSheetInt = 1
	}
	settingsJSON, err := encodeBarcodePresetSettings(d.Settings)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, query,
		d.Name, d.Paper, d.PaperWidthMM, d.PaperHeightMM,
		d.LabelWidthMM, d.LabelHeightMM, d.Cols, d.Rows,
		d.GapXMM, d.GapYMM, d.MarginTopMM, d.MarginLeftMM,
		isAuditSheetInt, d.LabelLayout, settingsJSON, id,
	)
	if err != nil {
		return fmt.Errorf("failed to update page design %d: %w", id, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("page design %d: %w", id, ErrNotFound)
	}
	return nil
}

// DeletePageDesign deletes a page design by ID. Returns ErrNotFound if the row does not exist.
func (s *Storage) DeletePageDesign(ctx context.Context, id int64) error {
	query := `DELETE FROM page_designs WHERE id = ?`
	res, err := s.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete page design %d: %w", id, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("page design %d: %w", id, ErrNotFound)
	}
	return nil
}

// GetDeliveryCandidateOrders returns orders that have at least one unfinished line item
// (status_order not in SELESAI, COMPLETED, BATAL, CANCEL), sorted by Area, Tanggal, Customer, OrderID.
// For all returned candidate orders, all line items are attached with Area populated.
func (s *Storage) GetDeliveryCandidateOrders(ctx context.Context) ([]model.Order, error) {
	query := `
		SELECT id, order_number, ecatalog_number, tanggal, customer, area
		FROM orders
		WHERE id IN (
			SELECT DISTINCT order_id FROM items
			WHERE UPPER(TRIM(COALESCE(status_order, ''))) NOT IN ('SELESAI', 'COMPLETED', 'BATAL', 'CANCEL')
		)
		ORDER BY
			CASE WHEN TRIM(COALESCE(area, '')) = '' THEN 1 ELSE 0 END,
			area COLLATE NOCASE ASC,
			tanggal ASC,
			customer COLLATE NOCASE ASC,
			id ASC
	`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query delivery candidate orders: %w", err)
	}
	defer rows.Close()

	var orders []model.Order
	var orderIDs []string
	for rows.Next() {
		var ord model.Order
		var orderNumber, ecatalogNumber sql.NullString
		var tanggalVal any
		if err := rows.Scan(&ord.ID, &orderNumber, &ecatalogNumber, &tanggalVal, &ord.Customer, &ord.Area); err != nil {
			return nil, fmt.Errorf("failed to scan candidate order: %w", err)
		}
		ord.OrderNumber = orderNumber.String
		ord.EcatalogNumber = ecatalogNumber.String
		ord.Tanggal = parseStoredDate(tanggalVal)
		ord.Items = []model.OrderItem{}
		orders = append(orders, ord)
		orderIDs = append(orderIDs, ord.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error reading candidate orders: %w", err)
	}
	if len(orders) == 0 {
		return []model.Order{}, nil
	}

	// Fetch items for the candidate orders
	placeholders := make([]string, len(orderIDs))
	idArgs := make([]any, len(orderIDs))
	for i, id := range orderIDs {
		placeholders[i] = "?"
		idArgs[i] = id
	}
	itemQuery := fmt.Sprintf(`
		SELECT order_id, row_index, order_number, ecatalog_number, nama_barang, jumlah, satuan, tanggal_pengiriman,
		       lead_time_pengiriman, jumlah_terkirim, belum_terkirim, status_order,
		       status_barang, keterangan, catatan, area
		FROM items
		WHERE order_id IN (%s)
		ORDER BY id ASC
	`, strings.Join(placeholders, ","))

	itemRows, err := s.db.QueryContext(ctx, itemQuery, idArgs...)
	if err != nil {
		return nil, fmt.Errorf("failed to query candidate order items: %w", err)
	}
	defer itemRows.Close()

	orderItemMap := make(map[string][]model.OrderItem)
	for itemRows.Next() {
		var orderID string
		var oi model.OrderItem
		var itemOrderNum, itemEcatNum, itemArea sql.NullString
		if err := itemRows.Scan(
			&orderID, &oi.RowIndex, &itemOrderNum, &itemEcatNum, &oi.NamaBarang, &oi.Jumlah, &oi.Satuan,
			&oi.TanggalPengiriman, &oi.LeadTimePengiriman, &oi.JumlahTerkirim,
			&oi.BelumTerkirim, &oi.StatusOrder, &oi.StatusBarang,
			&oi.Keterangan, &oi.Catatan, &itemArea,
		); err != nil {
			return nil, fmt.Errorf("failed to scan candidate order item: %w", err)
		}
		oi.OrderNumber = itemOrderNum.String
		oi.EcatalogNumber = itemEcatNum.String
		oi.Area = itemArea.String
		orderItemMap[orderID] = append(orderItemMap[orderID], oi)
	}
	if err := itemRows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating candidate order items: %w", err)
	}

	for i := range orders {
		if its, ok := orderItemMap[orders[i].ID]; ok {
			for j := range its {
				if its[j].Area == "" && orders[i].Area != "" {
					its[j].Area = orders[i].Area
				}
			}
			orders[i].Items = its
		}
	}

	return orders, nil
}

// GetDeliveryDrivers returns all delivery drivers ordered by active status descending then name ascending.
func (s *Storage) GetDeliveryDrivers(ctx context.Context) ([]model.DeliveryDriver, error) {
	query := `
		SELECT id, name, phone, vehicle, active, created_at, updated_at
		FROM delivery_drivers
		ORDER BY active DESC, name COLLATE NOCASE ASC
	`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query delivery drivers: %w", err)
	}
	defer rows.Close()

	var drivers []model.DeliveryDriver
	for rows.Next() {
		var d model.DeliveryDriver
		var activeInt int
		if err := rows.Scan(&d.ID, &d.Name, &d.Phone, &d.Vehicle, &activeInt, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan delivery driver: %w", err)
		}
		d.Active = activeInt == 1
		drivers = append(drivers, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating delivery drivers: %w", err)
	}
	if drivers == nil {
		drivers = []model.DeliveryDriver{}
	}
	return drivers, nil
}

// CreateDeliveryDriver creates a new delivery driver.
func (s *Storage) CreateDeliveryDriver(ctx context.Context, d model.DeliveryDriver) (int64, error) {
	activeInt := 1
	if !d.Active && d.CreatedAt != "" {
		activeInt = 0
	}
	query := `
		INSERT INTO delivery_drivers (name, phone, vehicle, active)
		VALUES (?, ?, ?, ?)
	`
	res, err := s.db.ExecContext(ctx, query, strings.TrimSpace(d.Name), strings.TrimSpace(d.Phone), strings.TrimSpace(d.Vehicle), activeInt)
	if err != nil {
		var sqliteErr *sqlite.Error
		if errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			return 0, fmt.Errorf("failed to insert delivery driver: %w: %w", ErrDuplicateDriver, err)
		}
		return 0, fmt.Errorf("failed to insert delivery driver: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("failed to get delivery driver insert id: %w", err)
	}
	return id, nil
}

// UpdateDeliveryDriver updates an existing delivery driver by ID.
func (s *Storage) UpdateDeliveryDriver(ctx context.Context, id int64, d model.DeliveryDriver) error {
	activeInt := 0
	if d.Active {
		activeInt = 1
	}
	query := `
		UPDATE delivery_drivers
		SET name = ?, phone = ?, vehicle = ?, active = ?, updated_at = datetime('now')
		WHERE id = ?
	`
	res, err := s.db.ExecContext(ctx, query, strings.TrimSpace(d.Name), strings.TrimSpace(d.Phone), strings.TrimSpace(d.Vehicle), activeInt, id)
	if err != nil {
		var sqliteErr *sqlite.Error
		if errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			return fmt.Errorf("failed to update delivery driver %d: %w: %w", id, ErrDuplicateDriver, err)
		}
		return fmt.Errorf("failed to update delivery driver %d: %w", id, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("delivery driver %d: %w", id, ErrNotFound)
	}
	return nil
}

// DeleteDeliveryDriver deletes a delivery driver by ID.
func (s *Storage) DeleteDeliveryDriver(ctx context.Context, id int64) error {
	query := `DELETE FROM delivery_drivers WHERE id = ?`
	res, err := s.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete delivery driver %d: %w", id, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("delivery driver %d: %w", id, ErrNotFound)
	}
	return nil
}

func deduplicateAreas(areas []string, items []model.DeliveryRunItem) []string {
	seen := make(map[string]bool)
	var result []string
	for _, a := range areas {
		trimmed := strings.TrimSpace(a)
		if trimmed != "" && !seen[strings.ToLower(trimmed)] {
			seen[strings.ToLower(trimmed)] = true
			result = append(result, trimmed)
		}
	}
	if len(result) == 0 {
		for _, item := range items {
			trimmed := strings.TrimSpace(item.Area)
			if trimmed != "" && !seen[strings.ToLower(trimmed)] {
				seen[strings.ToLower(trimmed)] = true
				result = append(result, trimmed)
			}
		}
	}
	if result == nil {
		result = []string{}
	}
	return result
}

// DeliveryRunFilter specifies filtering criteria for delivery runs.
type DeliveryRunFilter struct {
	DeliveryDate string
	Status       string
	DriverName   string
	Area         string
}

// GetDeliveryRuns returns planned delivery runs matching the filter criteria.
func (s *Storage) GetDeliveryRuns(ctx context.Context, filter DeliveryRunFilter) ([]model.DeliveryRun, error) {
	var conds []string
	var args []any
	if filter.DeliveryDate != "" {
		conds = append(conds, "delivery_date = ?")
		args = append(args, strings.TrimSpace(filter.DeliveryDate))
	}
	if filter.Status != "" {
		conds = append(conds, "UPPER(TRIM(status)) = UPPER(TRIM(?))")
		args = append(args, strings.TrimSpace(filter.Status))
	}
	if filter.DriverName != "" {
		conds = append(conds, "LOWER(driver_name) LIKE ?")
		args = append(args, "%"+strings.ToLower(strings.TrimSpace(filter.DriverName))+"%")
	}
	if filter.Area != "" {
		cleanArea := strings.ToLower(strings.TrimSpace(filter.Area))
		conds = append(conds, "(LOWER(areas) LIKE ? OR id IN (SELECT DISTINCT run_id FROM delivery_run_items WHERE LOWER(area) LIKE ?))")
		args = append(args, "%"+cleanArea+"%", "%"+cleanArea+"%")
	}

	whereClause := ""
	if len(conds) > 0 {
		whereClause = " WHERE " + strings.Join(conds, " AND ")
	}
	query := `
		SELECT id, title, driver_id, driver_name, areas, delivery_date, status, notes, created_at, updated_at
		FROM delivery_runs
		` + whereClause + `
		ORDER BY delivery_date DESC, id DESC
	`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query delivery runs: %w", err)
	}
	defer rows.Close()

	var runs []model.DeliveryRun
	var runIDs []int64
	for rows.Next() {
		var r model.DeliveryRun
		var areasJSON string
		if err := rows.Scan(&r.ID, &r.Title, &r.DriverID, &r.DriverName, &areasJSON, &r.DeliveryDate, &r.Status, &r.Notes, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan delivery run: %w", err)
		}
		if err := json.Unmarshal([]byte(areasJSON), &r.Areas); err != nil || r.Areas == nil {
			r.Areas = []string{}
		}
		r.Items = []model.DeliveryRunItem{}
		runs = append(runs, r)
		runIDs = append(runIDs, r.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error reading delivery runs: %w", err)
	}
	if len(runs) == 0 {
		return []model.DeliveryRun{}, nil
	}

	placeholders := make([]string, len(runIDs))
	idArgs := make([]any, len(runIDs))
	for i, id := range runIDs {
		placeholders[i] = "?"
		idArgs[i] = id
	}
	itemQuery := fmt.Sprintf(`
		SELECT id, run_id, source_key, row_index, order_id, order_number, ecatalog_number,
		       tanggal, customer, area, nama_barang, satuan, jumlah, belum_terkirim,
		       planned_qty, status_order, status_barang, keterangan, catatan, note,
		       picked, picked_at
		FROM delivery_run_items
		WHERE run_id IN (%s)
		ORDER BY id ASC
	`, strings.Join(placeholders, ","))

	itemRows, err := s.db.QueryContext(ctx, itemQuery, idArgs...)
	if err != nil {
		return nil, fmt.Errorf("failed to query delivery run items: %w", err)
	}
	defer itemRows.Close()

	runItemMap := make(map[int64][]model.DeliveryRunItem)
	for itemRows.Next() {
		var it model.DeliveryRunItem
		var pickedInt int
		if err := itemRows.Scan(
			&it.ID, &it.RunID, &it.SourceKey, &it.RowIndex, &it.OrderID, &it.OrderNumber, &it.EcatalogNumber,
			&it.Tanggal, &it.Customer, &it.Area, &it.NamaBarang, &it.Satuan, &it.Jumlah, &it.BelumTerkirim,
			&it.PlannedQty, &it.StatusOrder, &it.StatusBarang, &it.Keterangan, &it.Catatan, &it.Note,
			&pickedInt, &it.PickedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan delivery run item: %w", err)
		}
		it.Picked = pickedInt == 1
		runItemMap[it.RunID] = append(runItemMap[it.RunID], it)
	}
	if err := itemRows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating delivery run items: %w", err)
	}

	for i := range runs {
		if items, ok := runItemMap[runs[i].ID]; ok {
			runs[i].Items = items
			runs[i].TotalItems = len(items)
			pickedCount := 0
			for _, it := range items {
				if it.Picked {
					pickedCount++
				}
			}
			runs[i].PickedItems = pickedCount
		}
	}

	return runs, nil
}

// GetDeliveryRunByID retrieves a single delivery run and its items by ID.
func (s *Storage) GetDeliveryRunByID(ctx context.Context, id int64) (*model.DeliveryRun, error) {
	query := `
		SELECT id, title, driver_id, driver_name, areas, delivery_date, status, notes, created_at, updated_at
		FROM delivery_runs
		WHERE id = ?
	`
	row := s.db.QueryRowContext(ctx, query, id)
	var r model.DeliveryRun
	var areasJSON string
	if err := row.Scan(&r.ID, &r.Title, &r.DriverID, &r.DriverName, &areasJSON, &r.DeliveryDate, &r.Status, &r.Notes, &r.CreatedAt, &r.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("delivery run %d: %w", id, ErrNotFound)
		}
		return nil, fmt.Errorf("failed to scan delivery run %d: %w", id, err)
	}
	if err := json.Unmarshal([]byte(areasJSON), &r.Areas); err != nil || r.Areas == nil {
		r.Areas = []string{}
	}
	r.Items = []model.DeliveryRunItem{}

	itemRows, err := s.db.QueryContext(ctx, `
		SELECT id, run_id, source_key, row_index, order_id, order_number, ecatalog_number,
		       tanggal, customer, area, nama_barang, satuan, jumlah, belum_terkirim,
		       planned_qty, status_order, status_barang, keterangan, catatan, note,
		       picked, picked_at
		FROM delivery_run_items
		WHERE run_id = ?
		ORDER BY id ASC
	`, id)
	if err != nil {
		return nil, fmt.Errorf("failed to query delivery run items: %w", err)
	}
	defer itemRows.Close()

	pickedCount := 0
	for itemRows.Next() {
		var it model.DeliveryRunItem
		var pickedInt int
		if err := itemRows.Scan(
			&it.ID, &it.RunID, &it.SourceKey, &it.RowIndex, &it.OrderID, &it.OrderNumber, &it.EcatalogNumber,
			&it.Tanggal, &it.Customer, &it.Area, &it.NamaBarang, &it.Satuan, &it.Jumlah, &it.BelumTerkirim,
			&it.PlannedQty, &it.StatusOrder, &it.StatusBarang, &it.Keterangan, &it.Catatan, &it.Note,
			&pickedInt, &it.PickedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan delivery run item: %w", err)
		}
		it.Picked = pickedInt == 1
		if it.Picked {
			pickedCount++
		}
		r.Items = append(r.Items, it)
	}
	if err := itemRows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating delivery run items: %w", err)
	}
	r.TotalItems = len(r.Items)
	r.PickedItems = pickedCount
	return &r, nil
}

// CreateDeliveryRun inserts a new delivery run and its items in an atomic transaction.
func (s *Storage) CreateDeliveryRun(ctx context.Context, run model.DeliveryRun) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	status := strings.ToUpper(strings.TrimSpace(run.Status))
	if status == "" {
		status = string(model.RunPlanned)
	}
	areas := deduplicateAreas(run.Areas, run.Items)
	areasJSON, err := json.Marshal(areas)
	if err != nil {
		return 0, fmt.Errorf("failed to marshal areas: %w", err)
	}

	res, err := tx.ExecContext(ctx, `
		INSERT INTO delivery_runs (title, driver_id, driver_name, areas, delivery_date, status, notes)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, strings.TrimSpace(run.Title), run.DriverID, strings.TrimSpace(run.DriverName), string(areasJSON), strings.TrimSpace(run.DeliveryDate), status, strings.TrimSpace(run.Notes))
	if err != nil {
		return 0, fmt.Errorf("failed to insert delivery run: %w", err)
	}
	runID, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("failed to get run insert id: %w", err)
	}

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO delivery_run_items (
			run_id, source_key, row_index, order_id, order_number, ecatalog_number,
			tanggal, customer, area, nama_barang, satuan, jumlah, belum_terkirim,
			planned_qty, status_order, status_barang, keterangan, catatan, note,
			picked, picked_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return 0, fmt.Errorf("failed to prepare delivery run item insert: %w", err)
	}
	defer stmt.Close()

	for _, it := range run.Items {
		sk := it.SourceKey
		if sk == "" {
			sk = model.BuildDeliveryItemSourceKey(it.OrderNumber, it.OrderID, it.Customer, it.NamaBarang, it.RowIndex)
		}
		pickedInt := 0
		if it.Picked {
			pickedInt = 1
		}
		if _, err := stmt.ExecContext(ctx,
			runID, sk, it.RowIndex, it.OrderID, it.OrderNumber, it.EcatalogNumber,
			it.Tanggal, it.Customer, it.Area, it.NamaBarang, it.Satuan, it.Jumlah, it.BelumTerkirim,
			it.PlannedQty, it.StatusOrder, it.StatusBarang, it.Keterangan, it.Catatan, it.Note,
			pickedInt, it.PickedAt,
		); err != nil {
			return 0, fmt.Errorf("failed to insert delivery run item: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("failed to commit delivery run creation: %w", err)
	}
	return runID, nil
}

// UpdateDeliveryRun updates an existing delivery run and replaces its items in an atomic transaction.
// It preserves previous picked statuses for items matching existing source keys.
func (s *Storage) UpdateDeliveryRun(ctx context.Context, id int64, run model.DeliveryRun) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	var existingID int64
	if err := tx.QueryRowContext(ctx, "SELECT id FROM delivery_runs WHERE id = ?", id).Scan(&existingID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("delivery run %d: %w", id, ErrNotFound)
		}
		return fmt.Errorf("failed to check delivery run %d: %w", id, err)
	}

	// Capture existing picked states by SourceKey
	type pickedState struct {
		picked   bool
		pickedAt string
	}
	existingPicked := make(map[string]pickedState)
	rows, err := tx.QueryContext(ctx, "SELECT source_key, picked, picked_at FROM delivery_run_items WHERE run_id = ?", id)
	if err == nil {
		for rows.Next() {
			var sk, pat string
			var pInt int
			if err := rows.Scan(&sk, &pInt, &pat); err == nil && sk != "" {
				existingPicked[sk] = pickedState{picked: pInt == 1, pickedAt: pat}
			}
		}
		rows.Close()
	}

	if _, err := tx.ExecContext(ctx, "DELETE FROM delivery_run_items WHERE run_id = ?", id); err != nil {
		return fmt.Errorf("failed to clear old delivery run items: %w", err)
	}

	areas := deduplicateAreas(run.Areas, run.Items)
	areasJSON, err := json.Marshal(areas)
	if err != nil {
		return fmt.Errorf("failed to marshal areas: %w", err)
	}

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO delivery_run_items (
			run_id, source_key, row_index, order_id, order_number, ecatalog_number,
			tanggal, customer, area, nama_barang, satuan, jumlah, belum_terkirim,
			planned_qty, status_order, status_barang, keterangan, catatan, note,
			picked, picked_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("failed to prepare delivery run item insert: %w", err)
	}
	defer stmt.Close()

	for _, it := range run.Items {
		sk := it.SourceKey
		if sk == "" {
			sk = model.BuildDeliveryItemSourceKey(it.OrderNumber, it.OrderID, it.Customer, it.NamaBarang, it.RowIndex)
		}
		picked := it.Picked
		pickedAt := it.PickedAt
		if !picked {
			if prev, ok := existingPicked[sk]; ok && prev.picked {
				picked = true
				pickedAt = prev.pickedAt
			}
		}
		pickedInt := 0
		if picked {
			pickedInt = 1
		}
		if _, err := stmt.ExecContext(ctx,
			id, sk, it.RowIndex, it.OrderID, it.OrderNumber, it.EcatalogNumber,
			it.Tanggal, it.Customer, it.Area, it.NamaBarang, it.Satuan, it.Jumlah, it.BelumTerkirim,
			it.PlannedQty, it.StatusOrder, it.StatusBarang, it.Keterangan, it.Catatan, it.Note,
			pickedInt, pickedAt,
		); err != nil {
			return fmt.Errorf("failed to insert delivery run item: %w", err)
		}
	}

	status := strings.ToUpper(strings.TrimSpace(run.Status))
	if status == "" {
		status = string(model.RunPlanned)
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE delivery_runs
		SET title = ?, driver_id = ?, driver_name = ?, areas = ?, delivery_date = ?, status = ?, notes = ?, updated_at = datetime('now')
		WHERE id = ?
	`, strings.TrimSpace(run.Title), run.DriverID, strings.TrimSpace(run.DriverName), string(areasJSON), strings.TrimSpace(run.DeliveryDate), status, strings.TrimSpace(run.Notes), id)
	if err != nil {
		return fmt.Errorf("failed to update delivery run: %w", err)
	}
	rowsAff, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rowsAff == 0 {
		return fmt.Errorf("delivery run %d: %w", id, ErrNotFound)
	}

	return tx.Commit()
}

// UpdateDeliveryRunStatus updates the status of an existing delivery run.
func (s *Storage) UpdateDeliveryRunStatus(ctx context.Context, id int64, status string) (*model.DeliveryRun, error) {
	cleanStatus := strings.ToUpper(strings.TrimSpace(status))
	res, err := s.db.ExecContext(ctx, "UPDATE delivery_runs SET status = ?, updated_at = datetime('now') WHERE id = ?", cleanStatus, id)
	if err != nil {
		return nil, fmt.Errorf("failed to update delivery run status: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rows == 0 {
		return nil, fmt.Errorf("delivery run %d: %w", id, ErrNotFound)
	}
	return s.GetDeliveryRunByID(ctx, id)
}

// UpdateDeliveryRunDriver updates the assigned driver for an existing delivery run.
func (s *Storage) UpdateDeliveryRunDriver(ctx context.Context, id int64, driverID int64, driverName string) (*model.DeliveryRun, error) {
	cleanName := strings.TrimSpace(driverName)
	if cleanName == "" {
		cleanName = "Unassigned"
	}
	res, err := s.db.ExecContext(ctx, "UPDATE delivery_runs SET driver_id = ?, driver_name = ?, updated_at = datetime('now') WHERE id = ?", driverID, cleanName, id)
	if err != nil {
		return nil, fmt.Errorf("failed to update delivery run driver: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rows == 0 {
		return nil, fmt.Errorf("delivery run %d: %w", id, ErrNotFound)
	}
	return s.GetDeliveryRunByID(ctx, id)
}

// ToggleDeliveryRunItemPicked toggles the picked status of an item within a delivery run,
// updating picked_at and auto-transitioning the run status (PLANNED -> PICKING -> READY) if applicable.
func (s *Storage) ToggleDeliveryRunItemPicked(ctx context.Context, runID, itemID int64, picked bool) (*model.DeliveryRun, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	pickedInt := 0
	pickedAt := ""
	if picked {
		pickedInt = 1
		pickedAt = time.Now().UTC().Format(time.RFC3339)
	}

	res, err := tx.ExecContext(ctx, `
		UPDATE delivery_run_items
		SET picked = ?, picked_at = ?
		WHERE id = ? AND run_id = ?
	`, pickedInt, pickedAt, itemID, runID)
	if err != nil {
		return nil, fmt.Errorf("failed to update picked item: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rows == 0 {
		return nil, fmt.Errorf("delivery run item %d in run %d: %w", itemID, runID, ErrNotFound)
	}

	var totalCount, pickedCount int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(CASE WHEN picked = 1 THEN 1 ELSE 0 END), 0)
		FROM delivery_run_items
		WHERE run_id = ?
	`, runID).Scan(&totalCount, &pickedCount); err != nil {
		return nil, fmt.Errorf("failed to count picked items: %w", err)
	}

	var currentStatus string
	if err := tx.QueryRowContext(ctx, "SELECT status FROM delivery_runs WHERE id = ?", runID).Scan(&currentStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("delivery run %d: %w", runID, ErrNotFound)
		}
		return nil, fmt.Errorf("failed to scan current status: %w", err)
	}

	currentUpper := model.DeliveryRunStatus(strings.ToUpper(strings.TrimSpace(currentStatus)))
	if currentUpper == model.RunPlanned || currentUpper == model.RunPicking || currentUpper == model.RunReady {
		newStatus := currentUpper
		if totalCount > 0 && pickedCount == totalCount {
			newStatus = model.RunReady
		} else if pickedCount > 0 && pickedCount < totalCount {
			newStatus = model.RunPicking
		} else if pickedCount == 0 {
			newStatus = model.RunPlanned
		}
		if newStatus != currentUpper {
			if _, err := tx.ExecContext(ctx, "UPDATE delivery_runs SET status = ?, updated_at = datetime('now') WHERE id = ?", string(newStatus), runID); err != nil {
				return nil, fmt.Errorf("failed to auto-update run status: %w", err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit picked item toggle: %w", err)
	}
	return s.GetDeliveryRunByID(ctx, runID)
}

// DeleteDeliveryRun deletes a delivery run and its associated items.
func (s *Storage) DeleteDeliveryRun(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "DELETE FROM delivery_run_items WHERE run_id = ?", id); err != nil {
		return fmt.Errorf("failed to delete delivery run items: %w", err)
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM delivery_runs WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("failed to delete delivery run %d: %w", id, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("delivery run %d: %w", id, ErrNotFound)
	}
	return tx.Commit()
}

// DataloggerSessionFilter specifies optional inclusive overlap date bounds, search, and pagination.
type DataloggerSessionFilter struct {
	From   string // Inclusive overlap start bound (YYYY-MM-DD or RFC3339)
	To     string // Inclusive overlap end bound (YYYY-MM-DD or RFC3339)
	Query  string // Substring match on name, device_model, serial_number
	Limit  int    // <= 0 returns all matching rows
	Offset int    // >= 0
}

func parseDataloggerBound(raw string, endOfDay bool) (time.Time, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, false, nil
	}
	if len(trimmed) == 10 {
		d, err := time.Parse("2006-01-02", trimmed)
		if err != nil {
			return time.Time{}, false, &ValidationError{Message: fmt.Sprintf("invalid date %q: expected YYYY-MM-DD or RFC3339", trimmed)}
		}
		if endOfDay {
			return time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 59, 999999999, time.UTC), true, nil
		}
		return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC), true, nil
	}
	t, err := time.Parse(time.RFC3339Nano, trimmed)
	if err != nil {
		return time.Time{}, false, &ValidationError{Message: fmt.Sprintf("invalid timestamp %q: expected YYYY-MM-DD or RFC3339", trimmed)}
	}
	return t.UTC(), true, nil
}

// QueryDataloggerSessions returns stored datalogger sessions matching inclusive date overlap,
// optional text search, and limit/offset pagination, along with the total matching count.
func (s *Storage) QueryDataloggerSessions(ctx context.Context, filter DataloggerSessionFilter) ([]model.DataloggerSession, int, error) {
	fromBound, hasFrom, err := parseDataloggerBound(filter.From, false)
	if err != nil {
		return nil, 0, err
	}
	toBound, hasTo, err := parseDataloggerBound(filter.To, true)
	if err != nil {
		return nil, 0, err
	}
	if hasFrom && hasTo && fromBound.After(toBound) {
		return nil, 0, &ValidationError{Message: "from date cannot be after to date"}
	}
	if filter.Offset < 0 {
		return nil, 0, &ValidationError{Message: "offset cannot be negative"}
	}

	q := strings.TrimSpace(filter.Query)
	var rows *sql.Rows
	if q != "" {
		like := "%" + strings.ToLower(q) + "%"
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, name, device_model, serial_number, record_count, start_time, end_time,
			       temp_min, temp_max, has_humidity, created_at
			FROM datalogger_sessions
			WHERE LOWER(name) LIKE ? OR LOWER(device_model) LIKE ? OR LOWER(serial_number) LIKE ?
			ORDER BY created_at DESC, id DESC
		`, like, like, like)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, name, device_model, serial_number, record_count, start_time, end_time,
			       temp_min, temp_max, has_humidity, created_at
			FROM datalogger_sessions
			ORDER BY created_at DESC, id DESC
		`)
	}
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query datalogger sessions: %w", err)
	}
	defer rows.Close()

	matched := []model.DataloggerSession{}
	for rows.Next() {
		var sess model.DataloggerSession
		var hasHum int
		if err := rows.Scan(
			&sess.ID, &sess.Name, &sess.DeviceModel, &sess.SerialNumber,
			&sess.RecordCount, &sess.StartTime, &sess.EndTime,
			&sess.TempMin, &sess.TempMax, &hasHum, &sess.CreatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("failed to scan datalogger session: %w", err)
		}
		sess.HasHumidity = hasHum != 0

		if hasFrom || hasTo {
			sessStart, errStart := time.Parse(time.RFC3339Nano, strings.TrimSpace(sess.StartTime))
			sessEnd, errEnd := time.Parse(time.RFC3339Nano, strings.TrimSpace(sess.EndTime))
			if errStart != nil || errEnd != nil {
				continue
			}
			sessStart = sessStart.UTC()
			sessEnd = sessEnd.UTC()
			if hasFrom && sessEnd.Before(fromBound) {
				continue
			}
			if hasTo && sessStart.After(toBound) {
				continue
			}
		}

		matched = append(matched, sess)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("error iterating datalogger sessions: %w", err)
	}

	total := len(matched)
	if filter.Offset >= total {
		return []model.DataloggerSession{}, total, nil
	}
	end := total
	if filter.Limit > 0 && filter.Offset+filter.Limit < end {
		end = filter.Offset + filter.Limit
	}
	return matched[filter.Offset:end], total, nil
}

// GetDataloggerSessions returns all stored datalogger sessions ordered by creation time descending.
func (s *Storage) GetDataloggerSessions(ctx context.Context) ([]model.DataloggerSession, error) {
	sessions, _, err := s.QueryDataloggerSessions(ctx, DataloggerSessionFilter{})
	return sessions, err
}

// GetDataloggerSession returns a single datalogger session by ID.
func (s *Storage) GetDataloggerSession(ctx context.Context, id int64) (*model.DataloggerSession, error) {
	var sess model.DataloggerSession
	var hasHum int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, device_model, serial_number, record_count, start_time, end_time,
		       temp_min, temp_max, has_humidity, created_at
		FROM datalogger_sessions
		WHERE id = ?
	`, id).Scan(
		&sess.ID, &sess.Name, &sess.DeviceModel, &sess.SerialNumber,
		&sess.RecordCount, &sess.StartTime, &sess.EndTime,
		&sess.TempMin, &sess.TempMax, &hasHum, &sess.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("datalogger session %d: %w: %w", id, ErrNotFound, err)
		}
		return nil, fmt.Errorf("failed to get datalogger session %d: %w", id, err)
	}
	sess.HasHumidity = hasHum != 0
	return &sess, nil
}

// GetDataloggerRecords returns all records for a datalogger session ordered by timestamp ascending.
func (s *Storage) GetDataloggerRecords(ctx context.Context, sessionID int64) ([]model.DataloggerRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, session_id, timestamp, temperature, humidity, flags
		FROM datalogger_records
		WHERE session_id = ?
		ORDER BY timestamp ASC, id ASC
	`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("failed to query datalogger records: %w", err)
	}
	defer rows.Close()

	records := []model.DataloggerRecord{}
	for rows.Next() {
		var rec model.DataloggerRecord
		var hum sql.NullFloat64
		if err := rows.Scan(&rec.ID, &rec.SessionID, &rec.Timestamp, &rec.Temperature, &hum, &rec.Flags); err != nil {
			return nil, fmt.Errorf("failed to scan datalogger record: %w", err)
		}
		if hum.Valid {
			v := hum.Float64
			rec.Humidity = &v
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating datalogger records: %w", err)
	}
	return records, nil
}

// GetDataloggerRecordsBatch returns records grouped by session ID for multiple sessions.
func (s *Storage) GetDataloggerRecordsBatch(ctx context.Context, sessionIDs []int64) (map[int64][]model.DataloggerRecord, error) {
	result := make(map[int64][]model.DataloggerRecord, len(sessionIDs))
	uniqueIDs := make([]int64, 0, len(sessionIDs))
	seen := make(map[int64]struct{}, len(sessionIDs))
	for _, id := range sessionIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			uniqueIDs = append(uniqueIDs, id)
			result[id] = []model.DataloggerRecord{}
		}
	}
	if len(uniqueIDs) == 0 {
		return result, nil
	}

	placeholders := make([]string, len(uniqueIDs))
	args := make([]any, len(uniqueIDs))
	for i, id := range uniqueIDs {
		placeholders[i] = "?"
		args[i] = id
	}

	query := fmt.Sprintf(`
		SELECT id, session_id, timestamp, temperature, humidity, flags
		FROM datalogger_records
		WHERE session_id IN (%s)
		ORDER BY session_id ASC, timestamp ASC, id ASC
	`, strings.Join(placeholders, ","))

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query datalogger records batch: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var rec model.DataloggerRecord
		var hum sql.NullFloat64
		if err := rows.Scan(&rec.ID, &rec.SessionID, &rec.Timestamp, &rec.Temperature, &hum, &rec.Flags); err != nil {
			return nil, fmt.Errorf("failed to scan datalogger record: %w", err)
		}
		if hum.Valid {
			v := hum.Float64
			rec.Humidity = &v
		}
		result[rec.SessionID] = append(result[rec.SessionID], rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating datalogger records batch: %w", err)
	}
	return result, nil
}

// CreateDataloggerSession persists a new datalogger session and its records atomically.
// Computed summary metadata (record_count, start_time, end_time, temp_min, temp_max, has_humidity)
// is calculated from records and written back onto session.
func (s *Storage) CreateDataloggerSession(ctx context.Context, session *model.DataloggerSession, records []model.DataloggerRecord) (int64, error) {
	if session == nil {
		return 0, &ValidationError{Message: "session is required"}
	}
	name := strings.TrimSpace(session.Name)
	if name == "" {
		return 0, &ValidationError{Message: "session name cannot be empty"}
	}
	session.Name = name
	session.DeviceModel = strings.TrimSpace(session.DeviceModel)
	session.SerialNumber = strings.TrimSpace(session.SerialNumber)
	session.RecordCount = len(records)
	session.StartTime = ""
	session.EndTime = ""
	session.TempMin = 0
	session.TempMax = 0
	session.HasHumidity = false

	var minParsed, maxParsed time.Time
	hasParsedTime := false
	for i, rec := range records {
		ts := strings.TrimSpace(rec.Timestamp)
		if i == 0 {
			session.TempMin = rec.Temperature
			session.TempMax = rec.Temperature
			session.StartTime = ts
			session.EndTime = ts
			if parsed, err := time.Parse(time.RFC3339Nano, ts); err == nil {
				minParsed, maxParsed = parsed, parsed
				hasParsedTime = true
			}
		} else {
			if rec.Temperature < session.TempMin {
				session.TempMin = rec.Temperature
			}
			if rec.Temperature > session.TempMax {
				session.TempMax = rec.Temperature
			}
			if parsed, err := time.Parse(time.RFC3339Nano, ts); err == nil && hasParsedTime {
				if parsed.Before(minParsed) {
					minParsed = parsed
					session.StartTime = ts
				}
				if parsed.After(maxParsed) {
					maxParsed = parsed
					session.EndTime = ts
				}
			} else {
				hasParsedTime = false
				if ts < session.StartTime {
					session.StartTime = ts
				}
				if ts > session.EndTime {
					session.EndTime = ts
				}
			}
		}
		if rec.Humidity != nil {
			session.HasHumidity = true
		}
	}

	hasHumInt := 0
	if session.HasHumidity {
		hasHumInt = 1
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to begin datalogger session transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		INSERT INTO datalogger_sessions (
			name, device_model, serial_number, record_count, start_time, end_time,
			temp_min, temp_max, has_humidity
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, session.Name, session.DeviceModel, session.SerialNumber, session.RecordCount,
		session.StartTime, session.EndTime, session.TempMin, session.TempMax, hasHumInt)
	if err != nil {
		return 0, fmt.Errorf("failed to insert datalogger session: %w", err)
	}
	sessionID, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("failed to get datalogger session id: %w", err)
	}

	if len(records) > 0 {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO datalogger_records (session_id, timestamp, temperature, humidity, flags)
			VALUES (?, ?, ?, ?, ?)
		`)
		if err != nil {
			return 0, fmt.Errorf("failed to prepare datalogger record insert: %w", err)
		}
		defer stmt.Close()

		for _, rec := range records {
			var hum any
			if rec.Humidity != nil {
				hum = *rec.Humidity
			}
			if _, err := stmt.ExecContext(ctx, sessionID, strings.TrimSpace(rec.Timestamp), rec.Temperature, hum, rec.Flags); err != nil {
				return 0, fmt.Errorf("failed to insert datalogger record: %w", err)
			}
		}
	}

	var createdAt string
	if err := tx.QueryRowContext(ctx, "SELECT created_at FROM datalogger_sessions WHERE id = ?", sessionID).Scan(&createdAt); err != nil {
		return 0, fmt.Errorf("failed to fetch datalogger session created_at: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("failed to commit datalogger session: %w", err)
	}

	session.ID = sessionID
	session.CreatedAt = createdAt
	return sessionID, nil
}

// DeleteDataloggerSession deletes a datalogger session and all its records in a transaction.
func (s *Storage) DeleteDataloggerSession(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, "DELETE FROM datalogger_records WHERE session_id = ?", id); err != nil {
		return fmt.Errorf("failed to delete datalogger records for session %d: %w", id, err)
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM datalogger_sessions WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("failed to delete datalogger session %d: %w", id, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("datalogger session %d: %w", id, ErrNotFound)
	}
	return tx.Commit()
}

// RenameDataloggerSession updates a datalogger session's display name.
func (s *Storage) RenameDataloggerSession(ctx context.Context, id int64, name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return &ValidationError{Message: "session name cannot be empty"}
	}
	res, err := s.db.ExecContext(ctx, "UPDATE datalogger_sessions SET name = ? WHERE id = ?", trimmed, id)
	if err != nil {
		return fmt.Errorf("failed to rename datalogger session %d: %w", id, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("datalogger session %d: %w", id, ErrNotFound)
	}
	return nil
}

func isPrintableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// ValidateAndCanonicalizeDataloggerConfig validates a DataloggerConfiguration and canonicalizes inactive mode fields.
func ValidateAndCanonicalizeDataloggerConfig(cfg *model.DataloggerConfiguration) error {
	if cfg == nil {
		return &ValidationError{Message: "config is required"}
	}
	if cfg.IntervalSeconds < 10 || cfg.IntervalSeconds > 655350 || cfg.IntervalSeconds%10 != 0 {
		return &ValidationError{Message: "interval_seconds must be between 10 and 655350 and divisible by 10"}
	}
	if cfg.DurationSeconds != nil {
		if *cfg.DurationSeconds <= 0 || *cfg.DurationSeconds > 9007199254740991 {
			return &ValidationError{Message: "duration_seconds must be a positive integer <= 9007199254740991"}
		}
	}
	mode := model.DataloggerStartMode(cfg.StartMode)
	switch mode {
	case model.DataloggerStartModeImmediate, model.DataloggerStartModeManual, model.DataloggerStartModeTimer:
	default:
		return &ValidationError{Message: "start_mode must be immediate, manual, or timer"}
	}
	if cfg.StartDelaySeconds < 0 || cfg.StartDelaySeconds > 655350 || cfg.StartDelaySeconds%10 != 0 {
		return &ValidationError{Message: "start_delay_seconds must be between 0 and 655350 and divisible by 10"}
	}
	if mode != model.DataloggerStartModeManual {
		cfg.StartDelaySeconds = 0
	}
	if mode == model.DataloggerStartModeTimer {
		if cfg.ScheduledStartLocal == nil || *cfg.ScheduledStartLocal == "" {
			return &ValidationError{Message: "scheduled_start_local is required when start_mode is timer"}
		}
		rawSched := *cfg.ScheduledStartLocal
		if len(rawSched) != len("2006-01-02T15:04:05") {
			return &ValidationError{Message: "scheduled_start_local must be in YYYY-MM-DDTHH:mm:ss format"}
		}
		parsed, err := time.Parse("2006-01-02T15:04:05", rawSched)
		if err != nil || parsed.Format("2006-01-02T15:04:05") != rawSched {
			return &ValidationError{Message: "scheduled_start_local must be a valid calendar timestamp in YYYY-MM-DDTHH:mm:ss format"}
		}
		if parsed.Year() < 2000 || parsed.Year() > 2099 {
			return &ValidationError{Message: "scheduled_start_local year must be between 2000 and 2099"}
		}
	} else {
		cfg.ScheduledStartLocal = nil
	}
	if len(cfg.TripNumber) > 13 {
		return &ValidationError{Message: "trip_number must be at most 13 printable ASCII characters"}
	}
	if !isPrintableASCII(cfg.TripNumber) {
		return &ValidationError{Message: "trip_number must contain only printable ASCII characters"}
	}
	if len(cfg.TripDescription) > 100 {
		return &ValidationError{Message: "trip_description must be at most 100 printable ASCII characters"}
	}
	if !isPrintableASCII(cfg.TripDescription) {
		return &ValidationError{Message: "trip_description must contain only printable ASCII characters"}
	}
	return nil
}

var requiredDataloggerConfigKeys = []string{
	"interval_seconds",
	"duration_seconds",
	"start_mode",
	"start_delay_seconds",
	"scheduled_start_local",
	"trip_number",
	"trip_description",
}

// ParseStrictDataloggerConfigJSON decodes a complete DataloggerConfiguration JSON object,
// rejecting missing fields, unknown fields, null non-nullable fields, or invalid values.
func ParseStrictDataloggerConfigJSON(raw []byte) (model.DataloggerConfiguration, error) {
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		return model.DataloggerConfiguration{}, &ValidationError{Message: fmt.Sprintf("invalid config json: %v", err)}
	}
	if rawMap == nil {
		return model.DataloggerConfiguration{}, &ValidationError{Message: "config must be a JSON object"}
	}
	for _, key := range requiredDataloggerConfigKeys {
		val, ok := rawMap[key]
		if !ok {
			return model.DataloggerConfiguration{}, &ValidationError{Message: fmt.Sprintf("config.%s is required", key)}
		}
		if key != "duration_seconds" && key != "scheduled_start_local" && strings.TrimSpace(string(val)) == "null" {
			return model.DataloggerConfiguration{}, &ValidationError{Message: fmt.Sprintf("config.%s cannot be null", key)}
		}
	}
	if len(rawMap) != len(requiredDataloggerConfigKeys) {
		return model.DataloggerConfiguration{}, &ValidationError{Message: "config contains unsupported fields"}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var cfg model.DataloggerConfiguration
	if err := dec.Decode(&cfg); err != nil {
		return model.DataloggerConfiguration{}, &ValidationError{Message: fmt.Sprintf("invalid config fields: %v", err)}
	}
	if err := ValidateAndCanonicalizeDataloggerConfig(&cfg); err != nil {
		return model.DataloggerConfiguration{}, err
	}
	return cfg, nil
}

func validateAndEncodeDataloggerProfile(profile *model.DataloggerProfile) (string, error) {
	profile.Name = strings.TrimSpace(profile.Name)
	if profile.Name == "" {
		return "", &ValidationError{Message: "profile name cannot be empty"}
	}
	if err := ValidateAndCanonicalizeDataloggerConfig(&profile.Config); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(profile.Config)
	if err != nil {
		return "", fmt.Errorf("failed to marshal datalogger profile config: %w", err)
	}
	return string(encoded), nil
}

// GetDataloggerProfiles lists saved datalogger configuration profiles ordered by name case-insensitively.
func (s *Storage) GetDataloggerProfiles(ctx context.Context) ([]model.DataloggerProfile, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, config_json, created_at, updated_at
		FROM datalogger_profiles
		ORDER BY name COLLATE NOCASE
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to query datalogger profiles: %w", err)
	}
	defer rows.Close()

	profiles := make([]model.DataloggerProfile, 0)
	for rows.Next() {
		var p model.DataloggerProfile
		var rawConfig string
		if err := rows.Scan(&p.ID, &p.Name, &rawConfig, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan datalogger profile: %w", err)
		}
		cfg, err := ParseStrictDataloggerConfigJSON([]byte(rawConfig))
		if err != nil {
			return nil, fmt.Errorf("failed to decode datalogger profile %d config: %w", p.ID, err)
		}
		p.Config = cfg
		profiles = append(profiles, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate datalogger profiles: %w", err)
	}
	return profiles, nil
}

// CreateDataloggerProfile validates and stores a new datalogger configuration profile.
func (s *Storage) CreateDataloggerProfile(ctx context.Context, profile model.DataloggerProfile) (int64, error) {
	configJSON, err := validateAndEncodeDataloggerProfile(&profile)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO datalogger_profiles (name, config_json) VALUES (?, ?)`,
		profile.Name, configJSON,
	)
	if err != nil {
		var sqliteErr *sqlite.Error
		if errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			return 0, fmt.Errorf("failed to insert datalogger profile: %w: %w", &ValidationError{Message: "profile name already exists"}, err)
		}
		return 0, fmt.Errorf("failed to insert datalogger profile: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("failed to get datalogger profile ID: %w", err)
	}
	return id, nil
}

// UpdateDataloggerProfile validates and updates an existing datalogger configuration profile.
func (s *Storage) UpdateDataloggerProfile(ctx context.Context, id int64, profile model.DataloggerProfile) error {
	configJSON, err := validateAndEncodeDataloggerProfile(&profile)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE datalogger_profiles
		SET name = ?, config_json = ?, updated_at = datetime('now')
		WHERE id = ?
	`, profile.Name, configJSON, id)
	if err != nil {
		var sqliteErr *sqlite.Error
		if errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			return fmt.Errorf("failed to update datalogger profile %d: %w: %w", id, &ValidationError{Message: "profile name already exists"}, err)
		}
		return fmt.Errorf("failed to update datalogger profile %d: %w", id, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get datalogger profile rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("datalogger profile %d: %w", id, ErrNotFound)
	}
	return nil
}

// DeleteDataloggerProfile deletes a datalogger configuration profile by ID.
func (s *Storage) DeleteDataloggerProfile(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM datalogger_profiles WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("failed to delete datalogger profile %d: %w", id, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get datalogger profile rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("datalogger profile %d: %w", id, ErrNotFound)
	}
	return nil
}
