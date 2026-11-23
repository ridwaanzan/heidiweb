package oracle

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"database-manager/internal/drivers"
	"database-manager/internal/drivers/tunnel"
	"database-manager/internal/models"

	go_ora "github.com/sijms/go-ora/v2"
)

// Driver implements drivers.RelationalDriver for OracleDB using pure-Go sijms/go-ora/v2.
type Driver struct {
	db          *sql.DB
	cfg         models.ConnectionConfig
	forwarder   *tunnel.Forwarder
	defaultUser string
	logFn       drivers.QueryLogFunc
}

// New creates a new OracleDB driver instance.
func New() *Driver {
	return &Driver{}
}

func (d *Driver) Type() models.DatabaseType {
	return models.DBOracle
}

func (d *Driver) SetQueryLogger(fn drivers.QueryLogFunc) {
	d.logFn = fn
}

func (d *Driver) logQuery(schema, query string, dur time.Duration, rows int64, err error) {
	if d.logFn == nil {
		return
	}
	entry := models.QueryLogEntry{
		Timestamp:  time.Now(),
		Database:   schema,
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
	d.cfg = cfg
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	port := cfg.Port
	if port <= 0 {
		port = 1521
	}
	dialHost := host
	dialPort := port

	if cfg.SSHConfig.Enabled {
		fw, err := tunnel.StartPortForward(cfg.SSHConfig, host, port)
		if err != nil {
			return err
		}
		d.forwarder = fw
		dialHost = fw.LocalHost()
		dialPort = fw.LocalPort()
	}

	serviceName := strings.TrimSpace(cfg.ServiceName)
	if serviceName == "" {
		serviceName = strings.TrimSpace(cfg.DatabaseName)
	}
	if serviceName == "" {
		serviceName = "XE"
	}

	urlOptions := map[string]string{
		"CONNECTION TIMEOUT": "10",
	}
	if cfg.OracleConnectMode == "sid" {
		urlOptions["SID"] = serviceName
	}
	if cfg.SSLConfig.Enabled {
		urlOptions["SSL"] = "enable"
		if cfg.SSLConfig.SkipVerify {
			urlOptions["SSL Verify"] = "false"
		}
	}

	connStr := go_ora.BuildUrl(dialHost, dialPort, serviceName, cfg.Username, cfg.Password, urlOptions)
	if cfg.ConnectionURI != "" {
		connStr = cfg.ConnectionURI
	}

	db, err := sql.Open("oracle", connStr)
	if err != nil {
		_ = d.Close()
		return fmt.Errorf("open oracle: %w", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(3)
	db.SetConnMaxIdleTime(5 * time.Minute)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		_ = d.Close()
		return fmt.Errorf("ping oracle: %w", err)
	}

	d.db = db
	d.defaultUser = strings.ToUpper(strings.TrimSpace(cfg.Username))
	if d.defaultUser == "" {
		d.defaultUser = "SYSTEM"
	}
	return nil
}

func (d *Driver) Close() error {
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
		return errors.New("oracle not connected")
	}
	return d.db.PingContext(ctx)
}

func (d *Driver) QuoteIdentifier(ident string) string {
	return drivers.QuoteDoubleQuotes(ident)
}

func (d *Driver) resolveOwner(dbName, schema string) string {
	if schema != "" {
		return strings.ToUpper(schema)
	}
	if dbName != "" {
		return strings.ToUpper(dbName)
	}
	if d.defaultUser != "" {
		return d.defaultUser
	}
	return "SYSTEM"
}

func (d *Driver) GetServerInfo(ctx context.Context) (*models.ServerInfo, error) {
	start := time.Now()
	var banner, currentUser, currentSchema string
	q := `SELECT (SELECT BANNER FROM V$VERSION WHERE ROWNUM = 1), USER, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') FROM DUAL`
	err := d.db.QueryRowContext(ctx, q).Scan(&banner, &currentUser, &currentSchema)
	if err != nil {
		// Fallback for non-DBA users without V$VERSION privilege
		qFallback := `SELECT 'Oracle Database', USER, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') FROM DUAL`
		err = d.db.QueryRowContext(ctx, qFallback).Scan(&banner, &currentUser, &currentSchema)
	}
	d.logQuery(d.defaultUser, q, time.Since(start), 1, err)
	if err != nil {
		return nil, err
	}

	info := &models.ServerInfo{
		Product:     "Oracle Database (go-ora Pure Go)",
		Version:     banner,
		Uptime:      "Connected via Oracle Net",
		HostInfo:    fmt.Sprintf("%s:%d/%s", d.cfg.Host, d.cfg.Port, d.cfg.ServiceName),
		CurrentUser: currentUser,
		CurrentDB:   currentSchema,
		Stats:       make(map[string]string),
	}
	info.Stats["Service / SID"] = d.cfg.ServiceName
	info.Stats["Current Schema"] = currentSchema

	// Active sessions from V$SESSION if accessible
	procSQL := `
SELECT TO_CHAR(SID) || ',' || TO_CHAR(SERIAL#), COALESCE(USERNAME, 'BACKGROUND'),
       COALESCE(MACHINE, ''), COALESCE(SCHEMANAME, ''), COALESCE(COMMAND, 0),
       TO_CHAR(COALESCE(LAST_CALL_ET, 0)) || 's', COALESCE(STATUS, ''), COALESCE(PROGRAM, '')
FROM V$SESSION
WHERE USERNAME IS NOT NULL AND ROWNUM <= 100`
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
	info.ActiveSessions = len(info.Processes)
	if info.ActiveSessions == 0 {
		info.ActiveSessions = 1
	}

	// NLS session parameters
	nlsRows, err := d.db.QueryContext(ctx, `SELECT PARAMETER, VALUE FROM NLS_SESSION_PARAMETERS ORDER BY PARAMETER`)
	if err == nil {
		defer nlsRows.Close()
		for nlsRows.Next() {
			var kv models.KeyValuePair
			if err := nlsRows.Scan(&kv.Key, &kv.Value); err == nil {
				info.Variables = append(info.Variables, kv)
			}
		}
	}

	return info, nil
}

func (d *Driver) KillProcess(ctx context.Context, processID string) error {
	// Expects "SID,SERIAL#"
	clean := strings.TrimSpace(processID)
	if !strings.Contains(clean, ",") {
		return errors.New("Oracle session kill requires 'SID,SERIAL#' format")
	}
	sqlStr := fmt.Sprintf("ALTER SYSTEM KILL SESSION '%s' IMMEDIATE", strings.ReplaceAll(clean, "'", ""))
	start := time.Now()
	_, err := d.db.ExecContext(ctx, sqlStr)
	d.logQuery(d.defaultUser, sqlStr, time.Since(start), 0, err)
	return err
}

func (d *Driver) ListDatabases(ctx context.Context) ([]models.DatabaseItem, error) {
	// In Oracle, schemas correspond to users. Prioritize current user and non-system schemas.
	q := `
SELECT u.USERNAME, COUNT(t.TABLE_NAME)
FROM ALL_USERS u
LEFT JOIN ALL_TABLES t ON t.OWNER = u.USERNAME
WHERE u.USERNAME = USER
   OR u.USERNAME NOT IN ('SYS','SYSTEM','OUTLN','XDB','WMSYS','CTXSYS','MDSYS','OLAPSYS','ORDDATA','ORDSYS','DBSNMP','APPQOSSYS','GSMADMIN_INTERNAL','AUDSYS','OJVMSYS','DVSYS','LBACSYS')
GROUP BY u.USERNAME
ORDER BY CASE WHEN u.USERNAME = USER THEN 0 ELSE 1 END, u.USERNAME`
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q)
	d.logQuery(d.defaultUser, q, time.Since(start), 0, err)
	if err != nil {
		return []models.DatabaseItem{
			{Name: d.defaultUser, Schemas: []string{d.defaultUser}},
		}, nil
	}
	defer rows.Close()

	var list []models.DatabaseItem
	for rows.Next() {
		var item models.DatabaseItem
		if err := rows.Scan(&item.Name, &item.TableCount); err == nil {
			item.Schemas = []string{item.Name}
			list = append(list, item)
		}
	}
	return list, nil
}
