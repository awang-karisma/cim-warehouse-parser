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

	CREATE INDEX IF NOT EXISTS idx_items_order_id ON items(order_id);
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
