package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"database-manager/internal/middleware"
	"database-manager/internal/models"
	"database-manager/internal/services"

	"github.com/gin-gonic/gin"
)

// DataGridHandler handles the relational Data Grid tab and inline CRUD operations.
type DataGridHandler struct {
	gridSvc         *services.DataGridService
	defaultPageSize int
}

// NewDataGridHandler creates a new DataGridHandler.
func NewDataGridHandler(gridSvc *services.DataGridService, defaultPageSize int) *DataGridHandler {
	if defaultPageSize <= 0 {
		defaultPageSize = 100
	}
	return &DataGridHandler{
		gridSvc:         gridSvc,
		defaultPageSize: defaultPageSize,
	}
}

// View renders the Data Grid tab with pagination, sorting, and quick WHERE filtering.
func (h *DataGridHandler) View(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	params := h.parseParams(c)

	res, err := h.gridSvc.FetchTableData(c.Request.Context(), sess.Config.ID, params)
	if err != nil {
		// Return grid with error banner so the user can fix a typo in their WHERE filter
		c.HTML(http.StatusOK, "tab_data_grid.tmpl", gin.H{
			"Session":      sess.Config,
			"ActiveDB":     params.Database,
			"ActiveSchema": params.Schema,
			"Table":        params.Table,
			"Grid": &models.DataGridResult{
				Database:    params.Database,
				Schema:      params.Schema,
				Table:       params.Table,
				Page:        params.Page,
				PageSize:    params.PageSize,
				WhereFilter: params.WhereFilter,
				SortColumn:  params.SortColumn,
				SortDir:     params.SortDir,
			},
			"FlashError": err.Error(),
		})
		return
	}

	c.HTML(http.StatusOK, "tab_data_grid.tmpl", gin.H{
		"Session":      sess.Config,
		"ActiveDB":     res.Database,
		"ActiveSchema": res.Schema,
		"Table":        res.Table,
		"Grid":         res,
	})
}

// InsertRow inserts a new row from the Data Grid inline "New Row" form.
func (h *DataGridHandler) InsertRow(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	schema := c.PostForm("schema")
	table := c.PostForm("table")

	values := make(map[string]string)
	nullCols := make(map[string]bool)

	_ = c.Request.ParseForm()
	for k, v := range c.Request.PostForm {
		if strings.HasPrefix(k, "col_") && len(v) > 0 {
			colName := strings.TrimPrefix(k, "col_")
			values[colName] = v[0]
		} else if strings.HasPrefix(k, "null_") && len(v) > 0 {
			colName := strings.TrimPrefix(k, "null_")
			if v[0] == "on" || v[0] == "true" || v[0] == "1" {
				nullCols[colName] = true
			}
		}
	}

	executedSQL, err := h.gridSvc.InsertRow(c.Request.Context(), sess.Config.ID, models.RowMutation{
		Database:    dbName,
		Schema:      schema,
		Table:       table,
		Values:      values,
		NullColumns: nullCols,
	})

	params := models.DataFetchParams{
		Database: dbName,
		Schema:   schema,
		Table:    table,
		Page:     1,
		PageSize: h.defaultPageSize,
	}
	res, _ := h.gridSvc.FetchTableData(c.Request.Context(), sess.Config.ID, params)

	data := gin.H{
		"Session":      sess.Config,
		"ActiveDB":     dbName,
		"ActiveSchema": schema,
		"Table":        table,
		"Grid":         res,
	}
	if err != nil {
		data["FlashError"] = err.Error()
	} else {
		data["FlashMessage"] = "Row inserted: " + executedSQL
	}
	c.HTML(http.StatusOK, "tab_data_grid.tmpl", data)
}

