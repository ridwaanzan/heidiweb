package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"database-manager/internal/drivers"
	"database-manager/internal/drivers/tunnel"
	"database-manager/internal/models"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// Driver implements drivers.RelationalDriver for PostgreSQL using jackc/pgx/v5/stdlib.
type Driver struct {
	mu          sync.RWMutex
	db          *sql.DB
	subPools    map[string]*sql.DB
	cfg         models.ConnectionConfig
	forwarder   *tunnel.Forwarder
	dialHost    string
	dialPort    int
	defaultDB   string
	logFn       drivers.QueryLogFunc
}

// New creates a new PostgreSQL driver instance.
func New() *Driver {
	return &Driver{
		subPools: make(map[string]*sql.DB),
	}
}

func (d *Driver) Type() models.DatabaseType {
	return models.DBPostgres
}

func (d *Driver) SetQueryLogger(fn drivers.QueryLogFunc) {
	d.logFn = fn
}

func (d *Driver) logQuery(dbName, query string, dur time.Duration, rows int64, err error) {
	if d.logFn == nil {
		return
	}
	entry := models.QueryLogEntry{
		Timestamp:  time.Now(),
		Database:   dbName,
		Query:      query,
		DurationMs: dur.Milliseconds(),
		RowCount:   rows,
		Status:     "OK",
	}
	if err != nil {
		entry.Status = "ERROR"
		entry.Error = err.Error()
	}
	d.logFn(entry)
}

func (d *Driver) buildDSN(dbName string) string {
	if d.cfg.ConnectionURI != "" && dbName == d.defaultDB {
		return d.cfg.ConnectionURI
	}
	if dbName == "" {
		dbName = "postgres"
	}
	sslMode := "disable"
	if d.cfg.SSLConfig.Enabled {
		sslMode = d.cfg.SSLConfig.Mode
		if sslMode == "" {
			sslMode = "require"
		}
	}

	u := &url.URL{
		Scheme: "postgres",
		Host:   fmt.Sprintf("%s:%d", d.dialHost, d.dialPort),
		Path:   "/" + dbName,
	}
	if d.cfg.Username != "" {
		if d.cfg.Password != "" {
			u.User = url.UserPassword(d.cfg.Username, d.cfg.Password)
		} else {
			u.User = url.User(d.cfg.Username)
		}
	}
	q := u.Query()
	q.Set("sslmode", sslMode)
	q.Set("connect_timeout", "10")
	u.RawQuery = q.Encode()
	return u.String()
}

func (d *Driver) Connect(ctx context.Context, cfg models.ConnectionConfig) error {
	d.cfg = cfg
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	port := cfg.Port
	if port <= 0 {
		port = 5432
	}
	d.dialHost = host
	d.dialPort = port

	if cfg.SSHConfig.Enabled {
		fw, err := tunnel.StartPortForward(cfg.SSHConfig, host, port)
		if err != nil {
			return err
		}
		d.forwarder = fw
		d.dialHost = fw.LocalHost()
		d.dialPort = fw.LocalPort()
	}

	defaultDB := strings.TrimSpace(cfg.DatabaseName)
	if defaultDB == "" {
		defaultDB = "postgres"
	}
	d.defaultDB = defaultDB

	dsn := d.buildDSN(defaultDB)
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		_ = d.Close()
		return fmt.Errorf("open postgres: %w", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		_ = d.Close()
		return fmt.Errorf("ping postgres: %w", err)
	}

	d.mu.Lock()
	d.db = db
	d.subPools[defaultDB] = db
	d.mu.Unlock()
	return nil
}

func (d *Driver) getDB(ctx context.Context, dbName string) (*sql.DB, error) {
	if dbName == "" || dbName == d.defaultDB {
		return d.db, nil
	}
	d.mu.RLock()
	if pool, ok := d.subPools[dbName]; ok {
		d.mu.RUnlock()
		return pool, nil
	}
	d.mu.RUnlock()

	d.mu.Lock()
	defer d.mu.Unlock()
	if pool, ok := d.subPools[dbName]; ok {
		return pool, nil
	}

	dsn := d.buildDSN(dbName)
	pool, err := sql.Open("pgx", dsn)
	if err != nil {
		return d.db, nil
	}
	pool.SetMaxOpenConns(6)
	pool.SetMaxIdleConns(2)
	if err := pool.PingContext(ctx); err != nil {
		_ = pool.Close()
		return d.db, nil
	}
	d.subPools[dbName] = pool
	return pool, nil
}

