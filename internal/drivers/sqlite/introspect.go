package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"database-manager/internal/models"
)

func (d *Driver) ListSchemas(ctx context.Context, dbName string) ([]string, error) {
	if dbName == "" {
		dbName = "main"
	}
	return []string{dbName}, nil
}

func (d *Driver) ListTables(ctx context.Context, dbName, schema string) ([]models.TableSummary, error) {
	q := `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q)
	d.logQuery(q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			names = append(names, name)
		}
	}

	var tables []models.TableSummary
	for _, name := range names {
		var rowCount int64
		countSQL := fmt.Sprintf(`SELECT COUNT(*) FROM %s`, d.QuoteIdentifier(name))
		_ = d.db.QueryRowContext(ctx, countSQL).Scan(&rowCount)

		tables = append(tables, models.TableSummary{
			Name:      name,
			Schema:    "main",
			Engine:    "SQLite B-Tree",
			RowCount:  rowCount,
			Collation: "BINARY",
		})
	}
	return tables, nil
}

func (d *Driver) ListViews(ctx context.Context, dbName, schema string) ([]models.ViewSummary, error) {
	q := `SELECT name, COALESCE(sql, '') FROM sqlite_master WHERE type='view' ORDER BY name`
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q)
	d.logQuery(q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var views []models.ViewSummary
	for rows.Next() {
		var v models.ViewSummary
		v.Schema = "main"
		if err := rows.Scan(&v.Name, &v.Definition); err == nil {
			views = append(views, v)
		}
	}
	return views, nil
}

func (d *Driver) ListRoutines(ctx context.Context, dbName, schema string) ([]models.RoutineSummary, error) {
	// SQLite does not support stored procedures/functions in SQL catalog.
	return []models.RoutineSummary{}, nil
}

func (d *Driver) ListTriggers(ctx context.Context, dbName, schema string) ([]models.TriggerSummary, error) {
	q := `SELECT name, tbl_name, COALESCE(sql, '') FROM sqlite_master WHERE type='trigger' ORDER BY name`
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, q)
	d.logQuery(q, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var triggers []models.TriggerSummary
	for rows.Next() {
		var t models.TriggerSummary
		t.Schema = "main"
		if err := rows.Scan(&t.Name, &t.TableName, &t.Statement); err == nil {
			upper := strings.ToUpper(t.Statement)
			switch {
			case strings.Contains(upper, "BEFORE"):
				t.Timing = "BEFORE"
			case strings.Contains(upper, "INSTEAD OF"):
				t.Timing = "INSTEAD OF"
			default:
				t.Timing = "AFTER"
			}
			switch {
			case strings.Contains(upper, "INSERT"):
				t.Event = "INSERT"
			case strings.Contains(upper, "DELETE"):
				t.Event = "DELETE"
			default:
				t.Event = "UPDATE"
			}
			triggers = append(triggers, t)
		}
	}
	return triggers, nil
}

func (d *Driver) GetTableDDL(ctx context.Context, dbName, schema, table string) (string, error) {
	q := `SELECT COALESCE(sql, '') FROM sqlite_master WHERE type IN ('table', 'view') AND name = ?`
	start := time.Now()
	var ddl string
	err := d.db.QueryRowContext(ctx, q, table).Scan(&ddl)
	d.logQuery(q, time.Since(start), 1, err)
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(strings.TrimSpace(ddl), ";") && ddl != "" {
		ddl += ";"
	}

	idxRows, err := d.db.QueryContext(ctx, `SELECT sql FROM sqlite_master WHERE type='index' AND tbl_name = ? AND sql IS NOT NULL`, table)
	if err == nil {
		defer idxRows.Close()
		for idxRows.Next() {
			var idxSQL string
			if err := idxRows.Scan(&idxSQL); err == nil && idxSQL != "" {
				ddl += "\n" + idxSQL + ";"
			}
		}
	}
	return ddl, nil
}

func (d *Driver) GetTableStructure(ctx context.Context, dbName, schema, table string) (*models.TableStructure, error) {
	ddl, _ := d.GetTableDDL(ctx, dbName, schema, table)
	upperDDL := strings.ToUpper(ddl)

	var rowCount int64
	_ = d.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s`, d.QuoteIdentifier(table))).Scan(&rowCount)

	ts := &models.TableStructure{
		Database:  "main",
		Schema:    "main",
		TableName: table,
		Engine:    "SQLite B-Tree",
		Collation: "BINARY",
		RowCount:  rowCount,
		DDL:       ddl,
	}

	pragmaCols := fmt.Sprintf(`PRAGMA table_info(%s)`, d.QuoteIdentifier(table))
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, pragmaCols)
	d.logQuery(pragmaCols, time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var cid, notNull, pk int
		var name, colType string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			continue
		}
		isAutoInc := pk > 0 && strings.Contains(upperDDL, "AUTOINCREMENT")
		col := models.ColumnDef{
			OrdinalPosition: cid + 1,
			Name:            name,
			DataType:        colType,
			ColumnType:      colType,
			Nullable:        notNull == 0 && pk == 0,
			DefaultValue:    dflt.String,
			HasDefault:      dflt.Valid,
			IsPrimaryKey:    pk > 0,
			IsAutoIncrement: isAutoInc,
		}
		if isAutoInc {
			col.Extra = "AUTOINCREMENT"
		}
		if pk > 0 {
			ts.PrimaryKeys = append(ts.PrimaryKeys, name)
		}
		ts.Columns = append(ts.Columns, col)
	}

	// Indexes
	idxListSQL := fmt.Sprintf(`PRAGMA index_list(%s)`, d.QuoteIdentifier(table))
	idxRows, err := d.db.QueryContext(ctx, idxListSQL)
	if err == nil {
		defer idxRows.Close()
		type rawIdx struct {
			name   string
			unique int
			origin string
		}
		var rawList []rawIdx
		for idxRows.Next() {
			var seq, unique, partial int
			var name, origin string
			if err := idxRows.Scan(&seq, &name, &unique, &origin, &partial); err == nil {
				rawList = append(rawList, rawIdx{name: name, unique: unique, origin: origin})
			}
		}
		for _, ri := range rawList {
			infoRows, err := d.db.QueryContext(ctx, fmt.Sprintf(`PRAGMA index_info(%s)`, d.QuoteIdentifier(ri.name)))
			var idxCols []string
			if err == nil {
				for infoRows.Next() {
					var seqno, cid int
					var cname sql.NullString
					if err := infoRows.Scan(&seqno, &cid, &cname); err == nil && cname.Valid {
						idxCols = append(idxCols, cname.String)
					}
				}
				_ = infoRows.Close()
			}
			ts.Indexes = append(ts.Indexes, models.IndexDef{
				Name:      ri.name,
				Columns:   idxCols,
				IsPrimary: ri.origin == "pk",
				IsUnique:  ri.unique == 1,
				IndexType: "BTREE",
			})
		}
	}

	if len(ts.PrimaryKeys) > 0 {
		hasPKIdx := false
		for _, ix := range ts.Indexes {
			if ix.IsPrimary {
				hasPKIdx = true
				break
			}
		}
		if !hasPKIdx {
			ts.Indexes = append([]models.IndexDef{{
				Name:      "PRIMARY",
				Columns:   ts.PrimaryKeys,
				IsPrimary: true,
				IsUnique:  true,
				IndexType: "BTREE",
			}}, ts.Indexes...)
		}
	}

	// Foreign Keys
	fkSQL := fmt.Sprintf(`PRAGMA foreign_key_list(%s)`, d.QuoteIdentifier(table))
	fkRows, err := d.db.QueryContext(ctx, fkSQL)
	if err == nil {
		defer fkRows.Close()
		for fkRows.Next() {
			var id, seq int
			var refTable, fromCol, toCol, onUpdate, onDelete, match string
			if err := fkRows.Scan(&id, &seq, &refTable, &fromCol, &toCol, &onUpdate, &onDelete, &match); err == nil {
				ts.ForeignKeys = append(ts.ForeignKeys, models.ForeignKeyDef{
					Name:             fmt.Sprintf("fk_%s_%d", table, id),
					Columns:          []string{fromCol},
					ReferencedSchema: "main",
					ReferencedTable:  refTable,
					ReferencedCols:   []string{toCol},
					OnUpdate:         onUpdate,
					OnDelete:         onDelete,
				})
			}
		}
	}

	return ts, nil
}