// UpdateCell updates a single cell or multiple columns of a row inline.
func (h *DataGridHandler) UpdateCell(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	schema := c.PostForm("schema")
	table := c.PostForm("table")
	pkJSON := c.PostForm("pk_json")
	colName := c.PostForm("column")
	newVal := c.PostForm("value")
	isNull := c.PostForm("is_null") == "true" || c.PostForm("is_null") == "on"

	var pkMap map[string]string
	if err := json.Unmarshal([]byte(pkJSON), &pkMap); err != nil || len(pkMap) == 0 {
		c.HTML(http.StatusOK, "toast.tmpl", gin.H{
			"Type":    "error",
			"Title":   "Cannot Update Row",
			"Message": "Table requires a Primary Key to perform safe inline updates.",
		})
		return
	}

	mutation := models.RowMutation{
		Database:    dbName,
		Schema:      schema,
		Table:       table,
		PrimaryKey:  pkMap,
		Values:      map[string]string{colName: newVal},
		NullColumns: map[string]bool{colName: isNull},
	}

	executedSQL, err := h.gridSvc.UpdateRow(c.Request.Context(), sess.Config.ID, mutation)
	if err != nil {
		c.HTML(http.StatusOK, "toast.tmpl", gin.H{
			"Type":    "error",
			"Title":   "Inline Update Failed",
			"Message": err.Error(),
		})
		return
	}

	c.HTML(http.StatusOK, "toast.tmpl", gin.H{
		"Type":    "success",
		"Title":   "Cell Updated",
		"Message": executedSQL,
	})
}

// DeleteRows deletes one or more selected rows by their Primary Key values.
func (h *DataGridHandler) DeleteRows(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	schema := c.PostForm("schema")
	table := c.PostForm("table")
	pksJSON := c.PostForm("pks_json")

	var pkRows []map[string]string
	if err := json.Unmarshal([]byte(pksJSON), &pkRows); err != nil {
		// Also support single pk_json
		var single map[string]string
		if err2 := json.Unmarshal([]byte(pksJSON), &single); err2 == nil && len(single) > 0 {
			pkRows = append(pkRows, single)
		}
	}

	deletedCount, _, err := h.gridSvc.DeleteRows(c.Request.Context(), sess.Config.ID, dbName, schema, table, pkRows)
	params := h.parseParams(c)
	params.Database = dbName
	params.Schema = schema
	params.Table = table
	res, _ := h.gridSvc.FetchTableData(c.Request.Context(), sess.Config.ID, params)

	data := gin.H{
		"Session":      sess.Config,
		"ActiveDB":     dbName,
		"ActiveSchema": schema,
		"Table":        table,
		"Grid":         res,
	}
	if err != nil {
		data["FlashError"] = err.Error()
	} else {
		data["FlashMessage"] = strconv.FormatInt(deletedCount, 10) + " row(s) deleted."
	}
	c.HTML(http.StatusOK, "tab_data_grid.tmpl", data)
}

// CellEditorModal renders the popup TEXT/JSON/BLOB cell editor modal.
func (h *DataGridHandler) CellEditorModal(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	RenderHTML(c, http.StatusOK, "modal_cell_editor.tmpl", gin.H{
		"Session":  sess.Config,
		"Database": c.Query("db"),
		"Schema":   c.Query("schema"),
		"Table":    c.Query("table"),
		"Column":   c.Query("column"),
		"PKJSON":   c.Query("pk_json"),
		"Value":    c.Query("value"),
		"IsNull":   c.Query("is_null") == "true",
	})
}

func (h *DataGridHandler) parseParams(c *gin.Context) models.DataFetchParams {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", strconv.Itoa(h.defaultPageSize)))
	if pageSize < 1 {
		pageSize = h.defaultPageSize
	}
	return models.DataFetchParams{
		Database:    c.Query("db"),
		Schema:      c.Query("schema"),
		Table:       c.Query("table"),
		Page:        page,
		PageSize:    pageSize,
		SortColumn:  c.Query("sort"),
		SortDir:     c.DefaultQuery("dir", "ASC"),
		WhereFilter: c.Query("where"),
	}
}
