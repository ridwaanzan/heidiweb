package oracle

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

func (d *Driver) qualifiedTable(dbName, schema, table string) string {
	owner := d.resolveOwner(dbName, schema)
	return fmt.Sprintf("%s.%s", d.QuoteIdentifier(owner), d.QuoteIdentifier(table))
}

func (d *Driver) FetchTableData(ctx context.Context, params models.DataFetchParams) (*models.DataGridResult, error) {
	if params.Page < 1 {
		params.Page = 1
	}
	if params.PageSize < 1 {
		params.PageSize = 100
	}
	owner := d.resolveOwner(params.Database, params.Schema)

	ts, err := d.GetTableStructure(ctx, owner, owner, params.Table)
	if err != nil {
		return nil, err
	}

	qTable := d.qualifiedTable(owner, owner, params.Table)
	whereClause := ""
	if strings.TrimSpace(params.WhereFilter) != "" {
		whereClause = " WHERE " + params.WhereFilter
	}

	var totalRows int64
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM %s%s", qTable, whereClause)
	startCount := time.Now()
	err = d.db.QueryRowContext(ctx, countSQL).Scan(&totalRows)
	d.logQuery(owner, countSQL, time.Since(startCount), 1, err)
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
	selectSQL := fmt.Sprintf("SELECT * FROM %s%s%s OFFSET %d ROWS FETCH NEXT %d ROWS ONLY",
		qTable, whereClause, orderClause, offset, params.PageSize)

	startQuery := time.Now()
	rows, err := d.db.QueryContext(ctx, selectSQL)
	if err != nil {
		// Fallback for Oracle 11g using ROWNUM
		maxRow := offset + params.PageSize
		selectSQL = fmt.Sprintf(
			"SELECT * FROM (SELECT t.*, ROWNUM AS ORA_RN FROM (SELECT * FROM %s%s%s) t WHERE ROWNUM <= %d) WHERE ORA_RN > %d",
			qTable, whereClause, orderClause, maxRow, offset,
		)
		rows, err = d.db.QueryContext(ctx, selectSQL)
	}
	dur := time.Since(startQuery)
	if err != nil {
		d.logQuery(owner, selectSQL, dur, 0, err)
		return nil, err
	}
	defer rows.Close()

	_, dataRows, rowMaps, err := drivers.ScanSQLRows(rows, params.PageSize)
	d.logQuery(owner, selectSQL, dur, int64(len(dataRows)), err)
	if err != nil {
		return nil, err
	}

	totalPages := int(math.Ceil(float64(totalRows) / float64(params.PageSize)))
	if totalPages < 1 {
		totalPages = 1
	}

	return &models.DataGridResult{
		Database:      owner,
		Schema:        owner,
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
	owner := d.resolveOwner(mutation.Database, mutation.Schema)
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
		placeholders = append(placeholders, fmt.Sprintf(":%d", argIdx))
		args = append(args, val)
		argIdx++
	}

	if len(quotedCols) == 0 {
		return "", errors.New("at least one column value is required for Oracle INSERT")
	}

	qTable := d.qualifiedTable(owner, owner, mutation.Table)
	sqlStr := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
		qTable, strings.Join(quotedCols, ", "), strings.Join(placeholders, ", "))

	start := time.Now()
	_, err := d.db.ExecContext(ctx, sqlStr, args...)
	d.logQuery(owner, sqlStr, time.Since(start), 1, err)
	return sqlStr, err
}

func (d *Driver) UpdateRow(ctx context.Context, mutation models.RowMutation) (string, error) {
	if len(mutation.PrimaryKey) == 0 {
		return "", errors.New("primary key required for update")
	}
	owner := d.resolveOwner(mutation.Database, mutation.Schema)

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
			setParts = append(setParts, fmt.Sprintf("%s = :%d", d.QuoteIdentifier(col), argIdx))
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
		whereParts = append(whereParts, fmt.Sprintf("%s = :%d", d.QuoteIdentifier(pk), argIdx))
		args = append(args, mutation.PrimaryKey[pk])
		argIdx++
	}

	sqlStr := fmt.Sprintf("UPDATE %s SET %s WHERE %s",
		d.qualifiedTable(owner, owner, mutation.Table),
		strings.Join(setParts, ", "),
		strings.Join(whereParts, " AND "))

	start := time.Now()
	res, err := d.db.ExecContext(ctx, sqlStr, args...)
	var aff int64
	if res != nil {
		aff, _ = res.RowsAffected()
	}
	d.logQuery(owner, sqlStr, time.Since(start), aff, err)
	return sqlStr, err
}

func (d *Driver) DeleteRows(ctx context.Context, dbName, schema, table string, pkRows []map[string]string) (int64, string, error) {
	owner := d.resolveOwner(dbName, schema)
	qTable := d.qualifiedTable(owner, owner, table)
	var totalDeleted int64
	var stmts []string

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
			whereParts = append(whereParts, fmt.Sprintf("%s = :%d", d.QuoteIdentifier(k), i+1))
			args = append(args, pkMap[k])
		}
		sqlStr := fmt.Sprintf("DELETE FROM %s WHERE %s", qTable, strings.Join(whereParts, " AND "))
		start := time.Now()
		res, err := d.db.ExecContext(ctx, sqlStr, args...)
		var aff int64
		if res != nil {
			aff, _ = res.RowsAffected()
		}
		d.logQuery(owner, sqlStr, time.Since(start), aff, err)
		if err != nil {
			return totalDeleted, strings.Join(stmts, ";\n"), err
		}
		totalDeleted += aff
		stmts = append(stmts, sqlStr)
	}
	return totalDeleted, strings.Join(stmts, ";\n"), nil
}

func (d *Driver) ExecuteSQL(ctx context.Context, dbName, query string, maxRows int) (*models.QueryExecutionResult, error) {
	owner := d.resolveOwner(dbName, "")
	return drivers.ExecuteGenericSQL(ctx, d.db, owner, query, maxRows, d.logFn)
}

func (d *Driver) ExplainSQL(ctx context.Context, dbName, query string) (*models.QueryExecutionResult, error) {
	owner := d.resolveOwner(dbName, "")
	clean := strings.TrimSuffix(strings.TrimSpace(query), ";")
	_, _ = d.db.ExecContext(ctx, "EXPLAIN PLAN FOR "+clean)
	return drivers.ExecuteGenericSQL(ctx, d.db, owner, "SELECT * FROM TABLE(DBMS_XPLAN.DISPLAY())", 500, d.logFn)
}
