package drivers

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"database-manager/internal/models"
)

// QueryLogFunc is a callback invoked by drivers to record SQL/Mongo commands in the bottom log panel.
type QueryLogFunc func(entry models.QueryLogEntry)

// BaseDriver defines the common lifecycle and introspection contract for all database engines.
type BaseDriver interface {
	Type() models.DatabaseType
	Connect(ctx context.Context, cfg models.ConnectionConfig) error
	Close() error
	Ping(ctx context.Context) error
	SetQueryLogger(fn QueryLogFunc)
	GetServerInfo(ctx context.Context) (*models.ServerInfo, error)
	KillProcess(ctx context.Context, processID string) error
	ListDatabases(ctx context.Context) ([]models.DatabaseItem, error)
}

// RelationalDriver defines the contract for SQL/RDBMS engines (PostgreSQL, MySQL/MariaDB, OracleDB, SQLite).
type RelationalDriver interface {
	BaseDriver
	ListSchemas(ctx context.Context, dbName string) ([]string, error)
	ListTables(ctx context.Context, dbName, schema string) ([]models.TableSummary, error)
	ListViews(ctx context.Context, dbName, schema string) ([]models.ViewSummary, error)
	ListRoutines(ctx context.Context, dbName, schema string) ([]models.RoutineSummary, error)
	ListTriggers(ctx context.Context, dbName, schema string) ([]models.TriggerSummary, error)
	GetTableStructure(ctx context.Context, dbName, schema, table string) (*models.TableStructure, error)
	GetTableDDL(ctx context.Context, dbName, schema, table string) (string, error)
	FetchTableData(ctx context.Context, params models.DataFetchParams) (*models.DataGridResult, error)
	InsertRow(ctx context.Context, mutation models.RowMutation) (string, error)
	UpdateRow(ctx context.Context, mutation models.RowMutation) (string, error)
	DeleteRows(ctx context.Context, dbName, schema, table string, pkRows []map[string]string) (int64, string, error)
	CreateTable(ctx context.Context, req models.CreateTableRequest) ([]string, error)
	AlterTable(ctx context.Context, req models.AlterTableRequest) ([]string, error)
	DropTable(ctx context.Context, dbName, schema, table string) error
	TruncateTable(ctx context.Context, dbName, schema, table string) error
	ExecuteSQL(ctx context.Context, dbName, query string, maxRows int) (*models.QueryExecutionResult, error)
	ExplainSQL(ctx context.Context, dbName, query string) (*models.QueryExecutionResult, error)
	QuoteIdentifier(ident string) string
}

// DocumentDriver defines the contract for Document/NoSQL engines (MongoDB).
type DocumentDriver interface {
	BaseDriver
	ListCollections(ctx context.Context, dbName string) ([]models.CollectionSummary, error)
	InferCollectionSchema(ctx context.Context, dbName, collection string, sampleSize int) ([]models.InferredField, error)
	ListIndexes(ctx context.Context, dbName, collection string) ([]models.MongoIndex, error)
	CreateIndex(ctx context.Context, dbName, collection, keysJSON string, unique bool, name string) error
	DropIndex(ctx context.Context, dbName, collection, indexName string) error
	CreateCollection(ctx context.Context, dbName, collection string) error
	DropCollection(ctx context.Context, dbName, collection string) error
	FindDocuments(ctx context.Context, params models.MongoFindParams) (*models.DocumentGridResult, error)
	InsertDocument(ctx context.Context, dbName, collection, docJSON string) (string, error)
	UpdateDocument(ctx context.Context, dbName, collection, idStr, docJSON string) error
	DeleteDocuments(ctx context.Context, dbName, collection string, ids []string) (int64, error)
	RunAggregation(ctx context.Context, dbName, collection, pipelineJSON string) (*models.DocumentGridResult, error)
	RunCommand(ctx context.Context, dbName, commandJSON string) (*models.QueryExecutionResult, error)
}

// QuoteDoubleQuotes quotes an identifier using ANSI SQL double quotes ("ident").
func QuoteDoubleQuotes(ident string) string {
	clean := strings.ReplaceAll(ident, `"`, `""`)
	return `"` + clean + `"`
}

// QuoteBackticks quotes an identifier using MySQL/MariaDB backticks (`ident`).
func QuoteBackticks(ident string) string {
	clean := strings.ReplaceAll(ident, "`", "``")
	return "`" + clean + "`"
}

