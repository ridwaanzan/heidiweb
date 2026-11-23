package services

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"database-manager/internal/drivers"
	"database-manager/internal/models"
)

// ExportParams defines the options for exporting table/collection data or SQL dumps.
type ExportParams struct {
	Database    string `json:"database"`
	Schema      string `json:"schema"`
	Table       string `json:"table"`
	Format      string `json:"format"` // "sql", "csv", "json", "markdown"
	IncludeDDL  bool   `json:"include_ddl"`
	IncludeData bool   `json:"include_data"`
	WhereFilter string `json:"where_filter"`
	MaxRows     int    `json:"max_rows"`
}

// ExportService handles data export (CSV, JSON, SQL Dump, Markdown) and import (.sql, .csv, .json).
type ExportService struct {
	pool *PoolManager
}

// NewExportService creates a new ExportService.
func NewExportService(pool *PoolManager) *ExportService {
	return &ExportService{pool: pool}
}

// StreamExport writes the exported table or collection data directly to w.
func (s *ExportService) StreamExport(ctx context.Context, connID string, params ExportParams, w io.Writer) error {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return err
	}
	if params.MaxRows <= 0 {
		params.MaxRows = 10000
	}

	if docDrv, ok := sess.Driver.(drivers.DocumentDriver); ok {
		return s.exportMongoCollection(ctx, docDrv, params, w)
	}

	relDrv, ok := sess.Driver.(drivers.RelationalDriver)
	if !ok {
		return errors.New("unsupported driver for export")
	}

	grid, err := relDrv.FetchTableData(ctx, models.DataFetchParams{
		Database:    params.Database,
		Schema:      params.Schema,
		Table:       params.Table,
		Page:        1,
		PageSize:    params.MaxRows,
		WhereFilter: params.WhereFilter,
	})
	if err != nil {
		return err
	}

	var colNames []string
	for _, col := range grid.Columns {
		colNames = append(colNames, col.Name)
	}

	format := strings.ToLower(strings.TrimSpace(params.Format))
	switch format {
	case "csv":
		cw := csv.NewWriter(w)
		if err := cw.Write(colNames); err != nil {
			return err
		}
		for _, row := range grid.Rows {
			rec := make([]string, len(row))
			for i, cell := range row {
				if cell.IsNull {
					rec[i] = ""
				} else {
					rec[i] = cell.Value
				}
			}
			if err := cw.Write(rec); err != nil {
				return err
			}
		}
		cw.Flush()
		return cw.Error()

	case "json":
		var records []map[string]any
		for _, row := range grid.Rows {
			obj := make(map[string]any, len(colNames))
			for i, colName := range colNames {
				if i < len(row) {
					if row[i].IsNull {
						obj[colName] = nil
					} else {
						obj[colName] = row[i].Value
					}
				}
			}
			records = append(records, obj)
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(records)

	case "markdown", "md":
		_, _ = fmt.Fprintf(w, "| %s |\n", strings.Join(colNames, " | "))
		sep := make([]string, len(colNames))
		for i := range sep {
			sep[i] = "---"
		}
		_, _ = fmt.Fprintf(w, "| %s |\n", strings.Join(sep, " | "))
		for _, row := range grid.Rows {
			vals := make([]string, len(colNames))
			for i := range colNames {
				if i < len(row) {
					vals[i] = strings.ReplaceAll(row[i].Value, "|", "\\|")
				}
			}
			_, _ = fmt.Fprintf(w, "| %s |\n", strings.Join(vals, " | "))
		}
		return nil

	default: // "sql" dump
		_, _ = fmt.Fprintf(w, "-- Database Manager SQL Dump\n-- Connection: %s (%s)\n-- Table: %s\n-- Generated: %s\n\n",
			sess.Config.Name, sess.Config.DBType.Label(), params.Table, time.Now().Format(time.RFC3339))

		if params.IncludeDDL {
			ddl, err := relDrv.GetTableDDL(ctx, params.Database, params.Schema, params.Table)
			if err == nil && ddl != "" {
				_, _ = fmt.Fprintf(w, "%s\n\n", ddl)
			}
		}
		if params.IncludeData {
			quotedCols := make([]string, len(colNames))
			for i, c := range colNames {
				quotedCols[i] = relDrv.QuoteIdentifier(c)
			}
			quotedTable := relDrv.QuoteIdentifier(params.Table)
			for _, row := range grid.Rows {
				vals := make([]string, len(colNames))
				for i := range colNames {
					if i >= len(row) || row[i].IsNull {
						vals[i] = "NULL"
					} else {
						escaped := strings.ReplaceAll(row[i].Value, "'", "''")
						vals[i] = "'" + escaped + "'"
					}
				}
				_, _ = fmt.Fprintf(w, "INSERT INTO %s (%s) VALUES (%s);\n",
					quotedTable, strings.Join(quotedCols, ", "), strings.Join(vals, ", "))
			}
		}
		return nil
	}
}

