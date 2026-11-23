package postgres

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
	if req.Schema == "" {
		req.Schema = "public"
	}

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
		if col.IsAutoIncrement && (strings.EqualFold(dt, "INT") || strings.EqualFold(dt, "INTEGER")) {
			dt = "SERIAL"
		} else if col.IsAutoIncrement && strings.EqualFold(dt, "BIGINT") {
			dt = "BIGSERIAL"
		} else if col.Length != "" && !strings.Contains(dt, "(") {
			dt = fmt.Sprintf("%s(%s)", dt, col.Length)
		}

		line := fmt.Sprintf("  %s %s", d.QuoteIdentifier(col.Name), dt)
		if !col.Nullable {
			line += " NOT NULL"
		}
		if col.IsUnique && !col.IsPrimaryKey {
			line += " UNIQUE"
		}
		if col.DefaultValue != "" && !col.IsAutoIncrement {
			line += " DEFAULT " + col.DefaultValue
		}
		colLines = append(colLines, line)
		if col.IsPrimaryKey {
			pkCols = append(pkCols, d.QuoteIdentifier(col.Name))
		}
	}

	if len(pkCols) > 0 {
		colLines = append(colLines, fmt.Sprintf("  PRIMARY KEY (%s)", strings.Join(pkCols, ", ")))
	}

	qTable := d.qualifiedTable(req.Schema, req.TableName)
	createSQL := fmt.Sprintf("CREATE TABLE %s (\n%s\n);", qTable, strings.Join(colLines, ",\n"))
	stmts := []string{createSQL}

	for _, idx := range req.Indexes {
		if idx.IsPrimary || len(idx.Columns) == 0 || idx.Name == "" {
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
		stmts = append(stmts, fmt.Sprintf("CREATE %sINDEX %s ON %s (%s);",
			u, d.QuoteIdentifier(idx.Name), qTable, strings.Join(qCols, ", ")))
	}

	if req.PreviewOnly {
		return stmts, nil
	}

	pool, err := d.getDB(ctx, req.Database)
	if err != nil {
		return stmts, err
	}
	for _, s := range stmts {
		start := time.Now()
		_, err := pool.ExecContext(ctx, s)
		d.logQuery(req.Database, s, time.Since(start), 0, err)
		if err != nil {
			return stmts, err
		}
	}
	return stmts, nil
}

func (d *Driver) AlterTable(ctx context.Context, req models.AlterTableRequest) ([]string, error) {
	if req.Schema == "" {
		req.Schema = "public"
	}
	qTable := d.qualifiedTable(req.Schema, req.TableName)
	var stmts []string

	if req.NewTableName != "" && req.NewTableName != req.TableName {
		stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s RENAME TO %s;", qTable, d.QuoteIdentifier(req.NewTableName)))
		qTable = d.qualifiedTable(req.Schema, req.NewTableName)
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
		if col.OldName != "" && col.Name != "" && col.OldName != col.Name {
			stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s;",
				qTable, d.QuoteIdentifier(col.OldName), d.QuoteIdentifier(col.Name)))
		}
		if col.DataType != "" {
			dt := col.DataType
			if col.Length != "" && !strings.Contains(dt, "(") {
				dt = fmt.Sprintf("%s(%s)", dt, col.Length)
			}
			stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s TYPE %s;",
				qTable, d.QuoteIdentifier(col.Name), dt))
		}
	}

	for _, dropCol := range req.DropColumns {
		if strings.TrimSpace(dropCol) != "" {
			stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s;", qTable, d.QuoteIdentifier(dropCol)))
		}
	}

	for _, dropIdx := range req.DropIndexes {
		if strings.TrimSpace(dropIdx) != "" {
			stmts = append(stmts, fmt.Sprintf("DROP INDEX IF EXISTS %s.%s;", d.QuoteIdentifier(req.Schema), d.QuoteIdentifier(dropIdx)))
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
		stmts = append(stmts, fmt.Sprintf("CREATE %sINDEX %s ON %s (%s);",
			u, d.QuoteIdentifier(idx.Name), qTable, strings.Join(qCols, ", ")))
	}

	if req.PreviewOnly {
		return stmts, nil
	}

	pool, err := d.getDB(ctx, req.Database)
	if err != nil {
		return stmts, err
	}
	for _, s := range stmts {
		start := time.Now()
		_, err := pool.ExecContext(ctx, s)
		d.logQuery(req.Database, s, time.Since(start), 0, err)
		if err != nil {
			return stmts, err
		}
	}
	return stmts, nil
}

func (d *Driver) DropTable(ctx context.Context, dbName, schema, table string) error {
	pool, err := d.getDB(ctx, dbName)
	if err != nil {
		return err
	}
	sqlStr := fmt.Sprintf("DROP TABLE IF EXISTS %s CASCADE", d.qualifiedTable(schema, table))
	start := time.Now()
	_, err = pool.ExecContext(ctx, sqlStr)
	d.logQuery(dbName, sqlStr, time.Since(start), 0, err)
	return err
}

func (d *Driver) TruncateTable(ctx context.Context, dbName, schema, table string) error {
	pool, err := d.getDB(ctx, dbName)
	if err != nil {
		return err
	}
	sqlStr := fmt.Sprintf("TRUNCATE TABLE %s RESTART IDENTITY CASCADE", d.qualifiedTable(schema, table))
	start := time.Now()
	_, err = pool.ExecContext(ctx, sqlStr)
	d.logQuery(dbName, sqlStr, time.Since(start), 0, err)
	return err
}
