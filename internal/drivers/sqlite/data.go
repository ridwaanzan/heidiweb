package sqlite

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"database-manager/internal/drivers"
	"database-manager/internal/models"
)

func (d *Driver) FetchTableData(ctx context.Context, params models.DataFetchParams) (*models.DataGridResult, error) {
	if params.Page < 1 {
		params.Page = 1
	}
	if params.PageSize < 1 {
		params.PageSize = 100
	}

	ts, err := d.GetTableStructure(ctx, params.Database, params.Schema, params.Table)
	if err != nil {
		return nil, err
	}

	quotedTable := d.QuoteIdentifier(params.Table)
	whereClause := ""
	if strings.TrimSpace(params.WhereFilter) != "" {
		whereClause = " WHERE " + params.WhereFilter
	}

	var totalRows int64
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM %s%s", quotedTable, whereClause)
	startCount := time.Now()
	err = d.db.QueryRowContext(ctx, countSQL).Scan(&totalRows)
	d.logQuery(countSQL, time.Since(startCount), 1, err)
	if err != nil {
		return nil, fmt.Errorf("count query failed: %w", err)
	}

	orderClause := ""
	if strings.TrimSpace(params.SortColumn) != "" {
		dir := "ASC"
		if strings.EqualFold(params.SortDir, "DESC") {
			dir = "DESC"
		}
		orderClause = fmt.Sprintf(" ORDER BY %s %s", d.QuoteIdentifier(params.SortColumn), dir)
	}

	offset := (params.Page - 1) * params.PageSize
	selectSQL := fmt.Sprintf("SELECT * FROM %s%s%s LIMIT %d OFFSET %d",
		quotedTable, whereClause, orderClause, params.PageSize, offset)

	startQuery := time.Now()
	rows, err := d.db.QueryContext(ctx, selectSQL)
	dur := time.Since(startQuery)
	if err != nil {
		d.logQuery(selectSQL, dur, 0, err)
		return nil, err
	}
	defer rows.Close()

	_, dataRows, rowMaps, err := drivers.ScanSQLRows(rows, params.PageSize)
	d.logQuery(selectSQL, dur, int64(len(dataRows)), err)
	if err != nil {
		return nil, err
	}

	totalPages := int(math.Ceil(float64(totalRows) / float64(params.PageSize)))
	if totalPages < 1 {
		totalPages = 1
	}

	return &models.DataGridResult{
		Database:      "main",
		Schema:        "main",
		Table:         params.Table,
		Columns:       ts.Columns,
		PrimaryKeys:   ts.PrimaryKeys,
		Rows:          dataRows,
		RowMaps:       rowMaps,
		TotalRows:     totalRows,
		Page:          params.Page,
		PageSize:      params.PageSize,
		TotalPages:    totalPages,
		SortColumn:    params.SortColumn,
		SortDir:       params.SortDir,
		WhereFilter:   params.WhereFilter,
		ExecutedQuery: selectSQL,
		DurationMs:    dur.Milliseconds(),
	}, nil
}

func (d *Driver) InsertRow(ctx context.Context, mutation models.RowMutation) (string, error) {
	if len(mutation.Values) == 0 && len(mutation.NullColumns) == 0 {
		return "", errors.New("no column values provided for insert")
	}

	var cols []string
	for k := range mutation.Values {
		cols = append(cols, k)
	}
	sort.Strings(cols)

	var quotedCols []string
	var placeholders []string
	var args []any

	for _, col := range cols {
		if mutation.NullColumns[col] {
			continue
		}
		val := mutation.Values[col]
		if val == "" && strings.EqualFold(col, "id") {
			continue
		}
		quotedCols = append(quotedCols, d.QuoteIdentifier(col))
		placeholders = append(placeholders, "?")
		args = append(args, val)
	}

	var sqlStr string
	if len(quotedCols) == 0 {
		sqlStr = fmt.Sprintf("INSERT INTO %s DEFAULT VALUES", d.QuoteIdentifier(mutation.Table))
	} else {
		sqlStr = fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
			d.QuoteIdentifier(mutation.Table),
			strings.Join(quotedCols, ", "),
			strings.Join(placeholders, ", "))
	}

	start := time.Now()
	_, err := d.db.ExecContext(ctx, sqlStr, args...)
	d.logQuery(sqlStr, time.Since(start), 1, err)
	return sqlStr, err
}

