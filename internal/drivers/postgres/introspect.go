package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"database-manager/internal/models"
)

func (d *Driver) ListSchemas(ctx context.Context, dbName string) ([]string, error) {
	pool, err := d.getDB(ctx, dbName)
	if err != nil {
		return nil, err
	}
	q := `SELECT schema_name FROM information_schema.schemata WHERE schema_name NOT IN ('pg_catalog', 'information_schema', 'pg_toast') AND schema_name NOT LIKE 'pg_temp_%' AND schema_name NOT LIKE 'pg_toast_temp_%' ORDER BY schema_name`
	start := time.Now()
	rows, err := pool.QueryContext(ctx, q)
	d.logQuery(dbName, q, time.Since(start), 0, err)
	if err != nil {
		return []string{"public"}, nil
	}
	defer rows.Close()

	var schemas []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err == nil {
			schemas = append(schemas, s)
		}
	}
	if len(schemas) == 0 {
		schemas = []string{"public"}
	}
	return schemas, nil
}

func (d *Driver) ListTables(ctx context.Context, dbName, schema string) ([]models.TableSummary, error) {
	if schema == "" {
		schema = "public"
	}
	pool, err := d.getDB(ctx, dbName)
	if err != nil {
		return nil, err
	}

	q := `
SELECT
	c.relname AS table_name,
	n.nspname AS schema_name,
	GREATEST(c.reltuples::bigint, 0) AS row_estimate,
	COALESCE(pg_table_size(c.oid), 0) AS data_bytes,
	COALESCE(pg_indexes_size(c.oid), 0) AS index_bytes,
	COALESCE(pg_total_relation_size(c.oid), 0) AS total_bytes,
	COALESCE(obj_description(c.oid, 'pg_class'), '') AS comment
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relkind IN ('r', 'p')
ORDER BY c.relname`

	start := time.Now()
	rows, err := pool.QueryContext(ctx, q, schema)
	d.logQuery(dbName, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tables []models.TableSummary
	for rows.Next() {
		var t models.TableSummary
		t.Engine = "Heap"
		t.Collation = "UTF8"
		if err := rows.Scan(&t.Name, &t.Schema, &t.RowCount, &t.DataBytes, &t.IndexBytes, &t.TotalBytes, &t.Comment); err == nil {
			tables = append(tables, t)
		}
	}
	return tables, nil
}

func (d *Driver) ListViews(ctx context.Context, dbName, schema string) ([]models.ViewSummary, error) {
	if schema == "" {
		schema = "public"
	}
	pool, err := d.getDB(ctx, dbName)
	if err != nil {
		return nil, err
	}

	q := `SELECT table_name, COALESCE(view_definition, '') FROM information_schema.views WHERE table_schema = $1 ORDER BY table_name`
	start := time.Now()
	rows, err := pool.QueryContext(ctx, q, schema)
	d.logQuery(dbName, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var views []models.ViewSummary
	for rows.Next() {
		var v models.ViewSummary
		v.Schema = schema
		if err := rows.Scan(&v.Name, &v.Definition); err == nil {
			views = append(views, v)
		}
	}
	return views, nil
}

func (d *Driver) ListRoutines(ctx context.Context, dbName, schema string) ([]models.RoutineSummary, error) {
	if schema == "" {
		schema = "public"
	}
	pool, err := d.getDB(ctx, dbName)
	if err != nil {
		return nil, err
	}

	q := `
SELECT routine_name, COALESCE(routine_type, 'FUNCTION'), COALESCE(data_type, 'void'), COALESCE(routine_definition, '')
FROM information_schema.routines
WHERE specific_schema = $1
ORDER BY routine_name`
	start := time.Now()
	rows, err := pool.QueryContext(ctx, q, schema)
	d.logQuery(dbName, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var routines []models.RoutineSummary
	for rows.Next() {
		var r models.RoutineSummary
		r.Schema = schema
		if err := rows.Scan(&r.Name, &r.Type, &r.ReturnType, &r.Definition); err == nil {
			routines = append(routines, r)
		}
	}
	return routines, nil
}

func (d *Driver) ListTriggers(ctx context.Context, dbName, schema string) ([]models.TriggerSummary, error) {
	if schema == "" {
		schema = "public"
	}
	pool, err := d.getDB(ctx, dbName)
	if err != nil {
		return nil, err
	}

	q := `
SELECT trigger_name, event_object_table, action_timing, string_agg(event_manipulation, '/'), COALESCE(action_statement, '')
FROM information_schema.triggers
WHERE trigger_schema = $1
GROUP BY trigger_name, event_object_table, action_timing, action_statement
ORDER BY trigger_name`
	start := time.Now()
	rows, err := pool.QueryContext(ctx, q, schema)
	d.logQuery(dbName, q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var triggers []models.TriggerSummary
	for rows.Next() {
		var t models.TriggerSummary
		t.Schema = schema
		if err := rows.Scan(&t.Name, &t.TableName, &t.Timing, &t.Event, &t.Statement); err == nil {
			triggers = append(triggers, t)
		}
	}
	return triggers, nil
}

func (d *Driver) GetTableStructure(ctx context.Context, dbName, schema, table string) (*models.TableStructure, error) {
	if schema == "" {
		schema = "public"
	}
	pool, err := d.getDB(ctx, dbName)
	if err != nil {
		return nil, err
	}

	ts := &models.TableStructure{
		Database:  dbName,
		Schema:    schema,
		TableName: table,
		Engine:    "PostgreSQL Heap",
		Collation: "UTF8",
	}

	// Primary keys
	pkMap := make(map[string]bool)
	pkSQL := `
SELECT a.attname
FROM pg_index i
JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
JOIN pg_class c ON c.oid = i.indrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE i.indisprimary AND n.nspname = $1 AND c.relname = $2
ORDER BY array_position(i.indkey, a.attnum)`
	pkRows, err := pool.QueryContext(ctx, pkSQL, schema, table)
	if err == nil {
		for pkRows.Next() {
			var pk string
			if err := pkRows.Scan(&pk); err == nil {
				pkMap[pk] = true
				ts.PrimaryKeys = append(ts.PrimaryKeys, pk)
			}
		}
		_ = pkRows.Close()
	}

	// Columns
	colSQL := `
SELECT
	c.ordinal_position,
	c.column_name,
	c.data_type,
	COALESCE(c.udt_name, c.data_type),
	COALESCE(c.character_maximum_length::text, ''),
	c.is_nullable = 'YES',
	COALESCE(c.column_default, ''),
	c.column_default IS NOT NULL,
	COALESCE(pgd.description, '')
FROM information_schema.columns c
LEFT JOIN pg_catalog.pg_statio_all_tables st ON st.schemaname = c.table_schema AND st.relname = c.table_name
LEFT JOIN pg_catalog.pg_description pgd ON pgd.objoid = st.relid AND pgd.objsubid = c.ordinal_position
WHERE c.table_schema = $1 AND c.table_name = $2
ORDER BY c.ordinal_position`

	start := time.Now()
	cRows, err := pool.QueryContext(ctx, colSQL, schema, table)
	d.logQuery(dbName, colSQL, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer cRows.Close()

	for cRows.Next() {
		var col models.ColumnDef
		var udtName string
		if err := cRows.Scan(
			&col.OrdinalPosition,
			&col.Name,
			&col.DataType,
			&udtName,
			&col.Length,
			&col.Nullable,
			&col.DefaultValue,
			&col.HasDefault,
			&col.Comment,
		); err != nil {
			continue
		}
		col.ColumnType = col.DataType
		if col.Length != "" {
			col.ColumnType = fmt.Sprintf("%s(%s)", col.DataType, col.Length)
		}
		col.IsPrimaryKey = pkMap[col.Name]
		if strings.HasPrefix(col.DefaultValue, "nextval(") {
			col.IsAutoIncrement = true
			col.Extra = "SERIAL / SEQUENCE"
		}
		ts.Columns = append(ts.Columns, col)
	}

	// Indexes
	idxSQL := `
SELECT
	i.relname AS index_name,
	ix.indisprimary,
	ix.indisunique,
	am.amname AS index_type,
	array_to_string(array_agg(a.attname ORDER BY array_position(ix.indkey, a.attnum)), ',') AS columns
FROM pg_class t
JOIN pg_namespace n ON n.oid = t.relnamespace
JOIN pg_index ix ON t.oid = ix.indrelid
JOIN pg_class i ON i.oid = ix.indexrelid
JOIN pg_am am ON am.oid = i.relam
JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = ANY(ix.indkey)
WHERE n.nspname = $1 AND t.relname = $2
GROUP BY i.relname, ix.indisprimary, ix.indisunique, am.amname
ORDER BY ix.indisprimary DESC, i.relname`
	idxRows, err := pool.QueryContext(ctx, idxSQL, schema, table)
	if err == nil {
		defer idxRows.Close()
		for idxRows.Next() {
			var idx models.IndexDef
			var colsCSV string
			if err := idxRows.Scan(&idx.Name, &idx.IsPrimary, &idx.IsUnique, &idx.IndexType, &colsCSV); err == nil {
				idx.IndexType = strings.ToUpper(idx.IndexType)
				if colsCSV != "" {
					idx.Columns = strings.Split(colsCSV, ",")
				}
				ts.Indexes = append(ts.Indexes, idx)
			}
		}
	}

	// Foreign Keys
	fkSQL := `
SELECT
	tc.constraint_name,
	kcu.column_name,
	ccu.table_schema AS foreign_table_schema,
	ccu.table_name AS foreign_table_name,
	ccu.column_name AS foreign_column_name,
	rc.update_rule,
	rc.delete_rule
FROM information_schema.table_constraints AS tc
JOIN information_schema.key_column_usage AS kcu
	ON tc.constraint_name = kcu.constraint_name AND tc.table_schema = kcu.table_schema
JOIN information_schema.constraint_column_usage AS ccu
	ON ccu.constraint_name = tc.constraint_name AND ccu.table_schema = tc.table_schema
JOIN information_schema.referential_constraints AS rc
	ON rc.constraint_name = tc.constraint_name AND rc.constraint_schema = tc.table_schema
WHERE tc.constraint_type = 'FOREIGN KEY' AND tc.table_schema = $1 AND tc.table_name = $2`
	fkRows, err := pool.QueryContext(ctx, fkSQL, schema, table)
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

	ts.DDL = d.reconstructDDL(ts)
	return ts, nil
}

func (d *Driver) GetTableDDL(ctx context.Context, dbName, schema, table string) (string, error) {
	ts, err := d.GetTableStructure(ctx, dbName, schema, table)
	if err != nil {
		return "", err
	}
	return ts.DDL, nil
}

func (d *Driver) reconstructDDL(ts *models.TableStructure) string {
	var lines []string
	for _, col := range ts.Columns {
		line := fmt.Sprintf("  %s %s", d.QuoteIdentifier(col.Name), col.ColumnType)
		if !col.Nullable {
			line += " NOT NULL"
		}
		if col.HasDefault && col.DefaultValue != "" {
			line += " DEFAULT " + col.DefaultValue
		}
		lines = append(lines, line)
	}
	if len(ts.PrimaryKeys) > 0 {
		var quotedPKs []string
		for _, pk := range ts.PrimaryKeys {
			quotedPKs = append(quotedPKs, d.QuoteIdentifier(pk))
		}
		lines = append(lines, fmt.Sprintf("  PRIMARY KEY (%s)", strings.Join(quotedPKs, ", ")))
	}
	for _, fk := range ts.ForeignKeys {
		if len(fk.Columns) > 0 && len(fk.ReferencedCols) > 0 {
			lines = append(lines, fmt.Sprintf("  CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s.%s (%s) ON UPDATE %s ON DELETE %s",
				d.QuoteIdentifier(fk.Name),
				d.QuoteIdentifier(fk.Columns[0]),
				d.QuoteIdentifier(fk.ReferencedSchema),
				d.QuoteIdentifier(fk.ReferencedTable),
				d.QuoteIdentifier(fk.ReferencedCols[0]),
				fk.OnUpdate,
				fk.OnDelete,
			))
		}
	}

	ddl := fmt.Sprintf("CREATE TABLE %s.%s (\n%s\n);",
		d.QuoteIdentifier(ts.Schema),
		d.QuoteIdentifier(ts.TableName),
		strings.Join(lines, ",\n"))

	for _, idx := range ts.Indexes {
		if idx.IsPrimary || len(idx.Columns) == 0 {
			continue
		}
		var qCols []string
		for _, c := range idx.Columns {
			qCols = append(qCols, d.QuoteIdentifier(c))
		}
		u := ""
		if idx.IsUnique {
			u = "UNIQUE "
		}
		ddl += fmt.Sprintf("\nCREATE %sINDEX %s ON %s.%s USING %s (%s);",
			u, d.QuoteIdentifier(idx.Name), d.QuoteIdentifier(ts.Schema), d.QuoteIdentifier(ts.TableName),
			strings.ToLower(idx.IndexType), strings.Join(qCols, ", "))
	}
	return ddl
}
