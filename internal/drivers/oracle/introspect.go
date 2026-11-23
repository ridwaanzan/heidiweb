package oracle

import (
	"context"
	"fmt"
	"strings"
	"time"

	"database-manager/internal/models"
)

func (d *Driver) ListSchemas(ctx context.Context, dbName string) ([]string, error) {
	owner := d.resolveOwner(dbName, "")
	return []string{owner}, nil
}

func (d *Driver) ListTables(ctx context.Context, dbName, schema string) ([]models.TableSummary, error) {
	owner := d.resolveOwner(dbName, schema)
	q := `
SELECT
	t.TABLE_NAME,
	t.OWNER,
	COALESCE(t.TABLESPACE_NAME, 'USERS'),
	COALESCE(t.NUM_ROWS, 0),
	COALESCE(t.BLOCKS * 8192, 0),
	COALESCE(TO_CHAR(t.LAST_ANALYZED, 'YYYY-MM-DD HH24:MI:SS'), ''),
	COALESCE(c.COMMENTS, '')
FROM ALL_TABLES t
LEFT JOIN ALL_TAB_COMMENTS c ON c.OWNER = t.OWNER AND c.TABLE_NAME = t.TABLE_NAME
WHERE t.OWNER = :1
ORDER BY t.TABLE_NAME`

	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q, owner)
	d.logQuery(owner, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tables []models.TableSummary
	for rows.Next() {
		var t models.TableSummary
		if err := rows.Scan(&t.Name, &t.Schema, &t.Engine, &t.RowCount, &t.DataBytes, &t.UpdatedAt, &t.Comment); err == nil {
			t.TotalBytes = t.DataBytes
			t.Collation = "AL32UTF8"
			tables = append(tables, t)
		}
	}
	return tables, nil
}

func (d *Driver) ListViews(ctx context.Context, dbName, schema string) ([]models.ViewSummary, error) {
	owner := d.resolveOwner(dbName, schema)
	q := `SELECT VIEW_NAME FROM ALL_VIEWS WHERE OWNER = :1 ORDER BY VIEW_NAME`
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q, owner)
	d.logQuery(owner, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var views []models.ViewSummary
	for rows.Next() {
		var v models.ViewSummary
		v.Schema = owner
		if err := rows.Scan(&v.Name); err == nil {
			views = append(views, v)
		}
	}
	return views, nil
}

func (d *Driver) ListRoutines(ctx context.Context, dbName, schema string) ([]models.RoutineSummary, error) {
	owner := d.resolveOwner(dbName, schema)
	q := `
SELECT OBJECT_NAME, OBJECT_TYPE, STATUS
FROM ALL_OBJECTS
WHERE OWNER = :1 AND OBJECT_TYPE IN ('PROCEDURE', 'FUNCTION', 'PACKAGE')
ORDER BY OBJECT_NAME`
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q, owner)
	d.logQuery(owner, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var routines []models.RoutineSummary
	for rows.Next() {
		var r models.RoutineSummary
		r.Schema = owner
		if err := rows.Scan(&r.Name, &r.Type, &r.ReturnType); err == nil {
			routines = append(routines, r)
		}
	}
	return routines, nil
}

func (d *Driver) ListTriggers(ctx context.Context, dbName, schema string) ([]models.TriggerSummary, error) {
	owner := d.resolveOwner(dbName, schema)
	q := `
SELECT TRIGGER_NAME, TABLE_NAME, TRIGGER_TYPE, TRIGGERING_EVENT
FROM ALL_TRIGGERS
WHERE OWNER = :1
ORDER BY TRIGGER_NAME`
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q, owner)
	d.logQuery(owner, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var triggers []models.TriggerSummary
	for rows.Next() {
		var t models.TriggerSummary
		t.Schema = owner
		if err := rows.Scan(&t.Name, &t.TableName, &t.Timing, &t.Event); err == nil {
			triggers = append(triggers, t)
		}
	}
	return triggers, nil
}

