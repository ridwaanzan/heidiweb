package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"database-manager/internal/drivers"
	"database-manager/internal/models"

	_ "modernc.org/sqlite"
)

// Driver implements drivers.RelationalDriver for SQLite using modernc.org/sqlite.
type Driver struct {
	db       *sql.DB
	cfg      models.ConnectionConfig
	filePath string
	logFn    drivers.QueryLogFunc
}

// New creates a new SQLite driver instance.
func New() *Driver {
	return &Driver{}
}

func (d *Driver) Type() models.DatabaseType {
	return models.DBSQLite
}

func (d *Driver) SetQueryLogger(fn drivers.QueryLogFunc) {
	d.logFn = fn
}

func (d *Driver) logQuery(query string, dur time.Duration, rows int64, err error) {
	if d.logFn == nil {
		return
	}
	entry := models.QueryLogEntry{
		Timestamp:  time.Now(),
		Database:   "main",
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

func (d *Driver) Connect(ctx context.Context, cfg models.ConnectionConfig) error {
	filePath := strings.TrimSpace(cfg.FilePath)
	if filePath == "" {
		filePath = strings.TrimSpace(cfg.DatabaseName)
	}
	if filePath == "" {
		return errors.New("SQLite file path is required")
	}
	d.cfg = cfg
	d.filePath = filePath

	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)", filePath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("open sqlite %s: %w", filePath, err)
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return fmt.Errorf("ping sqlite %s: %w", filePath, err)
	}
	d.db = db
	return nil
}

func (d *Driver) Close() error {
	if d.db != nil {
		return d.db.Close()
	}
	return nil
}

func (d *Driver) Ping(ctx context.Context) error {
	if d.db == nil {
		return errors.New("sqlite not connected")
	}
	return d.db.PingContext(ctx)
}

func (d *Driver) QuoteIdentifier(ident string) string {
	return drivers.QuoteDoubleQuotes(ident)
}

func (d *Driver) GetServerInfo(ctx context.Context) (*models.ServerInfo, error) {
	start := time.Now()
	var version string
	err := d.db.QueryRowContext(ctx, `SELECT sqlite_version()`).Scan(&version)
	d.logQuery(`SELECT sqlite_version()`, time.Since(start), 1, err)
	if err != nil {
		return nil, err
	}

	info := &models.ServerInfo{
		Product:        "SQLite (Pure Go / modernc)",
		Version:        "SQLite " + version,
		Uptime:         "Embedded File Engine",
		HostInfo:       d.filePath,
		CurrentUser:    "local",
		CurrentDB:      "main",
		ActiveSessions: 1,
		Stats:          make(map[string]string),
	}

	if fi, statErr := os.Stat(d.filePath); statErr == nil {
		info.Stats["File Size"] = fmt.Sprintf("%d bytes", fi.Size())
		info.Stats["Last Modified"] = fi.ModTime().Format("2006-01-02 15:04:05")
	}

	pragmas := []string{
		"journal_mode",
		"synchronous",
		"foreign_keys",
		"encoding",
		"page_size",
		"page_count",
		"freelist_count",
		"cache_size",
		"auto_vacuum",
	}

	for _, p := range pragmas {
		var val string
		if err := d.db.QueryRowContext(ctx, fmt.Sprintf("PRAGMA %s", p)).Scan(&val); err == nil {
			info.Variables = append(info.Variables, models.KeyValuePair{Key: p, Value: val})
			info.Stats[p] = val
		}
	}

	info.Processes = []models.ServerProcess{
		{
			ID:       "1",
			User:     "local",
			Host:     "embedded",
			Database: "main",
			Command:  "Connected",
			Time:     "0s",
			State:    "Active",
			Info:     d.filePath,
		},
	}

	return info, nil
}

func (d *Driver) KillProcess(ctx context.Context, processID string) error {
	return errors.New("SQLite is an embedded engine and does not support killing server processes")
}

func (d *Driver) ListDatabases(ctx context.Context) ([]models.DatabaseItem, error) {
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, `PRAGMA database_list`)
	d.logQuery(`PRAGMA database_list`, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sizeBytes int64
	if fi, err := os.Stat(d.filePath); err == nil {
		sizeBytes = fi.Size()
	}

	var tableCount int
	_ = d.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`).Scan(&tableCount)

	var list []models.DatabaseItem
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err == nil {
			list = append(list, models.DatabaseItem{
				Name:       name,
				SizeBytes:  sizeBytes,
				TableCount: tableCount,
				Schemas:    []string{name},
			})
		}
	}
	if len(list) == 0 {
		list = append(list, models.DatabaseItem{
			Name:       "main",
			SizeBytes:  sizeBytes,
			TableCount: tableCount,
			Schemas:    []string{"main"},
		})
	}
	return list, nil
}
