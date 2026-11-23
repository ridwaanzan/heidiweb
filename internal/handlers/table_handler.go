package handlers

import (
	"net/http"
	"strings"

	"database-manager/internal/middleware"
	"database-manager/internal/models"
	"database-manager/internal/services"

	"github.com/gin-gonic/gin"
)

// TableHandler handles relational Table Structure inspection, Visual Table Designer, and DDL execution.
type TableHandler struct {
	explorerSvc *services.ExplorerService
	gridSvc     *services.DataGridService
}

// NewTableHandler creates a new TableHandler.
func NewTableHandler(explorerSvc *services.ExplorerService, gridSvc *services.DataGridService) *TableHandler {
	return &TableHandler{
		explorerSvc: explorerSvc,
		gridSvc:     gridSvc,
	}
}

// Structure renders the Table Structure & Visual Designer tab for an existing table.
func (h *TableHandler) Structure(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.Query("db")
	schema := c.Query("schema")
	table := c.Query("table")

	ts, err := h.explorerSvc.GetTableStructure(c.Request.Context(), sess.Config.ID, dbName, schema, table)
	if err != nil {
		c.HTML(http.StatusOK, "toast.tmpl", gin.H{"Type": "error", "Message": err.Error()})
		return
	}

	c.HTML(http.StatusOK, "tab_table_structure.tmpl", gin.H{
		"Session":      sess.Config,
		"ActiveDB":     dbName,
		"ActiveSchema": schema,
		"Structure":    ts,
		"IsNewTable":   false,
	})
}

// NewTableForm renders the Visual Table Designer in "Create New Table" mode.
func (h *TableHandler) NewTableForm(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.Query("db")
	schema := c.Query("schema")

	ts := &models.TableStructure{
		Database:  dbName,
		Schema:    schema,
		TableName: "new_table",
		Engine:    "InnoDB",
		Collation: "utf8mb4_unicode_ci",
		Columns: []models.ColumnDef{
			{
				OrdinalPosition: 1,
				Name:            "id",
				DataType:        "INTEGER",
				Nullable:        false,
				IsPrimaryKey:    true,
				IsAutoIncrement: true,
			},
			{
				OrdinalPosition: 2,
				Name:            "name",
				DataType:        "VARCHAR",
				Length:          "255",
				Nullable:        false,
			},
			{
				OrdinalPosition: 3,
				Name:            "created_at",
				DataType:        "DATETIME",
				Nullable:        true,
				DefaultValue:    "CURRENT_TIMESTAMP",
			},
		},
	}

	c.HTML(http.StatusOK, "tab_table_structure.tmpl", gin.H{
		"Session":      sess.Config,
		"ActiveDB":     dbName,
		"ActiveSchema": schema,
		"Structure":    ts,
		"IsNewTable":   true,
	})
}

// CreateTable executes or previews CREATE TABLE from the Visual Table Designer.
func (h *TableHandler) CreateTable(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	var req models.CreateTableRequest

	if strings.Contains(c.GetHeader("Content-Type"), "application/json") {
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	} else {
		req = parseCreateTableForm(c)
	}

	stmts, err := h.gridSvc.CreateTable(c.Request.Context(), sess.Config.ID, req)
	if req.PreviewOnly {
		c.JSON(http.StatusOK, gin.H{
			"ddl":   strings.Join(stmts, "\n"),
			"error": errString(err),
		})
		return
	}

	if err != nil {
		c.HTML(http.StatusOK, "toast.tmpl", gin.H{
			"Type":    "error",
			"Title":   "Create Table Failed",
			"Message": err.Error(),
		})
		return
	}

	ts, _ := h.explorerSvc.GetTableStructure(c.Request.Context(), sess.Config.ID, req.Database, req.Schema, req.TableName)
	c.Header("HX-Trigger", "refreshSidebarTree, sqlLogUpdated")
	c.HTML(http.StatusOK, "tab_table_structure.tmpl", gin.H{
		"Session":      sess.Config,
		"ActiveDB":     req.Database,
		"ActiveSchema": req.Schema,
		"Structure":    ts,
		"IsNewTable":   false,
		"FlashMessage": "Table '" + req.TableName + "' created successfully.",
	})
}

