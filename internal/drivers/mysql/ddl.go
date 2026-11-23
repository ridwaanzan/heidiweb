package mysql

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
	target := d.resolveDB(req.Database, req.Schema)
	qTable := d.qualifiedTable(target, target, req.TableName)

	var colLines []string
	var pkCols []string

	for _, col := range req.Columns {
		if strings.TrimSpace(col.Name) == "" {
			continue
		}
		dt := strings.TrimSpace(col.DataType)
		if dt == "" {
			dt = "VARCHAR(255)"
		}
		if col.Length != "" && !strings.Contains(dt, "(") {
			dt = fmt.Sprintf("%s(%s)", dt, col.Length)
		}
		if col.IsUnsigned {
			dt += " UNSIGNED"
		}
		line := fmt.Sprintf("  %s %s", d.QuoteIdentifier(col.Name), dt)
		if !col.Nullable {
			line += " NOT NULL"
		}
		if col.IsAutoIncrement {
			line += " AUTO_INCREMENT"
		}
		if col.IsUnique && !col.IsPrimaryKey {
			line += " UNIQUE"
		}
		if col.DefaultValue != "" && !col.IsAutoIncrement {
			line += " DEFAULT " + col.DefaultValue
		}
		if col.Comment != "" {
			line += fmt.Sprintf(" COMMENT '%s'", strings.ReplaceAll(col.Comment, "'", "''"))
		}
		colLines = append(colLines, line)
		if col.IsPrimaryKey {
			pkCols = append(pkCols, d.QuoteIdentifier(col.Name))
		}
	}

	if len(pkCols) > 0 {
		colLines = append(colLines, fmt.Sprintf("  PRIMARY KEY (%s)", strings.Join(pkCols, ", ")))
	}

	for _, idx := range req.Indexes {
		if idx.IsPrimary || len(idx.Columns) == 0 || idx.Name == "" {
			continue
		}
		var qCols []string
		for _, c := range idx.Columns {
			qCols = append(qCols, d.QuoteIdentifier(c))
		}
		prefix := "KEY"
		if idx.IsUnique {
			prefix = "UNIQUE KEY"
		}
		colLines = append(colLines, fmt.Sprintf("  %s %s (%s)", prefix, d.QuoteIdentifier(idx.Name), strings.Join(qCols, ", ")))
	}

	engine := req.Engine
	if engine == "" {
		engine = "InnoDB"
	}
	createSQL := fmt.Sprintf("CREATE TABLE %s (\n%s\n) ENGINE=%s DEFAULT CHARSET=utf8mb4;",
		qTable, strings.Join(colLines, ",\n"), engine)

	stmts := []string{createSQL}
	if req.PreviewOnly {
		return stmts, nil
	}

	start := time.Now()
	_, err := d.db.ExecContext(ctx, createSQL)
	d.logQuery(target, createSQL, time.Since(start), 0, err)
	return stmts, err
}

func (d *Driver) AlterTable(ctx context.Context, req models.AlterTableRequest) ([]string, error) {
	target := d.resolveDB(req.Database, req.Schema)
	qTable := d.qualifiedTable(target, target, req.TableName)
	var stmts []string

	if req.NewTableName != "" && req.NewTableName != req.TableName {
		stmts = append(stmts, fmt.Sprintf("RENAME TABLE %s TO %s;", qTable, d.qualifiedTable(target, target, req.NewTableName)))
		qTable = d.qualifiedTable(target, target, req.NewTableName)
	}

	for _, col := range req.AddColumns {
		if strings.TrimSpace(col.Name) == "" {
			continue
		}
		dt := col.DataType
		if col.Length != "" && !strings.Contains(dt, "(") {
			dt = fmt.Sprintf("%s(%s)", dt, col.Length)
		}
		stmt := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", qTable, d.QuoteIdentifier(col.Name), dt)
		if !col.Nullable {
			stmt += " NOT NULL"
		}
		if col.DefaultValue != "" {
			stmt += " DEFAULT " + col.DefaultValue
		}
		stmts = append(stmts, stmt+";")
	}

	for _, col := range req.ModColumns {
		if col.Name == "" {
			continue
		}
		dt := col.DataType
		if dt == "" {
			dt = "VARCHAR(255)"
		}
		if col.Length != "" && !strings.Contains(dt, "(") {
			dt = fmt.Sprintf("%s(%s)", dt, col.Length)
		}
		oldName := col.OldName
		if oldName == "" {
			oldName = col.Name
		}
		stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s CHANGE COLUMN %s %s %s;",
			qTable, d.QuoteIdentifier(oldName), d.QuoteIdentifier(col.Name), dt))
	}

	for _, dropCol := range req.DropColumns {
		if strings.TrimSpace(dropCol) != "" {
			stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s;", qTable, d.QuoteIdentifier(dropCol)))
		}
	}

	for _, dropIdx := range req.DropIndexes {
		if strings.TrimSpace(dropIdx) != "" {
			stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s DROP INDEX %s;", qTable, d.QuoteIdentifier(dropIdx)))
		}
	}

	for _, idx := range req.AddIndexes {
		if len(idx.Columns) == 0 || idx.Name == "" {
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
		stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s ADD %sINDEX %s (%s);",
			qTable, u, d.QuoteIdentifier(idx.Name), strings.Join(qCols, ", ")))
	}

	if req.PreviewOnly {
		return stmts, nil
	}

	for _, s := range stmts {
		start := time.Now()
		_, err := d.db.ExecContext(ctx, s)
		d.logQuery(target, s, time.Since(start), 0, err)
		if err != nil {
			return stmts, err
		}
	}
	return stmts, nil
}

func (d *Driver) DropTable(ctx context.Context, dbName, schema, table string) error {
	target := d.resolveDB(dbName, schema)
	sqlStr := fmt.Sprintf("DROP TABLE IF EXISTS %s", d.qualifiedTable(target, target, table))
	start := time.Now()
	_, err := d.db.ExecContext(ctx, sqlStr)
	d.logQuery(target, sqlStr, time.Since(start), 0, err)
	return err
}

func (d *Driver) TruncateTable(ctx context.Context, dbName, schema, table string) error {
	target := d.resolveDB(dbName, schema)
	sqlStr := fmt.Sprintf("TRUNCATE TABLE %s", d.qualifiedTable(target, target, table))
	start := time.Now()
	_, err := d.db.ExecContext(ctx, sqlStr)
	d.logQuery(target, sqlStr, time.Since(start), 0, err)
	return err
}
