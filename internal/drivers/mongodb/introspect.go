package mongodb

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"database-manager/internal/models"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (d *Driver) ListCollections(ctx context.Context, dbName string) ([]models.CollectionSummary, error) {
	target := d.resolveDB(dbName)
	start := time.Now()
	names, err := d.client.Database(target).ListCollectionNames(ctx, bson.D{})
	d.logCommand(target, `db.getCollectionNames()`, time.Since(start), int64(len(names)), err)
	if err != nil {
		return nil, err
	}
	sort.Strings(names)

	var summaries []models.CollectionSummary
	for _, name := range names {
		cs := models.CollectionSummary{
			Name: name,
		}
		var stats bson.M
		if err := d.client.Database(target).RunCommand(ctx, bson.D{{Key: "collStats", Value: name}}).Decode(&stats); err == nil {
			cs.DocumentCount = toInt64(stats["count"])
			cs.StorageBytes = toInt64(stats["storageSize"])
			cs.AvgObjBytes = toInt64(stats["avgObjSize"])
			cs.IndexBytes = toInt64(stats["totalIndexSize"])
			cs.IndexCount = int(toInt64(stats["nindexes"]))
			if capped, ok := stats["capped"].(bool); ok {
				cs.IsCapped = capped
			}
		} else {
			cnt, _ := d.client.Database(target).Collection(name).EstimatedDocumentCount(ctx)
			cs.DocumentCount = cnt
		}
		summaries = append(summaries, cs)
	}
	return summaries, nil
}