func (d *Driver) GetTableStructure(ctx context.Context, dbName, schema, table string) (*models.TableStructure, error) {
	owner := d.resolveOwner(dbName, schema)
	ts := &models.TableStructure{
		Database:  owner,
		Schema:    owner,
		TableName: table,
		Engine:    "Oracle Segment",
		Collation: "AL32UTF8",
	}

	// Primary Keys
	pkMap := make(map[string]bool)
	pkSQL := `
SELECT cc.COLUMN_NAME
FROM ALL_CONSTRAINTS c
JOIN ALL_CONS_COLUMNS cc ON c.OWNER = cc.OWNER AND c.CONSTRAINT_NAME = cc.CONSTRAINT_NAME
WHERE c.OWNER = :1 AND c.TABLE_NAME = :2 AND c.CONSTRAINT_TYPE = 'P'
ORDER BY cc.POSITION`
	pkRows, err := d.db.QueryContext(ctx, pkSQL, owner, table)
	if err == nil {
		for pkRows.Next() {
			var colName string
			if err := pkRows.Scan(&colName); err == nil {
				pkMap[colName] = true
				ts.PrimaryKeys = append(ts.PrimaryKeys, colName)
			}
		}
		_ = pkRows.Close()
	}

	// Columns
	colSQL := `
SELECT
	c.COLUMN_ID,
	c.COLUMN_NAME,
	c.DATA_TYPE,
	COALESCE(TO_CHAR(c.DATA_LENGTH), ''),
	c.NULLABLE = 'Y',
	COALESCE(cm.COMMENTS, '')
FROM ALL_TAB_COLUMNS c
LEFT JOIN ALL_COL_COMMENTS cm
	ON cm.OWNER = c.OWNER AND cm.TABLE_NAME = c.TABLE_NAME AND cm.COLUMN_NAME = c.COLUMN_NAME
WHERE c.OWNER = :1 AND c.TABLE_NAME = :2
ORDER BY c.COLUMN_ID`
	start := time.Now()
	cRows, err := d.db.QueryContext(ctx, colSQL, owner, table)
	d.logQuery(owner, colSQL, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer cRows.Close()

	for cRows.Next() {
		var col models.ColumnDef
		if err := cRows.Scan(&col.OrdinalPosition, &col.Name, &col.DataType, &col.Length, &col.Nullable, &col.Comment); err == nil {
			col.ColumnType = col.DataType
			if col.Length != "" && strings.Contains(col.DataType, "CHAR") {
				col.ColumnType = fmt.Sprintf("%s(%s)", col.DataType, col.Length)
			}
			col.IsPrimaryKey = pkMap[col.Name]
			ts.Columns = append(ts.Columns, col)
		}
	}

	// Indexes
	idxSQL := `
SELECT
	i.INDEX_NAME,
	i.UNIQUENESS,
	i.INDEX_TYPE,
	LISTAGG(ic.COLUMN_NAME, ',') WITHIN GROUP (ORDER BY ic.COLUMN_POSITION)
FROM ALL_INDEXES i
JOIN ALL_IND_COLUMNS ic ON ic.INDEX_OWNER = i.OWNER AND ic.INDEX_NAME = i.INDEX_NAME
WHERE i.TABLE_OWNER = :1 AND i.TABLE_NAME = :2
GROUP BY i.INDEX_NAME, i.UNIQUENESS, i.INDEX_TYPE
ORDER BY i.INDEX_NAME`
	idxRows, err := d.db.QueryContext(ctx, idxSQL, owner, table)
	if err == nil {
		defer idxRows.Close()
		for idxRows.Next() {
			var name, uniq, idxType, colsCSV string
			if err := idxRows.Scan(&name, &uniq, &idxType, &colsCSV); err == nil {
				ts.Indexes = append(ts.Indexes, models.IndexDef{
					Name:      name,
					Columns:   strings.Split(colsCSV, ","),
					IsPrimary: strings.HasPrefix(name, "PK_") || strings.HasPrefix(name, "SYS_C"),
					IsUnique:  uniq == "UNIQUE",
					IndexType: idxType,
				})
			}
		}
	}

	// Foreign Keys
	fkSQL := `
SELECT
	c.CONSTRAINT_NAME,
	cc.COLUMN_NAME,
	r.OWNER,
	r.TABLE_NAME,
	rc.COLUMN_NAME,
	COALESCE(c.DELETE_RULE, 'NO ACTION')
FROM ALL_CONSTRAINTS c
JOIN ALL_CONS_COLUMNS cc ON cc.OWNER = c.OWNER AND cc.CONSTRAINT_NAME = c.CONSTRAINT_NAME
JOIN ALL_CONSTRAINTS r ON r.OWNER = c.R_OWNER AND r.CONSTRAINT_NAME = c.R_CONSTRAINT_NAME
JOIN ALL_CONS_COLUMNS rc ON rc.OWNER = r.OWNER AND rc.CONSTRAINT_NAME = r.CONSTRAINT_NAME AND rc.POSITION = cc.POSITION
WHERE c.OWNER = :1 AND c.TABLE_NAME = :2 AND c.CONSTRAINT_TYPE = 'R'`
	fkRows, err := d.db.QueryContext(ctx, fkSQL, owner, table)
	if err == nil {
		defer fkRows.Close()
		for fkRows.Next() {
			var name, col, refSchema, refTable, refCol, onDel string
			if err := fkRows.Scan(&name, &col, &refSchema, &refTable, &refCol, &onDel); err == nil {
				ts.ForeignKeys = append(ts.ForeignKeys, models.ForeignKeyDef{
					Name:             name,
					Columns:          []string{col},
					ReferencedSchema: refSchema,
					ReferencedTable:  refTable,
					ReferencedCols:   []string{refCol},
					OnUpdate:         "NO ACTION",
					OnDelete:         onDel,
				})
			}
		}
	}

	ddl, err := d.GetTableDDL(ctx, owner, owner, table)
	if err != nil || ddl == "" {
		ddl = d.reconstructOracleDDL(ts)
	}
	ts.DDL = ddl
	return ts, nil
}

func (d *Driver) GetTableDDL(ctx context.Context, dbName, schema, table string) (string, error) {
	owner := d.resolveOwner(dbName, schema)
	q := `SELECT DBMS_METADATA.GET_DDL('TABLE', :1, :2) FROM DUAL`
	start := time.Now()
	var ddl string
	err := d.db.QueryRowContext(ctx, q, table, owner).Scan(&ddl)
	d.logQuery(owner, q, time.Since(start), 1, err)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(ddl) + ";", nil
}

func (d *Driver) reconstructOracleDDL(ts *models.TableStructure) string {
	var lines []string
	for _, col := range ts.Columns {
		line := fmt.Sprintf("  %s %s", d.QuoteIdentifier(col.Name), col.ColumnType)
		if !col.Nullable {
			line += " NOT NULL"
		}
		lines = append(lines, line)
	}
	if len(ts.PrimaryKeys) > 0 {
		var pks []string
		for _, pk := range ts.PrimaryKeys {
			pks = append(pks, d.QuoteIdentifier(pk))
		}
		lines = append(lines, fmt.Sprintf("  PRIMARY KEY (%s)", strings.Join(pks, ", ")))
	}
	return fmt.Sprintf("CREATE TABLE %s.%s (\n%s\n);",
		d.QuoteIdentifier(ts.Schema),
		d.QuoteIdentifier(ts.TableName),
		strings.Join(lines, ",\n"))
}