func (d *Driver) UpdateRow(ctx context.Context, mutation models.RowMutation) (string, error) {
	if len(mutation.PrimaryKey) == 0 {
		return "", errors.New("primary key values required to update row safely")
	}
	if len(mutation.Values) == 0 && len(mutation.NullColumns) == 0 {
		return "", errors.New("no column changes provided")
	}

	var setParts []string
	var args []any

	var cols []string
	for k := range mutation.Values {
		cols = append(cols, k)
	}
	for k := range mutation.NullColumns {
		if _, exists := mutation.Values[k]; !exists {
			cols = append(cols, k)
		}
	}
	sort.Strings(cols)

	for _, col := range cols {
		if mutation.NullColumns[col] {
			setParts = append(setParts, fmt.Sprintf("%s = NULL", d.QuoteIdentifier(col)))
		} else {
			setParts = append(setParts, fmt.Sprintf("%s = ?", d.QuoteIdentifier(col)))
			args = append(args, mutation.Values[col])
		}
	}

	var whereParts []string
	var pkCols []string
	for k := range mutation.PrimaryKey {
		pkCols = append(pkCols, k)
	}
	sort.Strings(pkCols)
	for _, pk := range pkCols {
		whereParts = append(whereParts, fmt.Sprintf("%s = ?", d.QuoteIdentifier(pk)))
		args = append(args, mutation.PrimaryKey[pk])
	}

	sqlStr := fmt.Sprintf("UPDATE %s SET %s WHERE %s",
		d.QuoteIdentifier(mutation.Table),
		strings.Join(setParts, ", "),
		strings.Join(whereParts, " AND "))

	start := time.Now()
	res, err := d.db.ExecContext(ctx, sqlStr, args...)
	var aff int64
	if res != nil {
		aff, _ = res.RowsAffected()
	}
	d.logQuery(sqlStr, time.Since(start), aff, err)
	return sqlStr, err
}

func (d *Driver) DeleteRows(ctx context.Context, dbName, schema, table string, pkRows []map[string]string) (int64, string, error) {
	if len(pkRows) == 0 {
		return 0, "", errors.New("no rows selected for deletion")
	}

	var totalDeleted int64
	var executedStmts []string

	for _, pkMap := range pkRows {
		if len(pkMap) == 0 {
			continue
		}
		var whereParts []string
		var args []any
		var pkCols []string
		for k := range pkMap {
			pkCols = append(pkCols, k)
		}
		sort.Strings(pkCols)
		for _, k := range pkCols {
			whereParts = append(whereParts, fmt.Sprintf("%s = ?", d.QuoteIdentifier(k)))
			args = append(args, pkMap[k])
		}
		sqlStr := fmt.Sprintf("DELETE FROM %s WHERE %s",
			d.QuoteIdentifier(table),
			strings.Join(whereParts, " AND "))
		start := time.Now()
		res, err := d.db.ExecContext(ctx, sqlStr, args...)
		var aff int64
		if res != nil {
			aff, _ = res.RowsAffected()
		}
		d.logQuery(sqlStr, time.Since(start), aff, err)
		if err != nil {
			return totalDeleted, strings.Join(executedStmts, ";\n"), err
		}
		totalDeleted += aff
		executedStmts = append(executedStmts, sqlStr)
	}

	return totalDeleted, strings.Join(executedStmts, ";\n"), nil
}

func (d *Driver) ExecuteSQL(ctx context.Context, dbName, query string, maxRows int) (*models.QueryExecutionResult, error) {
	return drivers.ExecuteGenericSQL(ctx, d.db, "main", query, maxRows, d.logFn)
}

func (d *Driver) ExplainSQL(ctx context.Context, dbName, query string) (*models.QueryExecutionResult, error) {
	explainStmt := "EXPLAIN QUERY PLAN " + strings.TrimSpace(query)
	return drivers.ExecuteGenericSQL(ctx, d.db, "main", explainStmt, 500, d.logFn)
}
