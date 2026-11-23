package mongodb

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"database-manager/internal/drivers"
	"database-manager/internal/drivers/tunnel"
	"database-manager/internal/models"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// Driver implements drivers.DocumentDriver for MongoDB.
type Driver struct {
	client    *mongo.Client
	cfg       models.ConnectionConfig
	forwarder *tunnel.Forwarder
	defaultDB string
	logFn     drivers.QueryLogFunc
}

// New creates a new MongoDB driver instance.
func New() *Driver {
	return &Driver{}
}

func (d *Driver) Type() models.DatabaseType {
	return models.DBMongoDB
}

func (d *Driver) SetQueryLogger(fn drivers.QueryLogFunc) {
	d.logFn = fn
}

func (d *Driver) logCommand(dbName, cmd string, dur time.Duration, docs int64, err error) {
	if d.logFn == nil {
		return
	}
	entry := models.QueryLogEntry{
		Timestamp:  time.Now(),
		Database:   dbName,
		Query:      cmd,
		DurationMs: dur.Milliseconds(),
		RowCount:   docs,
		Status:     "OK",
	}
	if err != nil {
		entry.Status = "ERROR"
		entry.Error = err.Error()
	}
	d.logFn(entry)
}

func (d *Driver) resolveDB(dbName string) string {
	if strings.TrimSpace(dbName) != "" {
		return dbName
	}
	if d.defaultDB != "" {
		return d.defaultDB
	}
	return "admin"
}

func (d *Driver) Connect(ctx context.Context, cfg models.ConnectionConfig) error {
	d.cfg = cfg
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	port := cfg.Port
	if port <= 0 {
		port = 27017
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

	defaultDB := strings.TrimSpace(cfg.DatabaseName)
	if defaultDB == "" {
		defaultDB = "admin"
	}
	d.defaultDB = defaultDB

	uri := strings.TrimSpace(cfg.ConnectionURI)
	if uri == "" || cfg.SSHConfig.Enabled {
		u := &url.URL{
			Scheme: "mongodb",
			Host:   fmt.Sprintf("%s:%d", dialHost, dialPort),
			Path:   "/" + defaultDB,
		}
		if cfg.Username != "" {
			if cfg.Password != "" {
				u.User = url.UserPassword(cfg.Username, cfg.Password)
			} else {
				u.User = url.User(cfg.Username)
			}
		}
		if cfg.SSHConfig.Enabled {
			q := u.Query()
			q.Set("directConnection", "true")
			u.RawQuery = q.Encode()
		}
		uri = u.String()
	}

	clientOpts := options.Client().ApplyURI(uri).SetConnectTimeout(10 * time.Second).SetServerSelectionTimeout(10 * time.Second)
	if cfg.SSLConfig.Enabled {
		tlsCfg, err := tunnel.BuildTLSConfig(cfg.SSLConfig, host)
		if err != nil {
			_ = d.Close()
			return err
		}
		clientOpts.SetTLSConfig(tlsCfg)
	}

	client, err := mongo.Connect(ctx, clientOpts)
	if err != nil {
		_ = d.Close()
		return fmt.Errorf("connect mongodb: %w", err)
	}

	if err := client.Ping(ctx, nil); err != nil {
		_ = client.Disconnect(ctx)
		_ = d.Close()
		return fmt.Errorf("ping mongodb: %w", err)
	}

	d.client = client
	return nil
}

func (d *Driver) Close() error {
	if d.client != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = d.client.Disconnect(ctx)
		d.client = nil
	}
	if d.forwarder != nil {
		_ = d.forwarder.Close()
		d.forwarder = nil
	}
	return nil
}

func (d *Driver) Ping(ctx context.Context) error {
	if d.client == nil {
		return errors.New("mongodb not connected")
	}
	return d.client.Ping(ctx, nil)
}

func (d *Driver) GetServerInfo(ctx context.Context) (*models.ServerInfo, error) {
	start := time.Now()
	var buildInfo bson.M
	err := d.client.Database("admin").RunCommand(ctx, bson.D{{Key: "buildInfo", Value: 1}}).Decode(&buildInfo)
	d.logCommand("admin", `db.adminCommand({ buildInfo: 1 })`, time.Since(start), 1, err)
	if err != nil {
		return nil, err
	}

	version := fmt.Sprintf("MongoDB %v", buildInfo["version"])
	info := &models.ServerInfo{
		Product:     "MongoDB (Document Database)",
		Version:     version,
		HostInfo:    fmt.Sprintf("%s:%d", d.cfg.Host, d.cfg.Port),
		CurrentUser: d.cfg.Username,
		CurrentDB:   d.defaultDB,
		Stats:       make(map[string]string),
	}
	if info.CurrentUser == "" {
		info.CurrentUser = "anonymous / local"
	}

	var srvStatus bson.M
	if err := d.client.Database("admin").RunCommand(ctx, bson.D{{Key: "serverStatus", Value: 1}}).Decode(&srvStatus); err == nil {
		if up, ok := srvStatus["uptime"]; ok {
			info.Uptime = fmt.Sprintf("%v seconds", up)
			info.Stats["Uptime (s)"] = fmt.Sprintf("%v", up)
		}
		if conns, ok := srvStatus["connections"].(bson.M); ok {
			info.Stats["Current Connections"] = fmt.Sprintf("%v", conns["current"])
			info.Stats["Available Connections"] = fmt.Sprintf("%v", conns["available"])
			if curr, err := strconv.Atoi(fmt.Sprintf("%v", conns["current"])); err == nil {
				info.ActiveSessions = curr
			}
		}
		if storage, ok := srvStatus["storageEngine"].(bson.M); ok {
			info.Stats["Storage Engine"] = fmt.Sprintf("%v", storage["name"])
		}
	}

	for _, k := range []string{"version", "gitVersion", "bits", "maxBsonObjectSize", "javascriptEngine"} {
		if val, ok := buildInfo[k]; ok {
			info.Variables = append(info.Variables, models.KeyValuePair{
				Key:   k,
				Value: fmt.Sprintf("%v", val),
			})
		}
	}

	return info, nil
}

func (d *Driver) KillProcess(ctx context.Context, processID string) error {
	opID, err := strconv.ParseInt(strings.TrimSpace(processID), 10, 64)
	if err != nil {
		return errors.New("invalid MongoDB opid")
	}
	cmd := bson.D{{Key: "killOp", Value: 1}, {Key: "op", Value: opID}}
	start := time.Now()
	err = d.client.Database("admin").RunCommand(ctx, cmd).Err()
	d.logCommand("admin", fmt.Sprintf(`db.killOp(%d)`, opID), time.Since(start), 0, err)
	return err
}

func (d *Driver) ListDatabases(ctx context.Context) ([]models.DatabaseItem, error) {
	start := time.Now()
	res, err := d.client.ListDatabases(ctx, bson.D{})
	d.logCommand("admin", `db.adminCommand({ listDatabases: 1 })`, time.Since(start), int64(len(res.Databases)), err)
	if err != nil {
		return nil, err
	}

	var list []models.DatabaseItem
	for _, dbSpec := range res.Databases {
		cols, _ := d.client.Database(dbSpec.Name).ListCollectionNames(ctx, bson.D{})
		list = append(list, models.DatabaseItem{
			Name:       dbSpec.Name,
			SizeBytes:  dbSpec.SizeOnDisk,
			TableCount: len(cols),
			Schemas:    []string{dbSpec.Name},
		})
	}
	return list, nil
}
