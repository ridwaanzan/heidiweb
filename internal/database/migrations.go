package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"database-manager/internal/auth"
)

// RunMigrations creates the required tables in app.db and seeds demo data on first run.
func (a *AppDB) RunMigrations(demoDBPath string) error {
	schemaSQL := `
CREATE TABLE IF NOT EXISTS saved_connections (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	group_name TEXT NOT NULL DEFAULT 'Local Development',
	color_tag TEXT NOT NULL DEFAULT 'emerald',
	db_type TEXT NOT NULL,
	host TEXT NOT NULL DEFAULT '',
	port INTEGER NOT NULL DEFAULT 0,
	username TEXT NOT NULL DEFAULT '',
	encrypted_password TEXT NOT NULL DEFAULT '',
	database_name TEXT NOT NULL DEFAULT '',
	service_name TEXT NOT NULL DEFAULT '',
	oracle_connect_mode TEXT NOT NULL DEFAULT 'service',
	file_path TEXT NOT NULL DEFAULT '',
	connection_uri TEXT NOT NULL DEFAULT '',
	ssl_config_json TEXT NOT NULL DEFAULT '{}',
	ssh_config_json TEXT NOT NULL DEFAULT '{}',
	is_read_only INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS query_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	connection_id TEXT NOT NULL,
	database_name TEXT NOT NULL DEFAULT '',
	query_text TEXT NOT NULL,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'OK',
	error_message TEXT NOT NULL DEFAULT '',
	executed_at DATETIME NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_query_history_conn ON query_history(connection_id, executed_at DESC);

CREATE TABLE IF NOT EXISTS saved_snippets (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	db_type TEXT NOT NULL DEFAULT 'all',
	query_text TEXT NOT NULL,
	created_at DATETIME NOT NULL
);

-- =========================================================================
-- AUTHENTICATION, RBAC & ENTERPRISE SECURITY SCHEMA (SQLite app.db)
-- =========================================================================

CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	email TEXT UNIQUE NOT NULL,
	username TEXT UNIQUE NOT NULL,
	password_hash TEXT NOT NULL,
	full_name TEXT NOT NULL,
	avatar_url TEXT DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	is_superadmin BOOLEAN DEFAULT 0,
	mfa_enabled BOOLEAN DEFAULT 0,
	mfa_secret TEXT DEFAULT '',
	mfa_backup_codes TEXT DEFAULT '',
	failed_login_attempts INTEGER DEFAULT 0,
	locked_until DATETIME DEFAULT NULL,
	last_login_at DATETIME DEFAULT NULL,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS roles (
	id TEXT PRIMARY KEY,
	name TEXT UNIQUE NOT NULL,
	slug TEXT UNIQUE NOT NULL,
	description TEXT,
	is_system BOOLEAN DEFAULT 0,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS permissions (
	id TEXT PRIMARY KEY,
	code TEXT UNIQUE NOT NULL,
	category TEXT NOT NULL,
	description TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS role_permissions (
	role_id TEXT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
	permission_id TEXT NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
	PRIMARY KEY (role_id, permission_id)
);

CREATE TABLE IF NOT EXISTS user_roles (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	role_id TEXT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
	assigned_by TEXT REFERENCES users(id),
	assigned_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (user_id, role_id)
);

CREATE TABLE IF NOT EXISTS user_sessions (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	session_token_hash TEXT UNIQUE NOT NULL,
	ip_address TEXT DEFAULT '',
	user_agent TEXT DEFAULT '',
	is_mfa_verified BOOLEAN DEFAULT 0,
	expires_at DATETIME NOT NULL,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	last_active_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS connection_acls (
	id TEXT PRIMARY KEY,
	connection_id TEXT NOT NULL REFERENCES saved_connections(id) ON DELETE CASCADE,
	grantee_type TEXT NOT NULL,
	grantee_id TEXT NOT NULL,
	can_view BOOLEAN DEFAULT 1,
	can_read BOOLEAN DEFAULT 1,
	can_write BOOLEAN DEFAULT 0,
	can_alter_ddl BOOLEAN DEFAULT 0,
	can_export BOOLEAN DEFAULT 0,
	can_execute_raw BOOLEAN DEFAULT 0,
	max_row_limit INTEGER DEFAULT 1000,
	query_timeout_seconds INTEGER DEFAULT 30,
	created_by TEXT REFERENCES users(id),
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	UNIQUE (connection_id, grantee_type, grantee_id)
);

CREATE TABLE IF NOT EXISTS access_requests (
	id TEXT PRIMARY KEY,
	ticket_reference TEXT DEFAULT '',
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	connection_id TEXT NOT NULL REFERENCES saved_connections(id) ON DELETE CASCADE,
	requested_privilege TEXT NOT NULL,
	justification TEXT NOT NULL,
	duration_minutes INTEGER NOT NULL,
	status TEXT NOT NULL DEFAULT 'pending',
	approved_by TEXT REFERENCES users(id),
	approved_at DATETIME DEFAULT NULL,
	starts_at DATETIME DEFAULT NULL,
	expires_at DATETIME DEFAULT NULL,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS query_approvals (
	id TEXT PRIMARY KEY,
	request_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	connection_id TEXT NOT NULL REFERENCES saved_connections(id) ON DELETE CASCADE,
	sql_text TEXT NOT NULL,
	query_hash TEXT NOT NULL,
	risk_level TEXT NOT NULL,
	risk_reason TEXT DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	reviewed_by TEXT REFERENCES users(id),
	reviewed_at DATETIME DEFAULT NULL,
	executed_at DATETIME DEFAULT NULL,
	execution_result_json TEXT DEFAULT '',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS data_masking_rules (
	id TEXT PRIMARY KEY,
	connection_id TEXT REFERENCES saved_connections(id) ON DELETE CASCADE,
	schema_pattern TEXT DEFAULT '*',
	table_pattern TEXT DEFAULT '*',
	column_pattern TEXT NOT NULL,
	masking_type TEXT NOT NULL,
	exempt_roles TEXT DEFAULT '["role_superadmin","role_dba"]',
	is_active BOOLEAN DEFAULT 1,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	log_id TEXT UNIQUE NOT NULL,
	prev_hash TEXT NOT NULL,
	curr_hash TEXT NOT NULL,
	event_timestamp DATETIME DEFAULT CURRENT_TIMESTAMP,
	user_id TEXT,
	username TEXT DEFAULT '',
	client_ip TEXT DEFAULT '',
	user_agent TEXT DEFAULT '',
	action TEXT NOT NULL,
	resource_type TEXT NOT NULL,
	resource_id TEXT DEFAULT '',
	details_json TEXT DEFAULT '{}',
	status TEXT NOT NULL,
	execution_time_ms INTEGER DEFAULT 0
);
`
	if _, err := a.DB.Exec(schemaSQL); err != nil {
		return fmt.Errorf("execute app migrations: %w", err)
	}

	if err := a.seedAuthAndRBAC(); err != nil {
		return fmt.Errorf("seed auth & rbac: %w", err)
	}

	if demoDBPath != "" {
		if err := seedDemoDatabase(demoDBPath); err != nil {
			return fmt.Errorf("seed demo database: %w", err)
		}
		if err := a.seedDefaultConnectionsAndSnippets(demoDBPath); err != nil {
			return fmt.Errorf("seed default connections: %w", err)
		}
	}

	return nil
}

