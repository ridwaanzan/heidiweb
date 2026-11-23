package mysql

import (
	"context"
	"fmt"
	"strings"
	"time"

	"database-manager/internal/models"
)

func (d *Driver) resolveDB(dbName, schema string) string {
	if dbName != "" {
		return dbName
	}
	if schema != "" {
		return schema
	}
	return d.cfg.DatabaseName
}

func (d *Driver) ListSchemas(ctx context.Context, dbName string) ([]string, error) {
	target := d.resolveDB(dbName, "")
	if target == "" {
		return []string{}, nil
	}
	return []string{target}, nil
}

func (d *Driver) ListTables(ctx context.Context, dbName, schema string) ([]models.TableSummary, error) {
	target := d.resolveDB(dbName, schema)
	q := `
SELECT
	TABLE_NAME,
	TABLE_SCHEMA,
	COALESCE(ENGINE, 'InnoDB'),
	COALESCE(TABLE_ROWS, 0),
	COALESCE(DATA_LENGTH, 0),
	COALESCE(INDEX_LENGTH, 0),
	COALESCE(DATA_LENGTH + INDEX_LENGTH, 0),
	COALESCE(TABLE_COLLATION, ''),
	COALESCE(CAST(CREATE_TIME AS CHAR), ''),
	COALESCE(CAST(UPDATE_TIME AS CHAR), ''),
	COALESCE(TABLE_COMMENT, '')
FROM information_schema.TABLES
WHERE TABLE_SCHEMA = ? AND TABLE_TYPE = 'BASE TABLE'
ORDER BY TABLE_NAME`

	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q, target)
	d.logQuery(target, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tables []models.TableSummary
	for rows.Next() {
		var t models.TableSummary
		if err := rows.Scan(
			&t.Name, &t.Schema, &t.Engine, &t.RowCount,
			&t.DataBytes, &t.IndexBytes, &t.TotalBytes,
			&t.Collation, &t.CreatedAt, &t.UpdatedAt, &t.Comment,
		); err == nil {
			tables = append(tables, t)
		}
	}
	return tables, nil
}

func (d *Driver) ListViews(ctx context.Context, dbName, schema string) ([]models.ViewSummary, error) {
	target := d.resolveDB(dbName, schema)
	q := `SELECT TABLE_NAME, COALESCE(VIEW_DEFINITION, '') FROM information_schema.VIEWS WHERE TABLE_SCHEMA = ? ORDER BY TABLE_NAME`
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q, target)
	d.logQuery(target, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var views []models.ViewSummary
	for rows.Next() {
		var v models.ViewSummary
		v.Schema = target
		if err := rows.Scan(&v.Name, &v.Definition); err == nil {
			views = append(views, v)
		}
	}
	return views, nil
}

func (d *Driver) ListRoutines(ctx context.Context, dbName, schema string) ([]models.RoutineSummary, error) {
	target := d.resolveDB(dbName, schema)
	q := `
SELECT ROUTINE_NAME, ROUTINE_TYPE, COALESCE(DTD_IDENTIFIER, ''), COALESCE(ROUTINE_DEFINITION, '')
FROM information_schema.ROUTINES
WHERE ROUTINE_SCHEMA = ?
ORDER BY ROUTINE_NAME`
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q, target)
	d.logQuery(target, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var routines []models.RoutineSummary
	for rows.Next() {
		var r models.RoutineSummary
		r.Schema = target
		if err := rows.Scan(&r.Name, &r.Type, &r.ReturnType, &r.Definition); err == nil {
			routines = append(routines, r)
		}
	}
	return routines, nil
}

func (d *Driver) ListTriggers(ctx context.Context, dbName, schema string) ([]models.TriggerSummary, error) {
	target := d.resolveDB(dbName, schema)
	q := `
SELECT TRIGGER_NAME, EVENT_OBJECT_TABLE, ACTION_TIMING, EVENT_MANIPULATION, COALESCE(ACTION_STATEMENT, '')
FROM information_schema.TRIGGERS
WHERE TRIGGER_SCHEMA = ?
ORDER BY TRIGGER_NAME`
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q, target)
	d.logQuery(target, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var triggers []models.TriggerSummary
	for rows.Next() {
		var t models.TriggerSummary
		t.Schema = target
		if err := rows.Scan(&t.Name, &t.TableName, &t.Timing, &t.Event, &t.Statement); err == nil {
			triggers = append(triggers, t)
		}
	}
	return triggers, nil
}

func (d *Driver) GetTableDDL(ctx context.Context, dbName, schema, table string) (string, error) {
	target := d.resolveDB(dbName, schema)
	q := fmt.Sprintf("SHOW CREATE TABLE %s.%s", d.QuoteIdentifier(target), d.QuoteIdentifier(table))
	start := time.Now()
	var tblName, createSQL string
	err := d.db.QueryRowContext(ctx, q).Scan(&tblName, &createSQL)
	d.logQuery(target, q, time.Since(start), 1, err)
	if err != nil {
		return "", err
	}
	return createSQL + ";", nil
}

