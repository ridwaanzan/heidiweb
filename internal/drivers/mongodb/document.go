package mongodb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"database-manager/internal/models"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (d *Driver) FindDocuments(ctx context.Context, params models.MongoFindParams) (*models.DocumentGridResult, error) {
	if params.Page < 1 {
		params.Page = 1
	}
	if params.PageSize < 1 {
		params.PageSize = 50
	}
	if params.ViewMode == "" {
		params.ViewMode = "table"
	}

	target := d.resolveDB(params.Database)
	coll := d.client.Database(target).Collection(params.Collection)

	filterDoc, err := ParseBSONFilter(strings.TrimSpace(params.FilterJSON))
	if err != nil {
		return nil, err
	}
	projectDoc, err := ParseBSONFilter(strings.TrimSpace(params.ProjectJSON))
	if err != nil {
		return nil, err
	}
	sortDoc, err := ParseBSONFilter(strings.TrimSpace(params.SortJSON))
	if err != nil {
		return nil, err
	}
	if len(sortDoc) == 0 {
		sortDoc = bson.D{{Key: "_id", Value: -1}}
	}

	startCount := time.Now()
	totalDocs, err := coll.CountDocuments(ctx, filterDoc)
	d.logCommand(target, fmt.Sprintf(`db.%s.countDocuments(%s)`, params.Collection, defaultJSON(params.FilterJSON)), time.Since(startCount), 1, err)
	if err != nil {
		return nil, err
	}

	skip := int64((params.Page - 1) * params.PageSize)
	findOpts := options.Find().SetSkip(skip).SetLimit(int64(params.PageSize)).SetSort(sortDoc)
	if len(projectDoc) > 0 {
		findOpts.SetProjection(projectDoc)
	}

	cmdDesc := fmt.Sprintf(`db.%s.find(%s).sort(%s).skip(%d).limit(%d)`,
		params.Collection,
		defaultJSON(params.FilterJSON),
		defaultJSON(params.SortJSON),
		skip,
		params.PageSize,
	)

	startFind := time.Now()
	cursor, err := coll.Find(ctx, filterDoc, findOpts)
	dur := time.Since(startFind)
	if err != nil {
		d.logCommand(target, cmdDesc, dur, 0, err)
		return nil, err
	}
	defer cursor.Close(ctx)

	docs, columns, err := decodeCursorDocuments(ctx, cursor)
	d.logCommand(target, cmdDesc, dur, int64(len(docs)), err)
	if err != nil {
		return nil, err
	}

	inferred, _ := d.InferCollectionSchema(ctx, target, params.Collection, 100)
	totalPages := int(math.Ceil(float64(totalDocs) / float64(params.PageSize)))
	if totalPages < 1 {
		totalPages = 1
	}

	return &models.DocumentGridResult{
		Database:       target,
		Collection:     params.Collection,
		Columns:        columns,
		InferredSchema: inferred,
		Documents:      docs,
		TotalDocs:      totalDocs,
		Page:           params.Page,
		PageSize:       params.PageSize,
		TotalPages:     totalPages,
		FilterJSON:     params.FilterJSON,
		ProjectJSON:    params.ProjectJSON,
		SortJSON:       params.SortJSON,
		ViewMode:       params.ViewMode,
		ExecutedQuery:  cmdDesc,
		DurationMs:     dur.Milliseconds(),
	}, nil
}

func (d *Driver) InsertDocument(ctx context.Context, dbName, collection, docJSON string) (string, error) {
	target := d.resolveDB(dbName)
	var doc bson.M
	if err := bson.UnmarshalExtJSON([]byte(docJSON), false, &doc); err != nil {
		if jsonErr := json.Unmarshal([]byte(docJSON), &doc); jsonErr != nil {
			return "", fmt.Errorf("invalid document JSON: %w", err)
		}
	}

	start := time.Now()
	res, err := d.client.Database(target).Collection(collection).InsertOne(ctx, doc)
	d.logCommand(target, fmt.Sprintf(`db.%s.insertOne(%s)`, collection, docJSON), time.Since(start), 1, err)
	if err != nil {
		return "", err
	}
	return FormatBSONValue(res.InsertedID), nil
}

func (d *Driver) UpdateDocument(ctx context.Context, dbName, collection, idStr, docJSON string) error {
	if strings.TrimSpace(idStr) == "" {
		return errors.New("document _id is required for update")
	}
	target := d.resolveDB(dbName)

	var replacement bson.M
	if err := bson.UnmarshalExtJSON([]byte(docJSON), false, &replacement); err != nil {
		if jsonErr := json.Unmarshal([]byte(docJSON), &replacement); jsonErr != nil {
			return fmt.Errorf("invalid document JSON: %w", err)
		}
	}
	delete(replacement, "_id")

	idVal := ParseIDValue(idStr)
	filter := bson.M{"_id": idVal}
	update := bson.M{"$set": replacement}

	start := time.Now()
	_, err := d.client.Database(target).Collection(collection).UpdateOne(ctx, filter, update)
	d.logCommand(target, fmt.Sprintf(`db.%s.updateOne({ _id: %q }, { $set: ... })`, collection, idStr), time.Since(start), 1, err)
	return err
}

