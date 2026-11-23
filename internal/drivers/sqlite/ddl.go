package sqlite

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"database-manager/internal/models"
)

func (d *Driver) CreateTable(ctx context.Context, req models.CreateTableRequest) ([]string, error) {
	if strings.TrimSpace(req.TableName) == "" {
		return nil, errors.New("table name is required")
	}
	if len(req.Columns) == 0 {
		return nil, errors.New("at least one column is required")
	}

	var colLines []string
	var pkCols []string

	for _, col := range req.Columns {
		if strings.TrimSpace(col.Name) == "" {
			continue
		}
		dataType := strings.TrimSpace(col.DataType)
		if dataType == "" {
			dataType = "TEXT"
		}
		if col.Length != "" && !strings.Contains(dataType, "(") {
			dataType = fmt.Sprintf("%s(%s)", dataType, col.Length)
		}

		line := fmt.Sprintf("  %s %s", d.QuoteIdentifier(col.Name), dataType)
		if col.IsPrimaryKey && col.IsAutoIncrement {
			line = fmt.Sprintf("  %s INTEGER PRIMARY KEY AUTOINCREMENT", d.QuoteIdentifier(col.Name))
		} else {
			if col.IsPrimaryKey {
				pkCols = append(pkCols, d.QuoteIdentifier(col.Name))
			}
			if !col.Nullable {
				line += " NOT NULL"
			}
			if col.IsUnique && !col.IsPrimaryKey {
				line += " UNIQUE"
			}
			if col.DefaultValue != "" {
				line += " DEFAULT " + formatSQLDefault(col.DefaultValue)
			}
		}
		colLines = append(colLines, line)
	}

	if len(pkCols) > 0 {
		colLines = append(colLines, fmt.Sprintf("  PRIMARY KEY (%s)", strings.Join(pkCols, ", ")))
	}

	for _, fk := range req.ForeignKeys {
		if len(fk.Columns) == 0 || fk.ReferencedTable == "" || len(fk.ReferencedCols) == 0 {
			continue
		}
		var srcCols, refCols []string
		for _, c := range fk.Columns {
			srcCols = append(srcCols, d.QuoteIdentifier(c))
		}
		for _, c := range fk.ReferencedCols {
			refCols = append(refCols, d.QuoteIdentifier(c))
		}
		fkLine := fmt.Sprintf("  FOREIGN KEY (%s) REFERENCES %s (%s)",
			strings.Join(srcCols, ", "),
			d.QuoteIdentifier(fk.ReferencedTable),
			strings.Join(refCols, ", "))
		if fk.OnDelete != "" {
			fkLine += " ON DELETE " + fk.OnDelete
		}
		if fk.OnUpdate != "" {
			fkLine += " ON UPDATE " + fk.OnUpdate
		}
		colLines = append(colLines, fkLine)
	}

	createSQL := fmt.Sprintf("CREATE TABLE %s (\n%s\n);",
		d.QuoteIdentifier(req.TableName),
		strings.Join(colLines, ",\n"))

	stmts := []string{createSQL}

	for _, idx := range req.Indexes {
		if idx.IsPrimary || len(idx.Columns) == 0 || idx.Name == "" {
			continue
		}
		var quotedCols []string
		for _, c := range idx.Columns {
			quotedCols = append(quotedCols, d.QuoteIdentifier(c))
		}
		uniqueKw := ""
		if idx.IsUnique {
			uniqueKw = "UNIQUE "
		}
		idxSQL := fmt.Sprintf("CREATE %sINDEX %s ON %s (%s);",
			uniqueKw,
			d.QuoteIdentifier(idx.Name),
			d.QuoteIdentifier(req.TableName),
			strings.Join(quotedCols, ", "))
		stmts = append(stmts, idxSQL)
	}

	if req.PreviewOnly {
		return stmts, nil
	}

	for _, s := range stmts {
		start := time.Now()
		_, err := d.db.ExecContext(ctx, s)
		d.logQuery(s, time.Since(start), 0, err)
		if err != nil {
			return stmts, err
		}
	}
	return stmts, nil
}

