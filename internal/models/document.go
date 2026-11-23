package models

// CollectionSummary represents a MongoDB collection with statistics.
type CollectionSummary struct {
	Name          string `json:"name"`
	DocumentCount int64  `json:"document_count"`
	StorageBytes  int64  `json:"storage_bytes"`
	AvgObjBytes   int64  `json:"avg_obj_bytes"`
	IndexBytes    int64  `json:"index_bytes"`
	IndexCount    int    `json:"index_count"`
	IsCapped      bool   `json:"is_capped"`
}

// InferredField represents a field discovered via MongoDB Dynamic Schema Sampling.
type InferredField struct {
	Path        string   `json:"path"`
	Types       []string `json:"types"`        // e.g. ["String", "ObjectId", "Int32"]
	PrimaryType string   `json:"primary_type"` // Dominant BSON type
	Frequency   float64  `json:"frequency"`    // 0.0 to 100.0 percentage of sampled docs
	Count       int      `json:"count"`
	SampleValue string   `json:"sample_value"`
	IsNested    bool     `json:"is_nested"`
}

// MongoIndex represents an index on a MongoDB collection.
type MongoIndex struct {
	Name       string            `json:"name"`
	Keys       map[string]any    `json:"keys"`
	KeySummary string            `json:"key_summary"`
	Unique     bool              `json:"unique"`
	Sparse     bool              `json:"sparse"`
	TTLSeconds int64             `json:"ttl_seconds"`
	SizeBytes  int64             `json:"size_bytes"`
	Fields     map[string]string `json:"fields"`
}

// MongoFindParams holds query bar parameters for the MongoDB Document Explorer.
type MongoFindParams struct {
	Database   string `json:"database"`
	Collection string `json:"collection"`
	FilterJSON string `json:"filter_json"` // e.g. { "status": "ACTIVE" }
	ProjectJSON string `json:"project_json"`
	SortJSON   string `json:"sort_json"` // e.g. { "_id": -1 }
	Page       int    `json:"page"`
	PageSize   int    `json:"page_size"`
	ViewMode   string `json:"view_mode"` // "table" or "json"
}

// MongoDocumentRow represents a single MongoDB document in both flattened table and raw JSON forms.
type MongoDocumentRow struct {
	ID         string            `json:"id"`
	RawJSON    string            `json:"raw_json"`
	PrettyJSON string            `json:"pretty_json"`
	Fields     map[string]string `json:"fields"`
	FieldTypes map[string]string `json:"field_types"`
}

// DocumentGridResult holds the result of a MongoDB find or aggregation query.
type DocumentGridResult struct {
	Database      string             `json:"database"`
	Collection    string             `json:"collection"`
	Columns       []string           `json:"columns"` // Flattened field names for Table View
	InferredSchema []InferredField   `json:"inferred_schema"`
	Documents     []MongoDocumentRow `json:"documents"`
	TotalDocs     int64              `json:"total_docs"`
	Page          int                `json:"page"`
	PageSize      int                `json:"page_size"`
	TotalPages    int                `json:"total_pages"`
	FilterJSON    string             `json:"filter_json"`
	ProjectJSON   string             `json:"project_json"`
	SortJSON      string             `json:"sort_json"`
	ViewMode      string             `json:"view_mode"`
	ExecutedQuery string             `json:"executed_query"`
	DurationMs    int64              `json:"duration_ms"`
}
