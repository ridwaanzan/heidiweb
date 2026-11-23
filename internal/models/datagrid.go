package models

import "time"

// DataFetchParams specifies pagination, sorting, and filtering for a relational table data grid.
type DataFetchParams struct {
	Database    string `json:"database"`
	Schema      string `json:"schema"`
	Table       string `json:"table"`
	Page        int    `json:"page"`
	PageSize    int    `json:"page_size"`
	SortColumn  string `json:"sort_column"`
	SortDir     string `json:"sort_dir"`     // "ASC" or "DESC"
	WhereFilter string `json:"where_filter"` // Quick filter bar expression
}

// DataCell represents a single cell value in a table row.
type DataCell struct {
	Value  string `json:"value"`
	IsNull bool   `json:"is_null"`
	IsBlob bool   `json:"is_blob"`
	IsJSON bool   `json:"is_json"`
}

// DataGridResult holds paginated rows and metadata for the Data Grid tab.
type DataGridResult struct {
	Database      string              `json:"database"`
	Schema        string              `json:"schema"`
	Table         string              `json:"table"`
	Columns       []ColumnDef         `json:"columns"`
	PrimaryKeys   []string            `json:"primary_keys"`
	HiddenRowID   string              `json:"hidden_row_id,omitempty"` // ctid or rowid if no PK
	Rows          [][]DataCell        `json:"rows"`
	RowMaps       []map[string]string `json:"row_maps"`
	TotalRows     int64               `json:"total_rows"`
	Page          int                 `json:"page"`
	PageSize      int                 `json:"page_size"`
	TotalPages    int                 `json:"total_pages"`
	SortColumn    string              `json:"sort_column"`
	SortDir       string              `json:"sort_dir"`
	WhereFilter   string              `json:"where_filter"`
	ExecutedQuery string              `json:"executed_query"`
	DurationMs    int64               `json:"duration_ms"`
}

// RowMutation represents an inline insert, update, or delete operation on a table.
type RowMutation struct {
	Database    string            `json:"database"`
	Schema      string            `json:"schema"`
	Table       string            `json:"table"`
	PrimaryKey  map[string]string `json:"primary_key"`
	Values      map[string]string `json:"values"`
	NullColumns map[string]bool   `json:"null_columns"`
}

// ResultSet represents a single query output set in the Query Console.
type ResultSet struct {
	Index        int          `json:"index"`
	Statement    string       `json:"statement"`
	Columns      []string     `json:"columns"`
	Rows         [][]DataCell `json:"rows"`
	RowCount     int          `json:"row_count"`
	AffectedRows int64        `json:"affected_rows"`
	IsSelect     bool         `json:"is_select"`
	DurationMs   int64        `json:"duration_ms"`
	Error        string       `json:"error,omitempty"`
}

// QueryExecutionResult holds the output of one or more statements executed in the Query Console.
type QueryExecutionResult struct {
	Query           string      `json:"query"`
	Database        string      `json:"database"`
	ResultSets      []ResultSet `json:"result_sets"`
	TotalDurationMs int64       `json:"total_duration_ms"`
	TotalAffected   int64       `json:"total_affected"`
	Error           string      `json:"error,omitempty"`
	ExecutedAt      time.Time   `json:"executed_at"`
}

// QueryHistoryItem represents a logged query in the internal SQLite database.
type QueryHistoryItem struct {
	ID           int64     `json:"id"`
	ConnectionID string    `json:"connection_id"`
	DatabaseName string    `json:"database_name"`
	QueryText    string    `json:"query_text"`
	DurationMs   int64     `json:"duration_ms"`
	Status       string    `json:"status"` // "OK" or "ERROR"
	ErrorMessage string    `json:"error_message,omitempty"`
	ExecutedAt   time.Time `json:"executed_at"`
}

// SavedSnippet represents a bookmarked query or MongoDB command template.
type SavedSnippet struct {
	ID        int64        `json:"id"`
	Title     string       `json:"title"`
	DBType    DatabaseType `json:"db_type"`
	QueryText string       `json:"query_text"`
	CreatedAt time.Time    `json:"created_at"`
}

// QueryLogEntry represents a live entry in the HeidiSQL-style bottom SQL Log panel.
type QueryLogEntry struct {
	ID         int64     `json:"id"`
	Timestamp  time.Time `json:"timestamp"`
	Database   string    `json:"database"`
	Query      string    `json:"query"`
	DurationMs int64     `json:"duration_ms"`
	RowCount   int64     `json:"row_count"`
	Status     string    `json:"status"`
	Error      string    `json:"error,omitempty"`
}