func (a *AppDB) seedAuthAndRBAC() error {
	// 1. Seed Roles
	var roleCount int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM roles`).Scan(&roleCount); err != nil {
		return err
	}
	if roleCount == 0 {
		roles := []struct {
			ID, Name, Slug, Desc string
			IsSystem             bool
		}{
			{"role_superadmin", "Super Administrator", "superadmin", "Akses mutlak ke seluruh sistem dan manajemen user", true},
			{"role_dba", "Database Administrator", "dba", "Manajemen koneksi database, approval query berisiko, setting DDM", true},
			{"role_developer", "Developer / Engineer", "developer", "Akses baca-tulis penuh di Dev/Staging, read-only di Prod", true},
			{"role_analyst", "Data Analyst / BI", "analyst", "Akses query SELECT dan ekspor data dengan penyamaran PII", true},
			{"role_auditor", "Security / Compliance Auditor", "auditor", "Akses read-only ke log audit dan riwayat query", true},
		}

		for _, r := range roles {
			_, err := a.DB.Exec(`INSERT INTO roles (id, name, slug, description, is_system, created_at) VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
				r.ID, r.Name, r.Slug, r.Desc, r.IsSystem)
			if err != nil {
				return fmt.Errorf("seed role %s: %w", r.ID, err)
			}
		}
	}

	// 2. Seed Permissions
	var permCount int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM permissions`).Scan(&permCount); err != nil {
		return err
	}
	if permCount == 0 {
		perms := []struct {
			ID, Code, Category, Desc string
		}{
			{"perm_user_manage", "system:manage_users", "system", "Mengelola pengguna dan persetujuan registrasi"},
			{"perm_role_manage", "system:manage_roles", "system", "Mengelola peran sistem dan matriks hak akses"},
			{"perm_audit_view", "system:view_audit_logs", "system", "Melihat log audit keamanan dan riwayat sistem"},
			{"perm_audit_verify", "system:verify_audit_chain", "system", "Memverifikasi rantai integritas audit log"},
			{"perm_conn_create", "connection:create", "connection", "Menambah koneksi database baru"},
			{"perm_conn_edit", "connection:edit_global", "connection", "Mengedit konfigurasi koneksi database"},
			{"perm_conn_acl", "connection:assign_acl", "connection", "Mengatur hak akses pengguna pada koneksi"},
			{"perm_conn_jit", "connection:request_jit", "connection", "Mengajukan akses darurat sementara (Break-Glass)"},
			{"perm_query_dev", "query:execute_dev", "query", "Mengeksekusi query pada database Development"},
			{"perm_query_prod_read", "query:execute_prod_read", "query", "Mengeksekusi query SELECT pada database Production"},
			{"perm_query_prod_write", "query:execute_prod_write", "query", "Mengeksekusi query INSERT/UPDATE/DELETE di Production"},
			{"perm_query_ddl", "query:execute_ddl", "query", "Mengeksekusi perintah skema DDL CREATE/ALTER/DROP"},
			{"perm_query_approve", "query:approve_request", "query", "Menyetujui permintaan query Maker-Checker"},
			{"perm_data_export", "data:export_csv_excel", "data_export", "Mengekspor data ke file CSV, Excel, atau JSON"},
			{"perm_data_unmasked", "data:view_unmasked_pii", "security", "Melihat data sensitif PII tanpa sensor/masking"},
		}

		for _, p := range perms {
			_, err := a.DB.Exec(`INSERT INTO permissions (id, code, category, description) VALUES (?, ?, ?, ?)`,
				p.ID, p.Code, p.Category, p.Desc)
			if err != nil {
				return fmt.Errorf("seed perm %s: %w", p.ID, err)
			}
		}

		// 3. Map Role Permissions
		rolePerms := map[string][]string{
			"role_superadmin": {
				"perm_user_manage", "perm_role_manage", "perm_audit_view", "perm_audit_verify",
				"perm_conn_create", "perm_conn_edit", "perm_conn_acl", "perm_conn_jit",
				"perm_query_dev", "perm_query_prod_read", "perm_query_prod_write", "perm_query_ddl",
				"perm_query_approve", "perm_data_export", "perm_data_unmasked",
			},
			"role_dba": {
				"perm_audit_view", "perm_conn_create", "perm_conn_edit", "perm_conn_acl",
				"perm_conn_jit", "perm_query_dev", "perm_query_prod_read", "perm_query_prod_write",
				"perm_query_ddl", "perm_query_approve", "perm_data_export", "perm_data_unmasked",
			},
			"role_developer": {
				"perm_conn_jit", "perm_query_dev", "perm_query_prod_read", "perm_data_export",
			},
			"role_analyst": {
				"perm_query_dev", "perm_query_prod_read", "perm_data_export",
			},
			"role_auditor": {
				"perm_audit_view", "perm_audit_verify",
			},
		}

		for roleID, pIDs := range rolePerms {
			for _, pID := range pIDs {
				_, _ = a.DB.Exec(`INSERT OR IGNORE INTO role_permissions (role_id, permission_id) VALUES (?, ?)`, roleID, pID)
			}
		}
	}

	// 4. Seed Default SuperAdmin User (admin / admin12345)
	var userCount int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&userCount); err != nil {
		return err
	}
	if userCount == 0 {
		hashedPassword, err := auth.HashPassword("admin12345")
		if err != nil {
			return fmt.Errorf("hash default admin password: %w", err)
		}

		adminID := "usr_superadmin_01"
		now := time.Now().UTC()
		_, err = a.DB.Exec(`