func (d *Driver) AlterTable(ctx context.Context, req models.AlterTableRequest) ([]string, error) {
	var stmts []string
	tbl := d.QuoteIdentifier(req.TableName)

	if req.NewTableName != "" && req.NewTableName != req.TableName {
		stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s RENAME TO %s;", tbl, d.QuoteIdentifier(req.NewTableName)))
		tbl = d.QuoteIdentifier(req.NewTableName)
	}

	for _, col := range req.AddColumns {
		if strings.TrimSpace(col.Name) == "" {
			continue
		}
		dt := col.DataType
		if dt == "" {
			dt = "TEXT"
		}
		if col.Length != "" && !strings.Contains(dt, "(") {
			dt = fmt.Sprintf("%s(%s)", dt, col.Length)
		}
		stmt := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", tbl, d.QuoteIdentifier(col.Name), dt)
		if !col.Nullable {
			stmt += " NOT NULL"
		}
		if col.DefaultValue != "" {
			stmt += " DEFAULT " + formatSQLDefault(col.DefaultValue)
		} else if !col.Nullable {
			stmt += " DEFAULT ''"
		}
		stmts = append(stmts, stmt+";")
	}

	for _, col := range req.ModColumns {
		if col.OldName != "" && col.Name != "" && col.OldName != col.Name {
			stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s;",
				tbl, d.QuoteIdentifier(col.OldName), d.QuoteIdentifier(col.Name)))
		}
	}

	for _, dropCol := range req.DropColumns {
		if strings.TrimSpace(dropCol) != "" {
			stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s;", tbl, d.QuoteIdentifier(dropCol)))
		}
	}

	for _, dropIdx := range req.DropIndexes {
		if strings.TrimSpace(dropIdx) != "" {
			stmts = append(stmts, fmt.Sprintf("DROP INDEX IF EXISTS %s;", d.QuoteIdentifier(dropIdx)))
		}
	}

	for _, idx := range req.AddIndexes {
		if len(idx.Columns) == 0 || idx.Name == "" {
			continue
		}
		var quotedCols []string
		for _, c := range idx.Columns {
			quotedCols = append(quotedCols, d.QuoteIdentifier(c))
		}
		uniqueKw := ""
		if idx.IsUnique {
			uniqueKw = "UNIQUE "
		}
		stmts = append(stmts, fmt.Sprintf("CREATE %sINDEX %s ON %s (%s);",
			uniqueKw, d.QuoteIdentifier(idx.Name), tbl, strings.Join(quotedCols, ", ")))
	}

	if req.PreviewOnly {
		return stmts, nil
	}

	for _, s := range stmts {
		start := time.Now()
		_, err := d.db.ExecContext(ctx, s)
		d.logQuery(s, time.Since(start), 0, err)
		if err != nil {
			return stmts, err
		}
	}
	return stmts, nil
}

func (d *Driver) DropTable(ctx context.Context, dbName, schema, table string) error {
	sqlStr := fmt.Sprintf("DROP TABLE IF EXISTS %s", d.QuoteIdentifier(table))
	start := time.Now()
	_, err := d.db.ExecContext(ctx, sqlStr)
	d.logQuery(sqlStr, time.Since(start), 0, err)
	return err
}

func (d *Driver) TruncateTable(ctx context.Context, dbName, schema, table string) error {
	sqlStr := fmt.Sprintf("DELETE FROM %s", d.QuoteIdentifier(table))
	start := time.Now()
	_, err := d.db.ExecContext(ctx, sqlStr)
	d.logQuery(sqlStr, time.Since(start), 0, err)
	if err == nil {
		_, _ = d.db.ExecContext(ctx, `DELETE FROM sqlite_sequence WHERE name = ?`, table)
	}
	return err
}

func formatSQLDefault(val string) string {
	trimmed := strings.TrimSpace(val)
	upper := strings.ToUpper(trimmed)
	if upper == "NULL" || upper == "CURRENT_TIMESTAMP" || upper == "TRUE" || upper == "FALSE" ||
		strings.HasPrefix(trimmed, "'") || strings.HasPrefix(trimmed, "(") {
		return trimmed
	}
	for _, r := range trimmed {
		if (r < '0' || r > '9') && r != '.' && r != '-' {
			escaped := strings.ReplaceAll(trimmed, "'", "''")
			return "'" + escaped + "'"
		}
	}
	return trimmed
}
