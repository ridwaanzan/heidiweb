package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"database-manager/internal/database"
	"database-manager/internal/drivers"
	"database-manager/internal/models"
)

// QueryService manages free-form SQL & MongoDB command execution, query history, and saved snippets.
type QueryService struct {
	appDB       *database.AppDB
	pool        *PoolManager
	maxRows     int
	queryTimout time.Duration
}

// NewQueryService creates a new QueryService.
func NewQueryService(appDB *database.AppDB, pool *PoolManager, maxRows int, queryTimeout time.Duration) *QueryService {
	if maxRows <= 0 {
		maxRows = 1000
	}
	if queryTimeout <= 0 {
		queryTimeout = 60 * time.Second
	}
	return &QueryService{
		appDB:       appDB,
		pool:        pool,
		maxRows:     maxRows,
		queryTimout: queryTimeout,
	}
}

// Execute runs a SQL script or MongoDB command and records the execution in query_history.
func (s *QueryService) Execute(ctx context.Context, connID, dbName, query string) (*models.QueryExecutionResult, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("query cannot be empty")
	}

	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return nil, err
	}

	if sess.Config.IsReadOnly && isMutatingScript(query) {
		return nil, ErrReadOnlySession
	}

	execCtx, cancel := context.WithTimeout(ctx, s.queryTimout)
	defer cancel()

	var res *models.QueryExecutionResult
	if docDrv, ok := sess.Driver.(drivers.DocumentDriver); ok {
		res, err = docDrv.RunCommand(execCtx, dbName, query)
	} else if relDrv, ok := sess.Driver.(drivers.RelationalDriver); ok {
		res, err = relDrv.ExecuteSQL(execCtx, dbName, query, s.maxRows)
	} else {
		return nil, errors.New("unsupported driver for query console")
	}

	status := "OK"
	errMsg := ""
	var durMs int64
	if err != nil {
		status = "ERROR"
		errMsg = err.Error()
	} else if res != nil {
		durMs = res.TotalDurationMs
		if res.Error != "" {
			status = "ERROR"
			errMsg = res.Error
		}
	}

	_ = s.RecordHistory(connID, dbName, query, durMs, status, errMsg)
	return res, err
}

// Explain runs EXPLAIN / EXPLAIN ANALYZE on the given SQL query.
func (s *QueryService) Explain(ctx context.Context, connID, dbName, query string) (*models.QueryExecutionResult, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("query cannot be empty")
	}
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return nil, err
	}
	relDrv, ok := sess.Driver.(drivers.RelationalDriver)
	if !ok {
		return nil, errors.New("EXPLAIN plan is supported on relational SQL databases")
	}
	return relDrv.ExplainSQL(ctx, dbName, query)
}

func (s *QueryService) RecordHistory(connID, dbName, query string, durMs int64, status, errMsg string) error {
	_, err := s.appDB.DB.Exec(`
INSERT INTO query_history (connection_id, database_name, query_text, duration_ms, status, error_message, executed_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		connID, dbName, query, durMs, status, errMsg, time.Now().UTC(),
	)
	return err
}

func (s *QueryService) ListHistory(connID string, limit int) ([]models.QueryHistoryItem, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.appDB.DB.Query(`
SELECT id, connection_id, database_name, query_text, duration_ms, status, error_message, executed_at
FROM query_history
WHERE connection_id = ? OR ? = ''
ORDER BY executed_at DESC
LIMIT ?`, connID, connID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []models.QueryHistoryItem
	for rows.Next() {
		var it models.QueryHistoryItem
		if err := rows.Scan(&it.ID, &it.ConnectionID, &it.DatabaseName, &it.QueryText, &it.DurationMs, &it.Status, &it.ErrorMessage, &it.ExecutedAt); err == nil {
			items = append(items, it)
		}
	}
	return items, nil
}

func (s *QueryService) ListSnippets(dbType models.DatabaseType) ([]models.SavedSnippet, error) {
	rows, err := s.appDB.DB.Query(`
SELECT id, title, db_type, query_text, created_at
FROM saved_snippets
WHERE db_type = ? OR db_type = 'all' OR ? = ''
ORDER BY id DESC`, string(dbType), string(dbType))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []models.SavedSnippet
	for rows.Next() {
		var sn models.SavedSnippet
		var dt string
		if err := rows.Scan(&sn.ID, &sn.Title, &dt, &sn.QueryText, &sn.CreatedAt); err == nil {
			sn.DBType = models.DatabaseType(dt)
			list = append(list, sn)
		}
	}
	return list, nil
}

func (s *QueryService) SaveSnippet(title string, dbType models.DatabaseType, queryText string) (*models.SavedSnippet, error) {
	if strings.TrimSpace(title) == "" || strings.TrimSpace(queryText) == "" {
		return nil, errors.New("title and query text are required")
	}
	now := time.Now().UTC()
	res, err := s.appDB.DB.Exec(`
INSERT INTO saved_snippets (title, db_type, query_text, created_at)
VALUES (?, ?, ?, ?)`, strings.TrimSpace(title), string(dbType), queryText, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &models.SavedSnippet{
		ID:        id,
		Title:     title,
		DBType:    dbType,
		QueryText: queryText,
		CreatedAt: now,
	}, nil
}

func (s *QueryService) DeleteSnippet(id int64) error {
	_, err := s.appDB.DB.Exec(`DELETE FROM saved_snippets WHERE id = ?`, id)
	return err
}

func isMutatingScript(script string) bool {
	stmts := drivers.SplitSQLStatements(script)
	for _, st := range stmts {
		fields := strings.Fields(st)
		if len(fields) == 0 {
			continue
		}
		kw := strings.ToUpper(fields[0])
		switch kw {
		case "INSERT", "UPDATE", "DELETE", "DROP", "ALTER", "TRUNCATE", "CREATE", "REPLACE", "GRANT", "REVOKE":
			return true
		}
	}
	return false
}