func (d *Driver) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, pool := range d.subPools {
		if pool != nil && pool != d.db {
			_ = pool.Close()
		}
	}
	d.subPools = make(map[string]*sql.DB)
	if d.db != nil {
		_ = d.db.Close()
		d.db = nil
	}
	if d.forwarder != nil {
		_ = d.forwarder.Close()
		d.forwarder = nil
	}
	return nil
}

func (d *Driver) Ping(ctx context.Context) error {
	if d.db == nil {
		return errors.New("postgres not connected")
	}
	return d.db.PingContext(ctx)
}

func (d *Driver) QuoteIdentifier(ident string) string {
	return drivers.QuoteDoubleQuotes(ident)
}

func (d *Driver) GetServerInfo(ctx context.Context) (*models.ServerInfo, error) {
	start := time.Now()
	var version, currentUser, currentDB, uptime string
	q := `SELECT version(), current_user, current_database(), COALESCE(CAST(date_trunc('second', current_timestamp - pg_postmaster_start_time()) AS TEXT), 'N/A')`
	err := d.db.QueryRowContext(ctx, q).Scan(&version, &currentUser, &currentDB, &uptime)
	d.logQuery(d.defaultDB, q, time.Since(start), 1, err)
	if err != nil {
		return nil, err
	}

	info := &models.ServerInfo{
		Product:     "PostgreSQL",
		Version:     version,
		Uptime:      uptime,
		HostInfo:    fmt.Sprintf("%s:%d", d.cfg.Host, d.cfg.Port),
		CurrentUser: currentUser,
		CurrentDB:   currentDB,
		Stats:       make(map[string]string),
	}

	// Active sessions from pg_stat_activity
	procSQL := `
SELECT pid::text, COALESCE(usename, ''), COALESCE(client_addr::text, 'local'),
       COALESCE(datname, ''), COALESCE(state, ''),
       COALESCE(EXTRACT(EPOCH FROM (now() - query_start))::int::text || 's', '0s'),
       COALESCE(wait_event_type, ''), COALESCE( LEFT(query, 300), '')
FROM pg_stat_activity
WHERE pid <> pg_backend_pid()
ORDER BY query_start DESC NULLS LAST
LIMIT 100`
	pRows, err := d.db.QueryContext(ctx, procSQL)
	if err == nil {
		defer pRows.Close()
		for pRows.Next() {
			var p models.ServerProcess
			if err := pRows.Scan(&p.ID, &p.User, &p.Host, &p.Database, &p.Command, &p.Time, &p.State, &p.Info); err == nil {
				info.Processes = append(info.Processes, p)
			}
		}
	}
	info.ActiveSessions = len(info.Processes) + 1
	info.Stats["Active Backends"] = strconv.Itoa(info.ActiveSessions)

	// Key settings from pg_settings
	varSQL := `SELECT name, setting FROM pg_settings WHERE name IN ('server_version', 'max_connections', 'shared_buffers', 'work_mem', 'maintenance_work_mem', 'effective_cache_size', 'wal_level', 'TimeZone', 'server_encoding') ORDER BY name`
	vRows, err := d.db.QueryContext(ctx, varSQL)
	if err == nil {
		defer vRows.Close()
		for vRows.Next() {
			var kv models.KeyValuePair
			if err := vRows.Scan(&kv.Key, &kv.Value); err == nil {
				info.Variables = append(info.Variables, kv)
				info.Stats[kv.Key] = kv.Value
			}
		}
	}

	return info, nil
}

func (d *Driver) KillProcess(ctx context.Context, processID string) error {
	pid, err := strconv.Atoi(strings.TrimSpace(processID))
	if err != nil {
		return errors.New("invalid PostgreSQL backend PID")
	}
	q := `SELECT pg_terminate_backend($1)`
	start := time.Now()
	_, err = d.db.ExecContext(ctx, q, pid)
	d.logQuery(d.defaultDB, fmt.Sprintf("SELECT pg_terminate_backend(%d)", pid), time.Since(start), 1, err)
	return err
}

func (d *Driver) ListDatabases(ctx context.Context) ([]models.DatabaseItem, error) {
	q := `SELECT datname, COALESCE(pg_database_size(datname), 0) FROM pg_database WHERE datistemplate = false ORDER BY datname`
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q)
	d.logQuery(d.defaultDB, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var dbs []models.DatabaseItem
	for rows.Next() {
		var item models.DatabaseItem
		if err := rows.Scan(&item.Name, &item.SizeBytes); err == nil {
			item.Schemas = []string{"public"}
			dbs = append(dbs, item)
		}
	}
	return dbs, nil
}