INSERT INTO users (
	id, email, username, password_hash, full_name, avatar_url,
	status, is_superadmin, mfa_enabled, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, 'active', 1, 0, ?, ?)`,
			adminID, "admin@heidiweb.local", "admin", hashedPassword, "System Administrator", "", now, now)
		if err != nil {
			return fmt.Errorf("seed superadmin user: %w", err)
		}

		// Assign superadmin role
		_, err = a.DB.Exec(`INSERT OR IGNORE INTO user_roles (user_id, role_id, assigned_by, assigned_at) VALUES (?, ?, ?, ?)`,
			adminID, "role_superadmin", adminID, now)
		if err != nil {
			return fmt.Errorf("assign superadmin role: %w", err)
		}
	}

	return nil
}

func (a *AppDB) seedDefaultConnectionsAndSnippets(demoDBPath string) error {
	var count int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM saved_connections`).Scan(&count); err != nil {
		return err
	}

	now := time.Now().UTC()
	absDemo, err := filepath.Abs(demoDBPath)
	if err != nil {
		absDemo = demoDBPath
	}

	if count == 0 {
		_, err = a.DB.Exec(`
INSERT INTO saved_connections (
	id, name, group_name, color_tag, db_type, host, port, username, encrypted_password,
	database_name, service_name, oracle_connect_mode, file_path, connection_uri,
	ssl_config_json, ssh_config_json, is_read_only, created_at, updated_at
) VALUES
	('demo-sqlite-store', 'Demo E-Commerce Store (SQLite)', 'Quick Start Demo', 'emerald', 'sqlite', '', 0, '', '', 'main', '', 'service', ?, '', '{}', '{}', 0, ?, ?),
	('sample-postgres-local', 'Local PostgreSQL 16', 'Local Development', 'blue', 'postgres', '127.0.0.1', 5432, 'postgres', '', 'postgres', '', 'service', '', '', '{}', '{}', 0, ?, ?),
	('sample-mariadb-local', 'Local MariaDB / MySQL', 'Local Development', 'amber', 'mariadb', '127.0.0.1', 3306, 'root', '', 'information_schema', '', 'service', '', '', '{}', '{}', 0, ?, ?),
	('sample-oracle-xe', 'Oracle XE / Free 23ai', 'Enterprise Staging', 'rose', 'oracle', '127.0.0.1', 1521, 'system', '', 'SYSTEM', 'FREEPDB1', 'service', '', '', '{}', '{}', 0, ?, ?),
	('sample-mongodb-local', 'Local MongoDB Cluster', 'NoSQL Document DB', 'purple', 'mongodb', '127.0.0.1', 27017, '', '', 'admin', '', 'service', '', 'mongodb://127.0.0.1:27017', '{}', '{}', 0, ?, ?)
`,
			absDemo, now, now,
			now, now,
			now, now,
			now, now,
			now, now,
		)
		if err != nil {
			return err
		}
	}

	var snippetCount int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM saved_snippets`).Scan(&snippetCount); err != nil {
		return err
	}
	if snippetCount == 0 {
		snippets := []struct {
			Title  string
			DBType string
			Query  string
		}{
			{
				Title:  "Top Revenue Products (Join & Aggregation)",
				DBType: "sqlite",
				Query:  "SELECT p.sku, p.name, c.name AS category, SUM(oi.quantity) AS units_sold, ROUND(SUM(oi.quantity * oi.unit_price), 2) AS total_revenue\nFROM products p\nJOIN categories c ON c.id = p.category_id\nLEFT JOIN order_items oi ON oi.product_id = p.id\nGROUP BY p.id\nORDER BY total_revenue DESC;",
			},
			{
				Title:  "PostgreSQL Table Sizes & Row Counts",
				DBType: "postgres",
				Query:  "SELECT schemaname, relname AS table_name, n_live_tup AS row_estimate, pg_size_pretty(pg_total_relation_size(relid)) AS total_size\nFROM pg_stat_user_tables\nORDER BY pg_total_relation_size(relid) DESC;",
			},
			{
				Title:  "MySQL / MariaDB InnoDB Buffer & Table Stats",
				DBType: "mysql",
				Query:  "SELECT table_schema, table_name, engine, table_rows, ROUND((data_length + index_length) / 1024 / 1024, 2) AS size_mb\nFROM information_schema.tables\nWHERE table_schema NOT IN ('information_schema', 'performance_schema', 'mysql', 'sys')\nORDER BY (data_length + index_length) DESC;",
			},
			{
				Title:  "Oracle User Tables & Tablespace Usage",
				DBType: "oracle",
				Query:  "SELECT table_name, tablespace_name, num_rows, blocks, last_analyzed\nFROM user_tables\nORDER BY num_rows DESC NULLS LAST",
			},
			{
				Title:  "MongoDB Aggregation Pipeline Template",
				DBType: "mongodb",
				Query:  "[\n  { \"$match\": { \"status\": \"ACTIVE\" } },\n  { \"$group\": { \"_id\": \"$category\", \"total\": { \"$sum\": 1 } } },\n  { \"$sort\": { \"total\": -1 } }\n]",
			},
		}

		for _, s := range snippets {
			if _, err := a.DB.Exec(`INSERT INTO saved_snippets (title, db_type, query_text, created_at) VALUES (?, ?, ?, ?)`,
				s.Title, s.DBType, s.Query, now); err != nil {
				return err
			}
		}
	}

	return nil
}

func seedDemoDatabase(demoDBPath string) error {
	dir := filepath.Dir(demoDBPath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)", demoDBPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	defer db.Close()

	var tableCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='products'`).Scan(&tableCount); err == nil && tableCount > 0 {
		return nil
	}

	seedSQL := `
CREATE TABLE IF NOT EXISTS categories (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	code TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	description TEXT DEFAULT ''
);

CREATE TABLE IF NOT EXISTS products (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	sku TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	category_id INTEGER NOT NULL,
	price REAL NOT NULL DEFAULT 0.0,
	stock INTEGER NOT NULL DEFAULT 0,
	is_active INTEGER NOT NULL DEFAULT 1,
	metadata_json TEXT DEFAULT '{}',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (category_id) REFERENCES categories(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_products_category ON products(category_id);
CREATE INDEX IF NOT EXISTS idx_products_sku ON products(sku);

CREATE TABLE IF NOT EXISTS customers (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	full_name TEXT NOT NULL,
	email TEXT NOT NULL UNIQUE,
	city TEXT NOT NULL,
	tier TEXT NOT NULL DEFAULT 'STANDARD',
	joined_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS orders (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	order_number TEXT NOT NULL UNIQUE,
	customer_id INTEGER NOT NULL,
	status TEXT NOT NULL DEFAULT 'PAID',
	total_amount REAL NOT NULL DEFAULT 0.0,
	notes TEXT,
	ordered_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_orders_customer ON orders(customer_id);
CREATE INDEX IF NOT EXISTS idx_orders_status ON orders(status);

CREATE TABLE IF NOT EXISTS order_items (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	order_id INTEGER NOT NULL,
	product_id INTEGER NOT NULL,
	quantity INTEGER NOT NULL DEFAULT 1,
	unit_price REAL NOT NULL,
	FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE CASCADE,
	FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE RESTRICT
);

CREATE VIEW IF NOT EXISTS v_sales_summary AS
SELECT
	o.order_number,
	c.full_name AS customer_name,
	c.city,
	o.status,
	COUNT(oi.id) AS line_items,
	o.total_amount,
	o.ordered_at
FROM orders o
JOIN customers c ON c.id = o.customer_id
LEFT JOIN order_items oi ON oi.order_id = o.id
GROUP BY o.id;

CREATE TRIGGER IF NOT EXISTS trg_orders_updated_at
AFTER UPDATE ON orders
FOR EACH ROW
BEGIN
	UPDATE orders SET updated_at = CURRENT_TIMESTAMP WHERE id = OLD.id;
END;

INSERT INTO categories (code, name, description) VALUES
	('HW-SRV', 'Server Hardware', 'Enterprise rack servers, NVMe storage, and networking'),
	('SW-DB', 'Database Licenses & Tools', 'Managed database subscriptions and developer tooling'),
	('ACC-DEV', 'Developer Peripherals', 'Mechanical keyboards, monitors, and workstation docks');

INSERT INTO products (sku, name, category_id, price, stock, is_active, metadata_json) VALUES
	('SRV-NVME-2TB', 'Enterprise U.2 NVMe SSD 2TB', 1, 349.50, 42, 1, '{"interface":"PCIe 4.0","dwpd":3}'),
	('SRV-RAM-64G', 'DDR5 ECC Registered 64GB DIMM', 1, 289.00, 85, 1, '{"speed_mhz":5600,"ecc":true}'),
	('DB-PRO-SEAT', 'HeidiWeb Enterprise Seat (Annual)', 2, 149.00, 999, 1, '{"engines":["postgres","mysql","oracle","sqlite","mongodb"]}'),
	('DB-TUNNEL-GW', 'SSH Bastion Gateway Appliance', 2, 499.00, 15, 1, '{"encryption":"AES-256-GCM"}'),
	('DEV-KBD-75', 'Split Ergonomic Mechanical Keyboard', 3, 215.00, 28, 1, '{"switches":"Tactile","wireless":true}'),
	('DEV-MON-4K', '32-inch 4K IPS Coding Monitor', 3, 620.00, 11, 1, '{"refresh_hz":120,"usb_c_pd":"96W"}');

INSERT INTO customers (full_name, email, city, tier) VALUES
	('Budi Santoso', 'budi.santoso@nusantara.id', 'Jakarta', 'ENTERPRISE'),
	('Siti Rahmawati', 'siti.rahma@cloudtech.co.id', 'Bandung', 'PRO'),
	('Andi Pratama', 'andi.pratama@fintech.id', 'Surabaya', 'ENTERPRISE'),
	('Dewi Lestari', 'dewi@startupkita.com', 'Yogyakarta', 'STANDARD'),
	('Rizky Kurniawan', 'rizky.k@devhouse.id', 'Semarang', 'PRO');

INSERT INTO orders (order_number, customer_id, status, total_amount, notes) VALUES
	('ORD-2026-0001', 1, 'PAID', 988.00, 'Priority datacenter delivery'),
	('ORD-2026-0002', 2, 'SHIPPED', 364.00, 'Include invoice for tax reporting'),
	('ORD-2026-0003', 3, 'PAID', 1240.00, 'Dual monitor workstation bundle'),
	('ORD-2026-0004', 4, 'PENDING', 149.00, NULL),
	('ORD-2026-0005', 5, 'PAID', 848.50, 'Upgrade storage node #4');

INSERT INTO order_items (order_id, product_id, quantity, unit_price) VALUES
	(1, 1, 2, 349.50),
	(1, 2, 1, 289.00),
	(2, 3, 1, 149.00),
	(2, 5, 1, 215.00),
	(3, 6, 2, 620.00),
	(4, 3, 1, 149.00),
	(5, 1, 1, 349.50),
	(5, 4, 1, 499.00);
`
	_, err = db.Exec(seedSQL)
	return err
}
