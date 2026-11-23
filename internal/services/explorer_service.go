package services

import (
	"context"
	"errors"

	"database-manager/internal/drivers"
	"database-manager/internal/models"
)

// DatabaseObjectsBundle holds all objects in a relational schema or MongoDB database for the Database Summary Tab & Sidebar Tree.
type DatabaseObjectsBundle struct {
	Database    string                     `json:"database"`
	Schema      string                     `json:"schema"`
	Schemas     []string                   `json:"schemas"`
	IsMongo     bool                       `json:"is_mongo"`
	Tables      []models.TableSummary      `json:"tables"`
	Views       []models.ViewSummary       `json:"views"`
	Routines    []models.RoutineSummary    `json:"routines"`
	Triggers    []models.TriggerSummary    `json:"triggers"`
	Collections []models.CollectionSummary `json:"collections"`
	TotalBytes  int64                      `json:"total_bytes"`
	TotalRows   int64                      `json:"total_rows"`
}

// ExplorerService orchestrates schema introspection across RDBMS and Document engines.
type ExplorerService struct {
	pool *PoolManager
}

// NewExplorerService creates a new ExplorerService.
func NewExplorerService(pool *PoolManager) *ExplorerService {
	return &ExplorerService{pool: pool}
}

func (s *ExplorerService) GetServerInfo(ctx context.Context, connID string) (*models.ServerInfo, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return nil, err
	}
	return sess.Driver.GetServerInfo(ctx)
}

func (s *ExplorerService) KillProcess(ctx context.Context, connID, processID string) error {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return err
	}
	if sess.Config.IsReadOnly {
		return errors.New("cannot kill server process when connection is in Read-Only mode")
	}
	return sess.Driver.KillProcess(ctx, processID)
}

func (s *ExplorerService) ListDatabases(ctx context.Context, connID string) ([]models.DatabaseItem, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return nil, err
	}
	return sess.Driver.ListDatabases(ctx)
}

func (s *ExplorerService) GetDatabaseBundle(ctx context.Context, connID, dbName, schema string) (*DatabaseObjectsBundle, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return nil, err
	}

	if docDrv, ok := sess.Driver.(drivers.DocumentDriver); ok {
		cols, err := docDrv.ListCollections(ctx, dbName)
		if err != nil {
			return nil, err
		}
		var totalBytes, totalDocs int64
		for _, c := range cols {
			totalBytes += c.StorageBytes + c.IndexBytes
			totalDocs += c.DocumentCount
		}
		return &DatabaseObjectsBundle{
			Database:    dbName,
			Schema:      dbName,
			Schemas:     []string{dbName},
			IsMongo:     true,
			Collections: cols,
			TotalBytes:  totalBytes,
			TotalRows:   totalDocs,
		}, nil
	}

	relDrv, ok := sess.Driver.(drivers.RelationalDriver)
	if !ok {
		return nil, errors.New("driver does not implement RelationalDriver")
	}

	schemas, _ := relDrv.ListSchemas(ctx, dbName)
	if schema == "" && len(schemas) > 0 {
		schema = schemas[0]
	}

	tables, err := relDrv.ListTables(ctx, dbName, schema)
	if err != nil {
		return nil, err
	}
	views, _ := relDrv.ListViews(ctx, dbName, schema)
	routines, _ := relDrv.ListRoutines(ctx, dbName, schema)
	triggers, _ := relDrv.ListTriggers(ctx, dbName, schema)

	var totalBytes, totalRows int64
	for _, t := range tables {
		totalBytes += t.TotalBytes
		totalRows += t.RowCount
	}

	return &DatabaseObjectsBundle{
		Database:   dbName,
		Schema:     schema,
		Schemas:    schemas,
		Tables:     tables,
		Views:      views,
		Routines:   routines,
		Triggers:   triggers,
		TotalBytes: totalBytes,
		TotalRows:  totalRows,
	}, nil
}

func (s *ExplorerService) GetTableStructure(ctx context.Context, connID, dbName, schema, table string) (*models.TableStructure, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return nil, err
	}
	relDrv, ok := sess.Driver.(drivers.RelationalDriver)
	if !ok {
		return nil, errors.New("table structure only supported on relational databases")
	}
	return relDrv.GetTableStructure(ctx, dbName, schema, table)
}

// GetAutocompleteSchema returns a map of tableName -> []columnName for CodeMirror context-aware autocomplete.
func (s *ExplorerService) GetAutocompleteSchema(ctx context.Context, connID, dbName, schema string) (map[string][]string, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string)

	if docDrv, ok := sess.Driver.(drivers.DocumentDriver); ok {
		cols, err := docDrv.ListCollections(ctx, dbName)
		if err != nil {
			return out, nil
		}
		for i, c := range cols {
			if i < 20 {
				fields, _ := docDrv.InferCollectionSchema(ctx, dbName, c.Name, 20)
				var fNames []string
				for _, f := range fields {
					fNames = append(fNames, f.Path)
				}
				out[c.Name] = fNames
			} else {
				out[c.Name] = []string{"_id"}
			}
		}
		return out, nil
	}

	if relDrv, ok := sess.Driver.(drivers.RelationalDriver); ok {
		tables, err := relDrv.ListTables(ctx, dbName, schema)
		if err != nil {
			return out, nil
		}
		for i, t := range tables {
			if i < 40 {
				ts, err := relDrv.GetTableStructure(ctx, dbName, schema, t.Name)
				if err == nil && ts != nil {
					var colNames []string
					for _, col := range ts.Columns {
						colNames = append(colNames, col.Name)
					}
					out[t.Name] = colNames
					continue
				}
			}
			out[t.Name] = []string{}
		}
	}
	return out, nil
}