// ScanSQLRows reads up to maxRows from *sql.Rows and converts values into DataCell slices and string maps.
func ScanSQLRows(rows *sql.Rows, maxRows int) ([]string, [][]models.DataCell, []map[string]string, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, nil, err
	}
	if maxRows <= 0 {
		maxRows = 1000
	}

	var dataRows [][]models.DataCell
	var rowMaps []map[string]string
	count := 0

	for rows.Next() {
		if count >= maxRows {
			break
		}
		rawVals := make([]any, len(cols))
		dest := make([]any, len(cols))
		for i := range rawVals {
			dest[i] = &rawVals[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return cols, dataRows, rowMaps, err
		}

		cellRow := make([]models.DataCell, len(cols))
		rowMap := make(map[string]string, len(cols))
		for i, colName := range cols {
			cell := FormatSQLValue(rawVals[i])
			cellRow[i] = cell
			if cell.IsNull {
				rowMap[colName] = ""
			} else {
				rowMap[colName] = cell.Value
			}
		}
		dataRows = append(dataRows, cellRow)
		rowMaps = append(rowMaps, rowMap)
		count++
	}

	return cols, dataRows, rowMaps, rows.Err()
}

// FormatSQLValue converts a raw database driver value into a display-ready DataCell.
func FormatSQLValue(v any) models.DataCell {
	if v == nil {
		return models.DataCell{Value: "NULL", IsNull: true}
	}
	switch val := v.(type) {
	case []byte:
		if utf8.Valid(val) {
			s := string(val)
			trimmed := strings.TrimSpace(s)
			isJSON := (strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}")) ||
				(strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]"))
			return models.DataCell{Value: s, IsJSON: isJSON}
		}
		preview := hex.EncodeToString(val)
		if len(preview) > 64 {
			preview = preview[:64] + "..."
		}
		return models.DataCell{
			Value:  fmt.Sprintf("0x%s (%d B)", preview, len(val)),
			IsBlob: true,
		}
	case time.Time:
		return models.DataCell{Value: val.Format("2006-01-02 15:04:05")}
	case string:
		trimmed := strings.TrimSpace(val)
		isJSON := (strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}")) ||
			(strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]"))
		return models.DataCell{Value: val, IsJSON: isJSON}
	default:
		return models.DataCell{Value: fmt.Sprintf("%v", val)}
	}
}

// SplitSQLStatements splits a multi-statement SQL script on semicolons while ignoring semicolons inside quotes or comments.
func SplitSQLStatements(script string) []string {
	var stmts []string
	var buf strings.Builder
	inSingleQuote := false
	inDoubleQuote := false
	inBacktick := false
	inLineComment := false
	inBlockComment := false

	runes := []rune(script)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		var next rune
		if i+1 < len(runes) {
			next = runes[i+1]
		}

		if inLineComment {
			if c == '\n' {
				inLineComment = false
			}
			buf.WriteRune(c)
			continue
		}
		if inBlockComment {
			if c == '*' && next == '/' {
				inBlockComment = false
				buf.WriteRune(c)
				buf.WriteRune(next)
				i++
				continue
			}
			buf.WriteRune(c)
			continue
		}

		if !inSingleQuote && !inDoubleQuote && !inBacktick {
			if c == '-' && next == '-' {
				inLineComment = true
				buf.WriteRune(c)
				continue
			}
			if c == '/' && next == '*' {
				inBlockComment = true
				buf.WriteRune(c)
				continue
			}
		}

		if c == '\'' && !inDoubleQuote && !inBacktick {
			if inSingleQuote && next == '\'' {
				buf.WriteRune(c)
				buf.WriteRune(next)
				i++
				continue
			}
			inSingleQuote = !inSingleQuote
		} else if c == '"' && !inSingleQuote && !inBacktick {
			inDoubleQuote = !inDoubleQuote
		} else if c == '`' && !inSingleQuote && !inDoubleQuote {
			inBacktick = !inBacktick
		}

		if c == ';' && !inSingleQuote && !inDoubleQuote && !inBacktick {
			stmt := strings.TrimSpace(buf.String())
			if stmt != "" {
				stmts = append(stmts, stmt)
			}
			buf.Reset()
			continue
		}
		buf.WriteRune(c)
	}

	if last := strings.TrimSpace(buf.String()); last != "" {
		stmts = append(stmts, last)
	}
	return stmts
}

