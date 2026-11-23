package services

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"database-manager/internal/drivers"
	"database-manager/internal/drivers/mongodb"
	"database-manager/internal/drivers/mysql"
	"database-manager/internal/drivers/oracle"
	"database-manager/internal/drivers/postgres"
	"database-manager/internal/drivers/sqlite"
	"database-manager/internal/models"
)

func init() {
	RegisterAllDrivers()
}

// RegisterAllDrivers registers the 5 database engine implementations into the driver registry.
func RegisterAllDrivers() {
	drivers.RegisterDriver(models.DBPostgres, func(_ models.DatabaseType) drivers.BaseDriver {
		return postgres.New()
	})
	drivers.RegisterDriver(models.DBMySQL, func(dt models.DatabaseType) drivers.BaseDriver {
		return mysql.New(dt)
	})
	drivers.RegisterDriver(models.DBMariaDB, func(dt models.DatabaseType) drivers.BaseDriver {
		return mysql.New(dt)
	})
	drivers.RegisterDriver(models.DBOracle, func(_ models.DatabaseType) drivers.BaseDriver {
		return oracle.New()
	})
	drivers.RegisterDriver(models.DBSQLite, func(_ models.DatabaseType) drivers.BaseDriver {
		return sqlite.New()
	})
	drivers.RegisterDriver(models.DBMongoDB, func(_ models.DatabaseType) drivers.BaseDriver {
		return mongodb.New()
	})
}

// ActiveSession holds a live database driver connection, configuration, and SQL command log ring buffer.
type ActiveSession struct {
	Config     models.ConnectionConfig
	Driver     drivers.BaseDriver
	LastUsedAt time.Time
	logMu      sync.RWMutex
	logs       []models.QueryLogEntry
	logSeq     int64
}

// AppendLog adds a query log entry to the session's ring buffer (max 200 entries).
func (s *ActiveSession) AppendLog(entry models.QueryLogEntry) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	entry.ID = atomic.AddInt64(&s.logSeq, 1)
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now()
	}
	s.logs = append([]models.QueryLogEntry{entry}, s.logs...)
	if len(s.logs) > 200 {
		s.logs = s.logs[:200]
	}
}

// GetLogs returns a copy of the session's recent query log entries.
func (s *ActiveSession) GetLogs() []models.QueryLogEntry {
	s.logMu.RLock()
	defer s.logMu.RUnlock()
	out := make([]models.QueryLogEntry, len(s.logs))
	copy(out, s.logs)
	return out
}

// ClearLogs clears the session's SQL log panel.
func (s *ActiveSession) ClearLogs() {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	s.logs = nil
}

// PoolManager manages active database sessions, idle timeouts, and automatic reconnection.
type PoolManager struct {
	mu          sync.RWMutex
	sessions    map[string]*ActiveSession
	connSvc     *ConnectionService
	idleTimeout time.Duration
	stopCh      chan struct{}
}

// NewPoolManager creates a new PoolManager and starts the background idle session reaper.
func NewPoolManager(connSvc *ConnectionService, idleTimeout time.Duration) *PoolManager {
	if idleTimeout <= 0 {
		idleTimeout = 30 * time.Minute
	}
	pm := &PoolManager{
		sessions:    make(map[string]*ActiveSession),
		connSvc:     connSvc,
		idleTimeout: idleTimeout,
		stopCh:      make(chan struct{}),
	}
	go pm.reapLoop()
	return pm
}

func (pm *PoolManager) reapLoop() {
	ticker := time.NewTicker(2 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-pm.stopCh:
			return
		case <-ticker.C:
			pm.reapIdle()
		}
	}
}

func (pm *PoolManager) reapIdle() {
	now := time.Now()
	pm.mu.Lock()
	defer pm.mu.Unlock()
	for id, sess := range pm.sessions {
		if now.Sub(sess.LastUsedAt) > pm.idleTimeout {
			_ = sess.Driver.Close()
			delete(pm.sessions, id)
		}
	}
}

// Connect establishes or refreshes an active session for the given connection ID.
func (pm *PoolManager) Connect(ctx context.Context, connID string) (*ActiveSession, error) {
	pm.mu.RLock()
	if existing, ok := pm.sessions[connID]; ok {
		if err := existing.Driver.Ping(ctx); err == nil {
			existing.LastUsedAt = time.Now()
			pm.mu.RUnlock()
			return existing, nil
		}
	}
	pm.mu.RUnlock()

	cfg, err := pm.connSvc.GetByID(connID)
	if err != nil {
		return nil, fmt.Errorf("load connection %s: %w", connID, err)
	}

	drv, err := drivers.NewDriver(cfg.DBType)
	if err != nil {
		return nil, err
	}

	sess := &ActiveSession{
		Config:     *cfg,
		Driver:     drv,
		LastUsedAt: time.Now(),
	}
	drv.SetQueryLogger(sess.AppendLog)

	if err := drv.Connect(ctx, *cfg); err != nil {
		return nil, err
	}

	pm.mu.Lock()
	if old, ok := pm.sessions[connID]; ok {
		_ = old.Driver.Close()
	}
	pm.sessions[connID] = sess
	pm.mu.Unlock()

	return sess, nil
}

// GetSession retrieves an active session or connects on-demand if saved in app.db.
func (pm *PoolManager) GetSession(ctx context.Context, connID string) (*ActiveSession, error) {
	pm.mu.RLock()
	sess, ok := pm.sessions[connID]
	pm.mu.RUnlock()
	if ok {
		sess.LastUsedAt = time.Now()
		return sess, nil
	}
	return pm.Connect(ctx, connID)
}

// Disconnect closes and removes an active session.
func (pm *PoolManager) Disconnect(connID string) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if sess, ok := pm.sessions[connID]; ok {
		err := sess.Driver.Close()
		delete(pm.sessions, connID)
		return err
	}
	return nil
}

// ActiveIDs returns a map of currently connected session IDs.
func (pm *PoolManager) ActiveIDs() map[string]bool {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	out := make(map[string]bool, len(pm.sessions))
	for id := range pm.sessions {
		out[id] = true
	}
	return out
}

// CloseAll closes all active database connections on server shutdown.
func (pm *PoolManager) CloseAll() {
	close(pm.stopCh)
	pm.mu.Lock()
	defer pm.mu.Unlock()
	for id, sess := range pm.sessions {
		_ = sess.Driver.Close()
		delete(pm.sessions, id)
	}
}