func (s *ExportService) exportMongoCollection(ctx context.Context, docDrv drivers.DocumentDriver, params ExportParams, w io.Writer) error {
	res, err := docDrv.FindDocuments(ctx, models.MongoFindParams{
		Database:   params.Database,
		Collection: params.Table,
		FilterJSON: params.WhereFilter,
		Page:       1,
		PageSize:   params.MaxRows,
	})
	if err != nil {
		return err
	}

	if strings.EqualFold(params.Format, "csv") {
		cw := csv.NewWriter(w)
		_ = cw.Write(res.Columns)
		for _, doc := range res.Documents {
			row := make([]string, len(res.Columns))
			for i, col := range res.Columns {
				row[i] = doc.Fields[col]
			}
			_ = cw.Write(row)
		}
		cw.Flush()
		return cw.Error()
	}

	// Default JSON array export for MongoDB
	_, _ = io.WriteString(w, "[\n")
	for i, doc := range res.Documents {
		_, _ = io.WriteString(w, "  "+doc.RawJSON)
		if i < len(res.Documents)-1 {
			_, _ = io.WriteString(w, ",\n")
		} else {
			_, _ = io.WriteString(w, "\n")
		}
	}
	_, _ = io.WriteString(w, "]\n")
	return nil
}

// ImportData imports SQL scripts, CSV rows, or JSON arrays into a target table or MongoDB collection.
func (s *ExportService) ImportData(ctx context.Context, connID, dbName, schema, table, format string, content io.Reader) (int64, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return 0, err
	}
	if sess.Config.IsReadOnly {
		return 0, ErrReadOnlySession
	}

	rawBytes, err := io.ReadAll(content)
	if err != nil {
		return 0, err
	}

	normFormat := strings.ToLower(strings.TrimSpace(format))
	if docDrv, ok := sess.Driver.(drivers.DocumentDriver); ok {
		var docs []json.RawMessage
		if err := json.Unmarshal(rawBytes, &docs); err != nil {
			// Single JSON object fallback
			_, err := docDrv.InsertDocument(ctx, dbName, table, string(rawBytes))
			if err != nil {
				return 0, err
			}
			return 1, nil
		}
		var inserted int64
		for _, d := range docs {
			if _, err := docDrv.InsertDocument(ctx, dbName, table, string(d)); err != nil {
				return inserted, err
			}
			inserted++
		}
		return inserted, nil
	}

	relDrv, ok := sess.Driver.(drivers.RelationalDriver)
	if !ok {
		return 0, errors.New("unsupported driver for import")
	}

	switch normFormat {
	case "sql":
		execRes, err := relDrv.ExecuteSQL(ctx, dbName, string(rawBytes), 100)
		if err != nil {
			return 0, err
		}
		if execRes.Error != "" {
			return execRes.TotalAffected, errors.New(execRes.Error)
		}
		return int64(len(execRes.ResultSets)), nil

	case "csv":
		cr := csv.NewReader(strings.NewReader(string(rawBytes)))
		headers, err := cr.Read()
		if err != nil {
			return 0, fmt.Errorf("read CSV header: %w", err)
		}
		var inserted int64
		for {
			record, err := cr.Read()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return inserted, err
			}
			vals := make(map[string]string, len(headers))
			for i, h := range headers {
				if i < len(record) {
					vals[strings.TrimSpace(h)] = record[i]
				}
			}
			if _, err := relDrv.InsertRow(ctx, models.RowMutation{
				Database: dbName,
				Schema:   schema,
				Table:    table,
				Values:   vals,
			}); err != nil {
				return inserted, err
			}
			inserted++
		}
		return inserted, nil

	case "json":
		var rows []map[string]any
		if err := json.Unmarshal(rawBytes, &rows); err != nil {
			return 0, fmt.Errorf("parse JSON array: %w", err)
		}
		var inserted int64
		for _, r := range rows {
			vals := make(map[string]string, len(r))
			nulls := make(map[string]bool)
			for k, v := range r {
				if v == nil {
					nulls[k] = true
				} else {
					vals[k] = fmt.Sprintf("%v", v)
				}
			}
			if _, err := relDrv.InsertRow(ctx, models.RowMutation{
				Database:    dbName,
				Schema:      schema,
				Table:       table,
				Values:      vals,
				NullColumns: nulls,
			}); err != nil {
				return inserted, err
			}
			inserted++
		}
		return inserted, nil

	default:
		return 0, fmt.Errorf("unsupported import format: %s", format)
	}
}
