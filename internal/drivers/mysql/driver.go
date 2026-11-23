package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"database-manager/internal/drivers"
	"database-manager/internal/drivers/tunnel"
	"database-manager/internal/models"

	mysqldriver "github.com/go-sql-driver/mysql"
)

// Driver implements drivers.RelationalDriver for MySQL and MariaDB.
type Driver struct {
	db        *sql.DB
	cfg       models.ConnectionConfig
	forwarder *tunnel.Forwarder
	logFn     drivers.QueryLogFunc
}

// New creates a new MySQL/MariaDB driver instance.
func New(dbType models.DatabaseType) *Driver {
	if dbType == "" {
		dbType = models.DBMySQL
	}
	return &Driver{
		cfg: models.ConnectionConfig{DBType: dbType},
	}
}

func (d *Driver) Type() models.DatabaseType {
	if d.cfg.DBType == models.DBMariaDB {
		return models.DBMariaDB
	}
	return models.DBMySQL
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

func (d *Driver) Connect(ctx context.Context, cfg models.ConnectionConfig) error {
	d.cfg = cfg
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	port := cfg.Port
	if port <= 0 {
		port = 3306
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

	mcfg := mysqldriver.NewConfig()
	mcfg.User = cfg.Username
	mcfg.Passwd = cfg.Password
	mcfg.Net = "tcp"
	mcfg.Addr = fmt.Sprintf("%s:%d", dialHost, dialPort)
	mcfg.DBName = strings.TrimSpace(cfg.DatabaseName)
	mcfg.ParseTime = true
	mcfg.MultiStatements = true
	mcfg.Timeout = 10 * time.Second

	if cfg.SSLConfig.Enabled {
		tlsCfg, err := tunnel.BuildTLSConfig(cfg.SSLConfig, host)
		if err != nil {
			_ = d.Close()
			return err
		}
		tlsKey := "custom_" + cfg.ID
		_ = mysqldriver.RegisterTLSConfig(tlsKey, tlsCfg)
		mcfg.TLSConfig = tlsKey
	}

	db, err := sql.Open("mysql", mcfg.FormatDSN())
	if err != nil {
		_ = d.Close()
		return fmt.Errorf("open mysql/mariadb: %w", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		_ = d.Close()
		return fmt.Errorf("ping mysql/mariadb: %w", err)
	}

	d.db = db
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
		return errors.New("mysql/mariadb not connected")
	}
	return d.db.PingContext(ctx)
}

func (d *Driver) QuoteIdentifier(ident string) string {
	return drivers.QuoteBackticks(ident)
}

func (d *Driver) GetServerInfo(ctx context.Context) (*models.ServerInfo, error) {
	start := time.Now()
	var version, currentUser, currentDB string
	q := `SELECT VERSION(), CURRENT_USER(), COALESCE(DATABASE(), '')`
	err := d.db.QueryRowContext(ctx, q).Scan(&version, &currentUser, &currentDB)
	d.logQuery(d.cfg.DatabaseName, q, time.Since(start), 1, err)
	if err != nil {
		return nil, err
	}

	product := "MySQL"
	if strings.Contains(strings.ToLower(version), "mariadb") || d.cfg.DBType == models.DBMariaDB {
		product = "MariaDB"
	}

	info := &models.ServerInfo{
		Product:     product,
		Version:     version,
		HostInfo:    fmt.Sprintf("%s:%d", d.cfg.Host, d.cfg.Port),
		CurrentUser: currentUser,
		CurrentDB:   currentDB,
		Stats:       make(map[string]string),
	}

	// Global status
	statusRows, err := d.db.QueryContext(ctx, `SHOW GLOBAL STATUS WHERE Variable_name IN ('Uptime', 'Threads_connected', 'Threads_running', 'Questions', 'Slow_queries', 'Bytes_received', 'Bytes_sent')`)
	if err == nil {
		defer statusRows.Close()
		for statusRows.Next() {
			var k, v string
			if err := statusRows.Scan(&k, &v); err == nil {
				info.Stats[k] = v
				if k == "Uptime" {
					if sec, err := strconv.Atoi(v); err == nil {
						info.Uptime = (time.Duration(sec) * time.Second).String()
					}
				}
			}
		}
	}

	// Processlist
	procRows, err := d.db.QueryContext(ctx, `
SELECT ID, COALESCE(USER, ''), COALESCE(HOST, ''), COALESCE(DB, ''),
       COALESCE(COMMAND, ''), COALESCE(CAST(TIME AS CHAR), '0'),
       COALESCE(STATE, ''), COALESCE(LEFT(INFO, 300), '')
FROM information_schema.PROCESSLIST
ORDER BY TIME DESC
LIMIT 100`)
	if err == nil {
		defer procRows.Close()
		for procRows.Next() {
			var p models.ServerProcess
			if err := procRows.Scan(&p.ID, &p.User, &p.Host, &p.Database, &p.Command, &p.Time, &p.State, &p.Info); err == nil {
				p.Time += "s"
				info.Processes = append(info.Processes, p)
			}
		}
	}
	info.ActiveSessions = len(info.Processes)

	// Variables
	varRows, err := d.db.QueryContext(ctx, `SHOW GLOBAL VARIABLES WHERE Variable_name IN ('version', 'version_comment', 'character_set_server', 'collation_server', 'max_connections', 'innodb_buffer_pool_size', 'sql_mode', 'time_zone', 'datadir')`)
	if err == nil {
		defer varRows.Close()
		for varRows.Next() {
			var kv models.KeyValuePair
			if err := varRows.Scan(&kv.Key, &kv.Value); err == nil {
				info.Variables = append(info.Variables, kv)
			}
		}
	}

	return info, nil
}

func (d *Driver) KillProcess(ctx context.Context, processID string) error {
	pid, err := strconv.ParseInt(strings.TrimSpace(processID), 10, 64)
	if err != nil {
		return errors.New("invalid MySQL/MariaDB process ID")
	}
	sqlStr := fmt.Sprintf("KILL %d", pid)
	start := time.Now()
	_, err = d.db.ExecContext(ctx, sqlStr)
	d.logQuery(d.cfg.DatabaseName, sqlStr, time.Since(start), 0, err)
	return err
}

func (d *Driver) ListDatabases(ctx context.Context) ([]models.DatabaseItem, error) {
	q := `
SELECT
	s.SCHEMA_NAME,
	COALESCE(SUM(t.DATA_LENGTH + t.INDEX_LENGTH), 0) AS total_bytes,
	COUNT(t.TABLE_NAME) AS table_count
FROM information_schema.SCHEMATA s
LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME AND t.TABLE_TYPE = 'BASE TABLE'
GROUP BY s.SCHEMA_NAME
ORDER BY s.SCHEMA_NAME`
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q)
	d.logQuery(d.cfg.DatabaseName, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var dbs []models.DatabaseItem
	for rows.Next() {
		var item models.DatabaseItem
		if err := rows.Scan(&item.Name, &item.SizeBytes, &item.TableCount); err == nil {
			item.Schemas = []string{item.Name}
			dbs = append(dbs, item)
		}
	}
	return dbs, nil
}