func (d *Driver) DeleteDocuments(ctx context.Context, dbName, collection string, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, errors.New("no document _id values specified")
	}
	target := d.resolveDB(dbName)
	var parsedIDs []any
	for _, s := range ids {
		parsedIDs = append(parsedIDs, ParseIDValue(s))
	}

	filter := bson.M{"_id": bson.M{"$in": parsedIDs}}
	start := time.Now()
	res, err := d.client.Database(target).Collection(collection).DeleteMany(ctx, filter)
	var delCnt int64
	if res != nil {
		delCnt = res.DeletedCount
	}
	d.logCommand(target, fmt.Sprintf(`db.%s.deleteMany({ _id: { $in: %v } })`, collection, ids), time.Since(start), delCnt, err)
	return delCnt, err
}

func (d *Driver) RunAggregation(ctx context.Context, dbName, collection, pipelineJSON string) (*models.DocumentGridResult, error) {
	target := d.resolveDB(dbName)
	var stages []bson.D
	if err := bson.UnmarshalExtJSON([]byte(pipelineJSON), false, &stages); err != nil {
		var rawArr []map[string]any
		if jsonErr := json.Unmarshal([]byte(pipelineJSON), &rawArr); jsonErr != nil {
			return nil, fmt.Errorf("aggregation pipeline must be a JSON array of stage objects: %w", err)
		}
		for _, m := range rawArr {
			var st bson.D
			for k, v := range m {
				st = append(st, bson.E{Key: k, Value: v})
			}
			stages = append(stages, st)
		}
	}

	cmdDesc := fmt.Sprintf(`db.%s.aggregate(%s)`, collection, pipelineJSON)
	start := time.Now()
	cursor, err := d.client.Database(target).Collection(collection).Aggregate(ctx, stages)
	dur := time.Since(start)
	if err != nil {
		d.logCommand(target, cmdDesc, dur, 0, err)
		return nil, err
	}
	defer cursor.Close(ctx)

	docs, columns, err := decodeCursorDocuments(ctx, cursor)
	d.logCommand(target, cmdDesc, dur, int64(len(docs)), err)
	if err != nil {
		return nil, err
	}

	return &models.DocumentGridResult{
		Database:      target,
		Collection:    collection,
		Columns:       columns,
		Documents:     docs,
		TotalDocs:     int64(len(docs)),
		Page:          1,
		PageSize:      len(docs),
		TotalPages:    1,
		ExecutedQuery: cmdDesc,
		DurationMs:    dur.Milliseconds(),
	}, nil
}

func (d *Driver) RunCommand(ctx context.Context, dbName, commandJSON string) (*models.QueryExecutionResult, error) {
	target := d.resolveDB(dbName)
	cmdDoc, err := ParseBSONFilter(strings.TrimSpace(commandJSON))
	if err != nil {
		return nil, err
	}

	start := time.Now()
	var out bson.M
	err = d.client.Database(target).RunCommand(ctx, cmdDoc).Decode(&out)
	dur := time.Since(start)
	d.logCommand(target, fmt.Sprintf(`db.runCommand(%s)`, commandJSON), dur, 1, err)

	res := &models.QueryExecutionResult{
		Query:           commandJSON,
		Database:        target,
		TotalDurationMs: dur.Milliseconds(),
		ExecutedAt:      start,
	}
	if err != nil {
		res.Error = err.Error()
		res.ResultSets = []models.ResultSet{{
			Index:      1,
			Statement:  commandJSON,
			DurationMs: dur.Milliseconds(),
			Error:      err.Error(),
		}}
		return res, nil
	}

	_, pretty := MarshalDocJSON(out)
	res.ResultSets = []models.ResultSet{{
		Index:      1,
		Statement:  commandJSON,
		Columns:    []string{"Command Result (JSON)"},
		Rows:       [][]models.DataCell{{{Value: pretty, IsJSON: true}}},
		RowCount:   1,
		IsSelect:   true,
		DurationMs: dur.Milliseconds(),
	}}
	return res, nil
}

func decodeCursorDocuments(ctx context.Context, cursor interface {
	Next(context.Context) bool
	Decode(any) error
	Err() error
}) ([]models.MongoDocumentRow, []string, error) {
	var docs []models.MongoDocumentRow
	colSet := make(map[string]bool)
	var columns []string

	for cursor.Next(ctx) {
		var raw bson.M
		if err := cursor.Decode(&raw); err != nil {
			continue
		}
		compact, pretty := MarshalDocJSON(raw)
		row := models.MongoDocumentRow{
			ID:         FormatBSONValue(raw["_id"]),
			RawJSON:    compact,
			PrettyJSON: pretty,
			Fields:     make(map[string]string, len(raw)),
			FieldTypes: make(map[string]string, len(raw)),
		}
		for k, v := range raw {
			if !colSet[k] {
				colSet[k] = true
				columns = append(columns, k)
			}
			row.Fields[k] = FormatBSONValue(v)
			row.FieldTypes[k] = BSONTypeName(v)
		}
		docs = append(docs, row)
	}

	sort.SliceStable(columns, func(i, j int) bool {
		if columns[i] == "_id" {
			return true
		}
		if columns[j] == "_id" {
			return false
		}
		return columns[i] < columns[j]
	})

	return docs, columns, cursor.Err()
}

func defaultJSON(s string) string {
	if strings.TrimSpace(s) == "" {
		return "{}"
	}
	return strings.TrimSpace(s)
}
