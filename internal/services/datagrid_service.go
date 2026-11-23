package services

import (
	"context"
	"errors"

	"database-manager/internal/drivers"
	"database-manager/internal/models"
)

var ErrReadOnlySession = errors.New("operation blocked: connection is configured in Read-Only mode")

// DataGridService handles relational table data grids, inline CRUD, table DDL designer, and MongoDB document operations.
type DataGridService struct {
	pool *PoolManager
}

// NewDataGridService creates a new DataGridService.
func NewDataGridService(pool *PoolManager) *DataGridService {
	return &DataGridService{pool: pool}
}

func (s *DataGridService) requireWritable(sess *ActiveSession, previewOnly bool) error {
	if sess.Config.IsReadOnly && !previewOnly {
		return ErrReadOnlySession
	}
	return nil
}

// FetchTableData fetches paginated rows from a relational table.
func (s *DataGridService) FetchTableData(ctx context.Context, connID string, params models.DataFetchParams) (*models.DataGridResult, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return nil, err
	}
	relDrv, ok := sess.Driver.(drivers.RelationalDriver)
	if !ok {
		return nil, errors.New("relational data grid is not supported on document databases")
	}
	return relDrv.FetchTableData(ctx, params)
}

func (s *DataGridService) InsertRow(ctx context.Context, connID string, mutation models.RowMutation) (string, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return "", err
	}
	if err := s.requireWritable(sess, false); err != nil {
		return "", err
	}
	relDrv, ok := sess.Driver.(drivers.RelationalDriver)
	if !ok {
		return "", errors.New("not a relational database")
	}
	return relDrv.InsertRow(ctx, mutation)
}

func (s *DataGridService) UpdateRow(ctx context.Context, connID string, mutation models.RowMutation) (string, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return "", err
	}
	if err := s.requireWritable(sess, false); err != nil {
		return "", err
	}
	relDrv, ok := sess.Driver.(drivers.RelationalDriver)
	if !ok {
		return "", errors.New("not a relational database")
	}
	return relDrv.UpdateRow(ctx, mutation)
}

func (s *DataGridService) DeleteRows(ctx context.Context, connID, dbName, schema, table string, pkRows []map[string]string) (int64, string, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return 0, "", err
	}
	if err := s.requireWritable(sess, false); err != nil {
		return 0, "", err
	}
	relDrv, ok := sess.Driver.(drivers.RelationalDriver)
	if !ok {
		return 0, "", errors.New("not a relational database")
	}
	return relDrv.DeleteRows(ctx, dbName, schema, table, pkRows)
}

func (s *DataGridService) CreateTable(ctx context.Context, connID string, req models.CreateTableRequest) ([]string, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return nil, err
	}
	if err := s.requireWritable(sess, req.PreviewOnly); err != nil {
		return nil, err
	}
	relDrv, ok := sess.Driver.(drivers.RelationalDriver)
	if !ok {
		return nil, errors.New("not a relational database")
	}
	return relDrv.CreateTable(ctx, req)
}

func (s *DataGridService) AlterTable(ctx context.Context, connID string, req models.AlterTableRequest) ([]string, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return nil, err
	}
	if err := s.requireWritable(sess, req.PreviewOnly); err != nil {
		return nil, err
	}
	relDrv, ok := sess.Driver.(drivers.RelationalDriver)
	if !ok {
		return nil, errors.New("not a relational database")
	}
	return relDrv.AlterTable(ctx, req)
}

func (s *DataGridService) DropTable(ctx context.Context, connID, dbName, schema, table string) error {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return err
	}
	if err := s.requireWritable(sess, false); err != nil {
		return err
	}
	relDrv, ok := sess.Driver.(drivers.RelationalDriver)
	if !ok {
		return errors.New("not a relational database")
	}
	return relDrv.DropTable(ctx, dbName, schema, table)
}

func (s *DataGridService) TruncateTable(ctx context.Context, connID, dbName, schema, table string) error {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return err
	}
	if err := s.requireWritable(sess, false); err != nil {
		return err
	}
	relDrv, ok := sess.Driver.(drivers.RelationalDriver)
	if !ok {
		return errors.New("not a relational database")
	}
	return relDrv.TruncateTable(ctx, dbName, schema, table)
}

// MongoDB Document Operations