// AlterTable executes or previews ALTER TABLE from the Visual Table Designer.
func (h *TableHandler) AlterTable(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	schema := c.PostForm("schema")
	table := c.PostForm("table_name")
	action := c.PostForm("alter_action")

	req := models.AlterTableRequest{
		Database:    dbName,
		Schema:      schema,
		TableName:   table,
		PreviewOnly: c.PostForm("preview_only") == "true",
	}

	switch action {
	case "add_column":
		req.AddColumns = []models.ColumnDef{{
			Name:         strings.TrimSpace(c.PostForm("col_name")),
			DataType:     strings.TrimSpace(c.PostForm("col_type")),
			Length:       strings.TrimSpace(c.PostForm("col_length")),
			Nullable:     c.PostForm("col_nullable") == "on" || c.PostForm("col_nullable") == "true",
			DefaultValue: strings.TrimSpace(c.PostForm("col_default")),
		}}
	case "drop_column":
		req.DropColumns = []string{strings.TrimSpace(c.PostForm("col_name"))}
	case "rename_column":
		req.ModColumns = []models.ColumnDef{{
			OldName:  strings.TrimSpace(c.PostForm("old_col_name")),
			Name:     strings.TrimSpace(c.PostForm("col_name")),
			DataType: strings.TrimSpace(c.PostForm("col_type")),
		}}
	case "add_index":
		colsRaw := strings.Split(c.PostForm("idx_columns"), ",")
		var cols []string
		for _, item := range colsRaw {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				cols = append(cols, trimmed)
			}
		}
		req.AddIndexes = []models.IndexDef{{
			Name:     strings.TrimSpace(c.PostForm("idx_name")),
			Columns:  cols,
			IsUnique: c.PostForm("idx_unique") == "on" || c.PostForm("idx_unique") == "true",
		}}
	case "drop_index":
		req.DropIndexes = []string{strings.TrimSpace(c.PostForm("idx_name"))}
	case "rename_table":
		req.NewTableName = strings.TrimSpace(c.PostForm("new_table_name"))
	}

	stmts, err := h.gridSvc.AlterTable(c.Request.Context(), sess.Config.ID, req)
	targetTable := table
	if req.NewTableName != "" && err == nil {
		targetTable = req.NewTableName
	}

	ts, _ := h.explorerSvc.GetTableStructure(c.Request.Context(), sess.Config.ID, dbName, schema, targetTable)
	data := gin.H{
		"Session":      sess.Config,
		"ActiveDB":     dbName,
		"ActiveSchema": schema,
		"Structure":    ts,
		"IsNewTable":   false,
	}
	if err != nil {
		data["FlashError"] = err.Error()
	} else {
		data["FlashMessage"] = "Executed: " + strings.Join(stmts, " ")
		c.Header("HX-Trigger", "refreshSidebarTree, sqlLogUpdated")
	}
	c.HTML(http.StatusOK, "tab_table_structure.tmpl", data)
}

// DropTable drops a relational table and returns the updated Database Summary tab.
func (h *TableHandler) DropTable(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("db")
	schema := c.PostForm("schema")
	table := c.PostForm("table")

	err := h.gridSvc.DropTable(c.Request.Context(), sess.Config.ID, dbName, schema, table)
	bundle, _ := h.explorerSvc.GetDatabaseBundle(c.Request.Context(), sess.Config.ID, dbName, schema)

	data := gin.H{
		"Session":      sess.Config,
		"ActiveDB":     dbName,
		"ActiveSchema": schema,
		"DBBundle":     bundle,
	}
	if err != nil {
		data["FlashError"] = err.Error()
	} else {
		data["FlashMessage"] = "Table '" + table + "' dropped."
		c.Header("HX-Trigger", "refreshSidebarTree, sqlLogUpdated")
	}
	c.HTML(http.StatusOK, "tab_database.tmpl", data)
}

// TruncateTable empties a relational table and returns the updated Database Summary tab.
func (h *TableHandler) TruncateTable(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("db")
	schema := c.PostForm("schema")
	table := c.PostForm("table")

	err := h.gridSvc.TruncateTable(c.Request.Context(), sess.Config.ID, dbName, schema, table)
	bundle, _ := h.explorerSvc.GetDatabaseBundle(c.Request.Context(), sess.Config.ID, dbName, schema)

	data := gin.H{
		"Session":      sess.Config,
		"ActiveDB":     dbName,
		"ActiveSchema": schema,
		"DBBundle":     bundle,
	}
	if err != nil {
		data["FlashError"] = err.Error()
	} else {
		data["FlashMessage"] = "Table '" + table + "' truncated."
	}
	c.HTML(http.StatusOK, "tab_database.tmpl", data)
}

func parseCreateTableForm(c *gin.Context) models.CreateTableRequest {
	req := models.CreateTableRequest{
		Database:    strings.TrimSpace(c.PostForm("database")),
		Schema:      strings.TrimSpace(c.PostForm("schema")),
		TableName:   strings.TrimSpace(c.PostForm("table_name")),
		Engine:      strings.TrimSpace(c.PostForm("engine")),
		Collation:   strings.TrimSpace(c.PostForm("collation")),
		Comment:     strings.TrimSpace(c.PostForm("comment")),
		PreviewOnly: c.PostForm("preview_only") == "true",
	}

	colNames := c.PostFormArray("col_name[]")
	colTypes := c.PostFormArray("col_type[]")
	colLengths := c.PostFormArray("col_length[]")
	colDefaults := c.PostFormArray("col_default[]")
	colNulls := c.PostFormArray("col_nullable[]")
	colPKs := c.PostFormArray("col_pk[]")
	colAutoIncs := c.PostFormArray("col_autoinc[]")

	for i, name := range colNames {
		if strings.TrimSpace(name) == "" {
			continue
		}
		col := models.ColumnDef{
			OrdinalPosition: i + 1,
			Name:            strings.TrimSpace(name),
		}
		if i < len(colTypes) {
			col.DataType = strings.TrimSpace(colTypes[i])
		}
		if i < len(colLengths) {
			col.Length = strings.TrimSpace(colLengths[i])
		}
		if i < len(colDefaults) {
			col.DefaultValue = strings.TrimSpace(colDefaults[i])
		}
		if i < len(colNulls) {
			col.Nullable = colNulls[i] == "true" || colNulls[i] == "1" || colNulls[i] == "on"
		}
		if i < len(colPKs) {
			col.IsPrimaryKey = colPKs[i] == "true" || colPKs[i] == "1" || colPKs[i] == "on"
		}
		if i < len(colAutoIncs) {
			col.IsAutoIncrement = colAutoIncs[i] == "true" || colAutoIncs[i] == "1" || colAutoIncs[i] == "on"
		}
		req.Columns = append(req.Columns, col)
	}
	return req
}

func errString(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}