func (d *Driver) InferCollectionSchema(ctx context.Context, dbName, collection string, sampleSize int) ([]models.InferredField, error) {
	if sampleSize <= 0 {
		sampleSize = 100
	}
	target := d.resolveDB(dbName)
	coll := d.client.Database(target).Collection(collection)

	start := time.Now()
	opts := options.Find().SetLimit(int64(sampleSize)).SetSort(bson.D{{Key: "_id", Value: -1}})
	cursor, err := coll.Find(ctx, bson.D{}, opts)
	d.logCommand(target, fmt.Sprintf(`db.%s.find().sort({_id:-1}).limit(%d)`, collection, sampleSize), time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	type fieldStat struct {
		count     int
		typeMap   map[string]int
		sampleVal string
		isNested  bool
	}
	stats := make(map[string]*fieldStat)
	var fieldOrder []string
	sampledDocs := 0

	for cursor.Next(ctx) {
		var doc bson.M
		if err := cursor.Decode(&doc); err != nil {
			continue
		}
		sampledDocs++
		for k, v := range doc {
			st, exists := stats[k]
			if !exists {
				st = &fieldStat{typeMap: make(map[string]int)}
				stats[k] = st
				fieldOrder = append(fieldOrder, k)
			}
			st.count++
			tName := BSONTypeName(v)
			st.typeMap[tName]++
			if st.sampleVal == "" && v != nil {
				st.sampleVal = FormatBSONValue(v)
				if len(st.sampleVal) > 80 {
					st.sampleVal = st.sampleVal[:80] + "..."
				}
			}
			if tName == "Object" || tName == "Array" {
				st.isNested = true
			}
		}
	}

	sort.SliceStable(fieldOrder, func(i, j int) bool {
		if fieldOrder[i] == "_id" {
			return true
		}
		if fieldOrder[j] == "_id" {
			return false
		}
		return fieldOrder[i] < fieldOrder[j]
	})

	var fields []models.InferredField
	for _, name := range fieldOrder {
		st := stats[name]
		var types []string
		primaryType := "String"
		maxCnt := -1
		for t, cnt := range st.typeMap {
			types = append(types, t)
			if cnt > maxCnt {
				maxCnt = cnt
				primaryType = t
			}
		}
		sort.Strings(types)
		freq := 100.0
		if sampledDocs > 0 {
			freq = math.Round((float64(st.count)/float64(sampledDocs))*1000) / 10
		}
		fields = append(fields, models.InferredField{
			Path:        name,
			Types:       types,
			PrimaryType: primaryType,
			Frequency:   freq,
			Count:       st.count,
			SampleValue: st.sampleVal,
			IsNested:    st.isNested,
		})
	}
	return fields, nil
}

func (d *Driver) ListIndexes(ctx context.Context, dbName, collection string) ([]models.MongoIndex, error) {
	target := d.resolveDB(dbName)
	coll := d.client.Database(target).Collection(collection)
	start := time.Now()
	cursor, err := coll.Indexes().List(ctx)
	d.logCommand(target, fmt.Sprintf(`db.%s.getIndexes()`, collection), time.Since(start), 0, err)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	var indexes []models.MongoIndex
	for cursor.Next(ctx) {
		var raw bson.M
		if err := cursor.Decode(&raw); err != nil {
			continue
		}
		idx := models.MongoIndex{
			Name:   fmt.Sprintf("%v", raw["name"]),
			Keys:   make(map[string]any),
			Fields: make(map[string]string),
		}
		if u, ok := raw["unique"].(bool); ok {
			idx.Unique = u
		}
		if sp, ok := raw["sparse"].(bool); ok {
			idx.Sparse = sp
		}
		if ttl, ok := raw["expireAfterSeconds"]; ok {
			idx.TTLSeconds = toInt64(ttl)
		}
		if keyDoc, ok := raw["key"].(bson.M); ok {
			var parts []string
			for k, v := range keyDoc {
				idx.Keys[k] = v
				idx.Fields[k] = fmt.Sprintf("%v", v)
				parts = append(parts, fmt.Sprintf("%s: %v", k, v))
			}
			idx.KeySummary = "{ " + strings.Join(parts, ", ") + " }"
		}
		indexes = append(indexes, idx)
	}
	return indexes, nil
}

func (d *Driver) CreateIndex(ctx context.Context, dbName, collection, keysJSON string, unique bool, name string) error {
	target := d.resolveDB(dbName)
	keysDoc, err := ParseBSONFilter(keysJSON)
	if err != nil {
		return err
	}
	idxOpts := options.Index().SetUnique(unique)
	if strings.TrimSpace(name) != "" {
		idxOpts.SetName(strings.TrimSpace(name))
	}
	model := mongo.IndexModel{
		Keys:    keysDoc,
		Options: idxOpts,
	}
	start := time.Now()
	_, err = d.client.Database(target).Collection(collection).Indexes().CreateOne(ctx, model)
	d.logCommand(target, fmt.Sprintf(`db.%s.createIndex(%s)`, collection, keysJSON), time.Since(start), 1, err)
	return err
}

func (d *Driver) DropIndex(ctx context.Context, dbName, collection, indexName string) error {
	target := d.resolveDB(dbName)
	start := time.Now()
	_, err := d.client.Database(target).Collection(collection).Indexes().DropOne(ctx, indexName)
	d.logCommand(target, fmt.Sprintf(`db.%s.dropIndex(%q)`, collection, indexName), time.Since(start), 1, err)
	return err
}

func (d *Driver) CreateCollection(ctx context.Context, dbName, collection string) error {
	target := d.resolveDB(dbName)
	start := time.Now()
	err := d.client.Database(target).CreateCollection(ctx, collection)
	d.logCommand(target, fmt.Sprintf(`db.createCollection(%q)`, collection), time.Since(start), 1, err)
	return err
}

func (d *Driver) DropCollection(ctx context.Context, dbName, collection string) error {
	target := d.resolveDB(dbName)
	start := time.Now()
	err := d.client.Database(target).Collection(collection).Drop(ctx)
	d.logCommand(target, fmt.Sprintf(`db.%s.drop()`, collection), time.Since(start), 1, err)
	return err
}

func toInt64(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int32:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	default:
		return 0
	}
}