func (s *DataGridService) FindMongoDocuments(ctx context.Context, connID string, params models.MongoFindParams) (*models.DocumentGridResult, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return nil, err
	}
	docDrv, ok := sess.Driver.(drivers.DocumentDriver)
	if !ok {
		return nil, errors.New("connection is not a document database")
	}
	return docDrv.FindDocuments(ctx, params)
}

func (s *DataGridService) ListMongoIndexes(ctx context.Context, connID, dbName, collection string) ([]models.MongoIndex, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return nil, err
	}
	docDrv, ok := sess.Driver.(drivers.DocumentDriver)
	if !ok {
		return nil, errors.New("connection is not a document database")
	}
	return docDrv.ListIndexes(ctx, dbName, collection)
}

func (s *DataGridService) CreateMongoIndex(ctx context.Context, connID, dbName, collection, keysJSON string, unique bool, name string) error {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return err
	}
	if err := s.requireWritable(sess, false); err != nil {
		return err
	}
	docDrv, ok := sess.Driver.(drivers.DocumentDriver)
	if !ok {
		return errors.New("connection is not a document database")
	}
	return docDrv.CreateIndex(ctx, dbName, collection, keysJSON, unique, name)
}

func (s *DataGridService) DropMongoIndex(ctx context.Context, connID, dbName, collection, indexName string) error {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return err
	}
	if err := s.requireWritable(sess, false); err != nil {
		return err
	}
	docDrv, ok := sess.Driver.(drivers.DocumentDriver)
	if !ok {
		return errors.New("connection is not a document database")
	}
	return docDrv.DropIndex(ctx, dbName, collection, indexName)
}

func (s *DataGridService) CreateMongoCollection(ctx context.Context, connID, dbName, collection string) error {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return err
	}
	if err := s.requireWritable(sess, false); err != nil {
		return err
	}
	docDrv, ok := sess.Driver.(drivers.DocumentDriver)
	if !ok {
		return errors.New("connection is not a document database")
	}
	return docDrv.CreateCollection(ctx, dbName, collection)
}

func (s *DataGridService) DropMongoCollection(ctx context.Context, connID, dbName, collection string) error {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return err
	}
	if err := s.requireWritable(sess, false); err != nil {
		return err
	}
	docDrv, ok := sess.Driver.(drivers.DocumentDriver)
	if !ok {
		return errors.New("connection is not a document database")
	}
	return docDrv.DropCollection(ctx, dbName, collection)
}

func (s *DataGridService) InsertMongoDocument(ctx context.Context, connID, dbName, collection, docJSON string) (string, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return "", err
	}
	if err := s.requireWritable(sess, false); err != nil {
		return "", err
	}
	docDrv, ok := sess.Driver.(drivers.DocumentDriver)
	if !ok {
		return "", errors.New("connection is not a document database")
	}
	return docDrv.InsertDocument(ctx, dbName, collection, docJSON)
}

func (s *DataGridService) UpdateMongoDocument(ctx context.Context, connID, dbName, collection, idStr, docJSON string) error {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return err
	}
	if err := s.requireWritable(sess, false); err != nil {
		return err
	}
	docDrv, ok := sess.Driver.(drivers.DocumentDriver)
	if !ok {
		return errors.New("connection is not a document database")
	}
	return docDrv.UpdateDocument(ctx, dbName, collection, idStr, docJSON)
}

func (s *DataGridService) DeleteMongoDocuments(ctx context.Context, connID, dbName, collection string, ids []string) (int64, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return 0, err
	}
	if err := s.requireWritable(sess, false); err != nil {
		return 0, err
	}
	docDrv, ok := sess.Driver.(drivers.DocumentDriver)
	if !ok {
		return 0, errors.New("connection is not a document database")
	}
	return docDrv.DeleteDocuments(ctx, dbName, collection, ids)
}

func (s *DataGridService) RunMongoAggregation(ctx context.Context, connID, dbName, collection, pipelineJSON string) (*models.DocumentGridResult, error) {
	sess, err := s.pool.GetSession(ctx, connID)
	if err != nil {
		return nil, err
	}
	docDrv, ok := sess.Driver.(drivers.DocumentDriver)
	if !ok {
		return nil, errors.New("connection is not a document database")
	}
	return docDrv.RunAggregation(ctx, dbName, collection, pipelineJSON)
}
