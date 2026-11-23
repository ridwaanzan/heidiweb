package models

// DatabaseItem represents a database or top-level schema node in the sidebar tree.
type DatabaseItem struct {
	Name       string   `json:"name"`
	SizeBytes  int64    `json:"size_bytes"`
	TableCount int      `json:"table_count"`
	Schemas    []string `json:"schemas,omitempty"`
}

// TableSummary represents summary metadata for a table in a database/schema.
type TableSummary struct {
	Name       string `json:"name"`
	Schema     string `json:"schema"`
	Engine     string `json:"engine"`
	RowCount   int64  `json:"row_count"`
	DataBytes  int64  `json:"data_bytes"`
	IndexBytes int64  `json:"index_bytes"`
	TotalBytes int64  `json:"total_bytes"`
	Collation  string `json:"collation"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
	Comment    string `json:"comment"`
}

// ViewSummary represents a database view.
type ViewSummary struct {
	Name       string `json:"name"`
	Schema     string `json:"schema"`
	Definition string `json:"definition"`
}

// RoutineSummary represents a stored procedure, function, or PL/SQL package.
type RoutineSummary struct {
	Name       string `json:"name"`
	Schema     string `json:"schema"`
	Type       string `json:"type"` // PROCEDURE, FUNCTION, PACKAGE
	ReturnType string `json:"return_type"`
	Definition string `json:"definition"`
}

// TriggerSummary represents a table trigger.
type TriggerSummary struct {
	Name      string `json:"name"`
	Schema    string `json:"schema"`
	TableName string `json:"table_name"`
	Timing    string `json:"timing"` // BEFORE, AFTER, INSTEAD OF
	Event     string `json:"event"`  // INSERT, UPDATE, DELETE
	Statement string `json:"statement"`
}

// ColumnDef represents a column in a relational table structure or designer.
type ColumnDef struct {
	OrdinalPosition int    `json:"ordinal_position"`
	Name            string `json:"name"`
	OldName         string `json:"old_name,omitempty"`
	DataType        string `json:"data_type"`
	ColumnType      string `json:"column_type"` // Full type e.g. varchar(255)
	Length          string `json:"length"`
	Nullable        bool   `json:"nullable"`
	DefaultValue    string `json:"default_value"`
	HasDefault      bool   `json:"has_default"`
	IsPrimaryKey    bool   `json:"is_primary_key"`
	IsAutoIncrement bool   `json:"is_auto_increment"`
	IsUnsigned      bool   `json:"is_unsigned"`
	IsUnique        bool   `json:"is_unique"`
	Collation       string `json:"collation"`
	Extra           string `json:"extra"`
	Comment         string `json:"comment"`
}

// IndexDef represents an index on a relational table.
type IndexDef struct {
	Name      string   `json:"name"`
	Columns   []string `json:"columns"`
	IsPrimary bool     `json:"is_primary"`
	IsUnique  bool     `json:"is_unique"`
	IndexType string   `json:"index_type"` // BTREE, HASH, FULLTEXT, GIN, NORMAL
}

// ForeignKeyDef represents a foreign key constraint on a relational table.
type ForeignKeyDef struct {
	Name             string   `json:"name"`
	Columns          []string `json:"columns"`
	ReferencedSchema string   `json:"referenced_schema"`
	ReferencedTable  string   `json:"referenced_table"`
	ReferencedCols   []string `json:"referenced_cols"`
	OnUpdate         string   `json:"on_update"`
	OnDelete         string   `json:"on_delete"`
}

// TableStructure holds the complete metadata for the Table Structure / Designer tab.
type TableStructure struct {
	Database    string          `json:"database"`
	Schema      string          `json:"schema"`
	TableName   string          `json:"table_name"`
	Engine      string          `json:"engine"`
	Collation   string          `json:"collation"`
	Comment     string          `json:"comment"`
	RowCount    int64           `json:"row_count"`
	DataBytes   int64           `json:"data_bytes"`
	Columns     []ColumnDef     `json:"columns"`
	PrimaryKeys []string        `json:"primary_keys"`
	Indexes     []IndexDef      `json:"indexes"`
	ForeignKeys []ForeignKeyDef `json:"foreign_keys"`
	DDL         string          `json:"ddl"`
}

// CreateTableRequest defines parameters for creating a new relational table from the Visual Table Designer.
type CreateTableRequest struct {
	Database    string          `json:"database"`
	Schema      string          `json:"schema"`
	TableName   string          `json:"table_name"`
	Engine      string          `json:"engine"`
	Collation   string          `json:"collation"`
	Comment     string          `json:"comment"`
	Columns     []ColumnDef     `json:"columns"`
	Indexes     []IndexDef      `json:"indexes"`
	ForeignKeys []ForeignKeyDef `json:"foreign_keys"`
	PreviewOnly bool            `json:"preview_only"`
}

// AlterTableRequest defines schema changes from the Visual Table Designer.
type AlterTableRequest struct {
	Database     string      `json:"database"`
	Schema       string      `json:"schema"`
	TableName    string      `json:"table_name"`
	NewTableName string      `json:"new_table_name,omitempty"`
	AddColumns   []ColumnDef `json:"add_columns"`
	ModColumns   []ColumnDef `json:"mod_columns"`
	DropColumns  []string    `json:"drop_columns"`
	AddIndexes   []IndexDef  `json:"add_indexes"`
	DropIndexes  []string    `json:"drop_indexes"`
	PreviewOnly  bool        `json:"preview_only"`
}