func (d *Driver) GetTableStructure(ctx context.Context, dbName, schema, table string) (*models.TableStructure, error) {
	target := d.resolveDB(dbName, schema)
	ddl, _ := d.GetTableDDL(ctx, target, target, table)

	ts := &models.TableStructure{
		Database:  target,
		Schema:    target,
		TableName: table,
		DDL:       ddl,
	}

	_ = d.db.QueryRowContext(ctx, `
SELECT COALESCE(ENGINE, 'InnoDB'), COALESCE(TABLE_COLLATION, ''), COALESCE(TABLE_COMMENT, ''), COALESCE(TABLE_ROWS, 0), COALESCE(DATA_LENGTH, 0)
FROM information_schema.TABLES
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?`, target, table).
		Scan(&ts.Engine, &ts.Collation, &ts.Comment, &ts.RowCount, &ts.DataBytes)

	colSQL := `
SELECT
	ORDINAL_POSITION,
	COLUMN_NAME,
	DATA_TYPE,
	COLUMN_TYPE,
	COALESCE(CAST(CHARACTER_MAXIMUM_LENGTH AS CHAR), ''),
	IS_NULLABLE = 'YES',
	COALESCE(COLUMN_DEFAULT, ''),
	COLUMN_DEFAULT IS NOT NULL,
	COLUMN_KEY,
	COALESCE(EXTRA, ''),
	COALESCE(COLLATION_NAME, ''),
	COALESCE(COLUMN_COMMENT, '')
FROM information_schema.COLUMNS
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
ORDER BY ORDINAL_POSITION`
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, colSQL, target, table)
	d.logQuery(target, colSQL, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var col models.ColumnDef
		var colKey string
		if err := rows.Scan(
			&col.OrdinalPosition,
			&col.Name,
			&col.DataType,
			&col.ColumnType,
			&col.Length,
			&col.Nullable,
			&col.DefaultValue,
			&col.HasDefault,
			&colKey,
			&col.Extra,
			&col.Collation,
			&col.Comment,
		); err != nil {
			continue
		}
		col.IsPrimaryKey = colKey == "PRI"
		col.IsUnique = colKey == "UNI"
		col.IsAutoIncrement = strings.Contains(strings.ToLower(col.Extra), "auto_increment")
		col.IsUnsigned = strings.Contains(strings.ToLower(col.ColumnType), "unsigned")
		if col.IsPrimaryKey {
			ts.PrimaryKeys = append(ts.PrimaryKeys, col.Name)
		}
		ts.Columns = append(ts.Columns, col)
	}

	// Indexes
	idxSQL := `
SELECT INDEX_NAME, NON_UNIQUE, INDEX_TYPE, GROUP_CONCAT(COLUMN_NAME ORDER BY SEQ_IN_INDEX)
FROM information_schema.STATISTICS
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
GROUP BY INDEX_NAME, NON_UNIQUE, INDEX_TYPE
ORDER BY (INDEX_NAME = 'PRIMARY') DESC, INDEX_NAME`
	idxRows, err := d.db.QueryContext(ctx, idxSQL, target, table)
	if err == nil {
		defer idxRows.Close()
		for idxRows.Next() {
			var name, idxType, colsCSV string
			var nonUnique int
			if err := idxRows.Scan(&name, &nonUnique, &idxType, &colsCSV); err == nil {
				ts.Indexes = append(ts.Indexes, models.IndexDef{
					Name:      name,
					Columns:   strings.Split(colsCSV, ","),
					IsPrimary: name == "PRIMARY",
					IsUnique:  nonUnique == 0,
					IndexType: idxType,
				})
			}
		}
	}

	// Foreign Keys
	fkSQL := `
SELECT
	kcu.CONSTRAINT_NAME,
	kcu.COLUMN_NAME,
	kcu.REFERENCED_TABLE_SCHEMA,
	kcu.REFERENCED_TABLE_NAME,
	kcu.REFERENCED_COLUMN_NAME,
	rc.UPDATE_RULE,
	rc.DELETE_RULE
FROM information_schema.KEY_COLUMN_USAGE kcu
JOIN information_schema.REFERENTIAL_CONSTRAINTS rc
	ON rc.CONSTRAINT_SCHEMA = kcu.CONSTRAINT_SCHEMA AND rc.CONSTRAINT_NAME = kcu.CONSTRAINT_NAME
WHERE kcu.TABLE_SCHEMA = ? AND kcu.TABLE_NAME = ? AND kcu.REFERENCED_TABLE_NAME IS NOT NULL`
	fkRows, err := d.db.QueryContext(ctx, fkSQL, target, table)
	if err == nil {
		defer fkRows.Close()
		for fkRows.Next() {
			var name, col, refSchema, refTable, refCol, onUpd, onDel string
			if err := fkRows.Scan(&name, &col, &refSchema, &refTable, &refCol, &onUpd, &onDel); err == nil {
				ts.ForeignKeys = append(ts.ForeignKeys, models.ForeignKeyDef{
					Name:             name,
					Columns:          []string{col},
					ReferencedSchema: refSchema,
					ReferencedTable:  refTable,
					ReferencedCols:   []string{refCol},
					OnUpdate:         onUpd,
					OnDelete:         onDel,
				})
			}
		}
	}

	return ts, nil
}