// IsQueryReturningRows inspects the leading keyword of a SQL statement to decide between db.QueryContext and db.ExecContext.
func IsQueryReturningRows(stmt string) bool {
	cleaned := strings.TrimSpace(stmt)
	for strings.HasPrefix(cleaned, "--") || strings.HasPrefix(cleaned, "/*") {
		if strings.HasPrefix(cleaned, "--") {
			if idx := strings.IndexByte(cleaned, '\n'); idx >= 0 {
				cleaned = strings.TrimSpace(cleaned[idx+1:])
			} else {
				break
			}
		} else if strings.HasPrefix(cleaned, "/*") {
			if idx := strings.Index(cleaned, "*/"); idx >= 0 {
				cleaned = strings.TrimSpace(cleaned[idx+2:])
			} else {
				break
			}
		}
	}
	fields := strings.Fields(cleaned)
	if len(fields) == 0 {
		return false
	}
	kw := strings.ToUpper(fields[0])
	switch kw {
	case "SELECT", "SHOW", "DESCRIBE", "DESC", "EXPLAIN", "PRAGMA", "WITH", "VALUES", "TABLE":
		return true
	default:
		return strings.Contains(strings.ToUpper(cleaned), " RETURNING ")
	}
}

// ExecuteGenericSQL executes a multi-statement SQL script against a *sql.DB and logs each statement.
func ExecuteGenericSQL(ctx context.Context, db *sql.DB, dbName, script string, maxRows int, logFn QueryLogFunc) (*models.QueryExecutionResult, error) {
	startTotal := time.Now()
	stmts := SplitSQLStatements(script)
	res := &models.QueryExecutionResult{
		Query:      script,
		Database:   dbName,
		ExecutedAt: startTotal,
	}

	for idx, stmt := range stmts {
		stStart := time.Now()
		rs := models.ResultSet{
			Index:     idx + 1,
			Statement: stmt,
		}

		if IsQueryReturningRows(stmt) {
			rs.IsSelect = true
			rows, err := db.QueryContext(ctx, stmt)
			dur := time.Since(stStart).Milliseconds()
			rs.DurationMs = dur
			if err != nil {
				rs.Error = err.Error()
				res.Error = err.Error()
				res.ResultSets = append(res.ResultSets, rs)
				if logFn != nil {
					logFn(models.QueryLogEntry{
						Timestamp:  time.Now(),
						Database:   dbName,
						Query:      stmt,
						DurationMs: dur,
						Status:     "ERROR",
						Error:      err.Error(),
					})
				}
				break
			}
			cols, dataRows, _, scanErr := ScanSQLRows(rows, maxRows)
			_ = rows.Close()
			if scanErr != nil {
				rs.Error = scanErr.Error()
				res.Error = scanErr.Error()
			}
			rs.Columns = cols
			rs.Rows = dataRows
			rs.RowCount = len(dataRows)
			if logFn != nil {
				logFn(models.QueryLogEntry{
					Timestamp:  time.Now(),
					Database:   dbName,
					Query:      stmt,
					DurationMs: dur,
					RowCount:   int64(len(dataRows)),
					Status:     "OK",
				})
			}
		} else {
			execRes, err := db.ExecContext(ctx, stmt)
			dur := time.Since(stStart).Milliseconds()
			rs.DurationMs = dur
			if err != nil {
				rs.Error = err.Error()
				res.Error = err.Error()
				res.ResultSets = append(res.ResultSets, rs)
				if logFn != nil {
					logFn(models.QueryLogEntry{
						Timestamp:  time.Now(),
						Database:   dbName,
						Query:      stmt,
						DurationMs: dur,
						Status:     "ERROR",
						Error:      err.Error(),
					})
				}
				break
			}
			aff, _ := execRes.RowsAffected()
			rs.AffectedRows = aff
			res.TotalAffected += aff
			if logFn != nil {
				logFn(models.QueryLogEntry{
					Timestamp:  time.Now(),
					Database:   dbName,
					Query:      stmt,
					DurationMs: dur,
					RowCount:   aff,
					Status:     "OK",
				})
			}
		}
		res.ResultSets = append(res.ResultSets, rs)
	}

	res.TotalDurationMs = time.Since(startTotal).Milliseconds()
	return res, nil
}
