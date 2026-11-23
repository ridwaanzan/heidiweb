package postgres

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

func (d *Driver) qualifiedTable(schema, table string) string {
	if schema == "" {
		schema = "public"
	}
	return fmt.Sprintf("%s.%s", d.QuoteIdentifier(schema), d.QuoteIdentifier(table))
}

func (d *Driver) FetchTableData(ctx context.Context, params models.DataFetchParams) (*models.DataGridResult, error) {
	if params.Page < 1 {
		params.Page = 1
	}
	if params.PageSize < 1 {
		params.PageSize = 100
	}
	if params.Schema == "" {
		params.Schema = "public"
	}

	pool, err := d.getDB(ctx, params.Database)
	if err != nil {
		return nil, err
	}

	ts, err := d.GetTableStructure(ctx, params.Database, params.Schema, params.Table)
	if err != nil {
		return nil, err
	}

	qTable := d.qualifiedTable(params.Schema, params.Table)
	whereClause := ""
	if strings.TrimSpace(params.WhereFilter) != "" {
		whereClause = " WHERE " + params.WhereFilter
	}

	var totalRows int64
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM %s%s", qTable, whereClause)
	startCount := time.Now()
	err = pool.QueryRowContext(ctx, countSQL).Scan(&totalRows)
	d.logQuery(params.Database, countSQL, time.Since(startCount), 1, err)
	if err != nil {
		return nil, err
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
		qTable, whereClause, orderClause, params.PageSize, offset)

	startQuery := time.Now()
	rows, err := pool.QueryContext(ctx, selectSQL)
	dur := time.Since(startQuery)
	if err != nil {
		d.logQuery(params.Database, selectSQL, dur, 0, err)
		return nil, err
	}
	defer rows.Close()

	_, dataRows, rowMaps, err := drivers.ScanSQLRows(rows, params.PageSize)
	d.logQuery(params.Database, selectSQL, dur, int64(len(dataRows)), err)
	if err != nil {
		return nil, err
	}

	totalPages := int(math.Ceil(float64(totalRows) / float64(params.PageSize)))
	if totalPages < 1 {
		totalPages = 1
	}

	return &models.DataGridResult{
		Database:      params.Database,
		Schema:        params.Schema,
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
	pool, err := d.getDB(ctx, mutation.Database)
	if err != nil {
		return "", err
	}

	var cols []string
	for k := range mutation.Values {
		cols = append(cols, k)
	}
	sort.Strings(cols)

	var quotedCols []string
	var placeholders []string
	var args []any
	argIdx := 1

	for _, col := range cols {
		if mutation.NullColumns[col] {
			continue
		}
		val := mutation.Values[col]
		if val == "" && strings.EqualFold(col, "id") {
			continue
		}
		quotedCols = append(quotedCols, d.QuoteIdentifier(col))
		placeholders = append(placeholders, fmt.Sprintf("$%d", argIdx))
		args = append(args, val)
		argIdx++
	}

	qTable := d.qualifiedTable(mutation.Schema, mutation.Table)
	var sqlStr string
	if len(quotedCols) == 0 {
		sqlStr = fmt.Sprintf("INSERT INTO %s DEFAULT VALUES", qTable)
	} else {
		sqlStr = fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
			qTable, strings.Join(quotedCols, ", "), strings.Join(placeholders, ", "))
	}

	start := time.Now()
	_, err = pool.ExecContext(ctx, sqlStr, args...)
	d.logQuery(mutation.Database, sqlStr, time.Since(start), 1, err)
	return sqlStr, err
}

func (d *Driver) UpdateRow(ctx context.Context, mutation models.RowMutation) (string, error) {
	if len(mutation.PrimaryKey) == 0 {
		return "", errors.New("primary key required for update")
	}
	pool, err := d.getDB(ctx, mutation.Database)
	if err != nil {
		return "", err
	}

	var cols []string
	for k := range mutation.Values {
		cols = append(cols, k)
	}
	for k := range mutation.NullColumns {
		if _, ok := mutation.Values[k]; !ok {
			cols = append(cols, k)
		}
	}
	sort.Strings(cols)

	var setParts []string
	var args []any
	argIdx := 1

	for _, col := range cols {
		if mutation.NullColumns[col] {
			setParts = append(setParts, fmt.Sprintf("%s = NULL", d.QuoteIdentifier(col)))
		} else {
			setParts = append(setParts, fmt.Sprintf("%s = $%d", d.QuoteIdentifier(col), argIdx))
			args = append(args, mutation.Values[col])
			argIdx++
		}
	}

	var whereParts []string
	var pkCols []string
	for k := range mutation.PrimaryKey {
		pkCols = append(pkCols, k)
	}
	sort.Strings(pkCols)
	for _, pk := range pkCols {
		whereParts = append(whereParts, fmt.Sprintf("%s = $%d", d.QuoteIdentifier(pk), argIdx))
		args = append(args, mutation.PrimaryKey[pk])
		argIdx++
	}

	sqlStr := fmt.Sprintf("UPDATE %s SET %s WHERE %s",
		d.qualifiedTable(mutation.Schema, mutation.Table),
		strings.Join(setParts, ", "),
		strings.Join(whereParts, " AND "))

	start := time.Now()
	res, err := pool.ExecContext(ctx, sqlStr, args...)
	var aff int64
	if res != nil {
		aff, _ = res.RowsAffected()
	}
	d.logQuery(mutation.Database, sqlStr, time.Since(start), aff, err)
	return sqlStr, err
}

func (d *Driver) DeleteRows(ctx context.Context, dbName, schema, table string, pkRows []map[string]string) (int64, string, error) {
	pool, err := d.getDB(ctx, dbName)
	if err != nil {
		return 0, "", err
	}

	var totalDeleted int64
	var stmts []string
	qTable := d.qualifiedTable(schema, table)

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
		for i, k := range pkCols {
			whereParts = append(whereParts, fmt.Sprintf("%s = $%d", d.QuoteIdentifier(k), i+1))
			args = append(args, pkMap[k])
		}
		sqlStr := fmt.Sprintf("DELETE FROM %s WHERE %s", qTable, strings.Join(whereParts, " AND "))
		start := time.Now()
		res, err := pool.ExecContext(ctx, sqlStr, args...)
		var aff int64
		if res != nil {
			aff, _ = res.RowsAffected()
		}
		d.logQuery(dbName, sqlStr, time.Since(start), aff, err)
		if err != nil {
			return totalDeleted, strings.Join(stmts, ";\n"), err
		}
		totalDeleted += aff
		stmts = append(stmts, sqlStr)
	}
	return totalDeleted, strings.Join(stmts, ";\n"), nil
}

func (d *Driver) ExecuteSQL(ctx context.Context, dbName, query string, maxRows int) (*models.QueryExecutionResult, error) {
	pool, err := d.getDB(ctx, dbName)
	if err != nil {
		return nil, err
	}
	return drivers.ExecuteGenericSQL(ctx, pool, dbName, query, maxRows, d.logFn)
}

func (d *Driver) ExplainSQL(ctx context.Context, dbName, query string) (*models.QueryExecutionResult, error) {
	pool, err := d.getDB(ctx, dbName)
	if err != nil {
		return nil, err
	}
	explainStmt := "EXPLAIN (ANALYZE, BUFFERS, FORMAT TEXT) " + strings.TrimSpace(query)
	return drivers.ExecuteGenericSQL(ctx, pool, dbName, explainStmt, 500, d.logFn)
}
