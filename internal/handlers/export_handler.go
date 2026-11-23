package handlers

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"database-manager/internal/middleware"
	"database-manager/internal/services"

	"github.com/gin-gonic/gin"
)

// ExportHandler handles Export/Import Wizard modals, streaming file downloads, and batch file imports.
type ExportHandler struct {
	exportSvc   *services.ExportService
	explorerSvc *services.ExplorerService
}

// NewExportHandler creates a new ExportHandler.
func NewExportHandler(exportSvc *services.ExportService, explorerSvc *services.ExplorerService) *ExportHandler {
	return &ExportHandler{
		exportSvc:   exportSvc,
		explorerSvc: explorerSvc,
	}
}

// Modal renders the Export / Import Wizard modal (`modal_export.tmpl`).
func (h *ExportHandler) Modal(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.Query("db")
	if dbName == "" {
		dbName = sess.Config.DatabaseName
	}
	schema := c.Query("schema")
	table := c.Query("table")
	where := c.Query("where")

	bundle, _ := h.explorerSvc.GetDatabaseBundle(c.Request.Context(), sess.Config.ID, dbName, schema)

	RenderHTML(c, http.StatusOK, "modal_export.tmpl", gin.H{
		"Session":      sess.Config,
		"ActiveDB":     dbName,
		"ActiveSchema": schema,
		"Table":        table,
		"WhereFilter":  where,
		"DBBundle":     bundle,
	})
}

// Download streams an export file (SQL Dump, CSV, JSON, or Markdown) to the browser.
func (h *ExportHandler) Download(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	maxRows, _ := strconv.Atoi(c.DefaultQuery("max_rows", "10000"))

	params := services.ExportParams{
		Database:    c.Query("db"),
		Schema:      c.Query("schema"),
		Table:       c.Query("table"),
		Format:      c.DefaultQuery("format", "sql"),
		IncludeDDL:  c.Query("include_ddl") == "on" || c.Query("include_ddl") == "true" || c.Query("include_ddl") == "1",
		IncludeData: c.Query("include_data") != "false",
		WhereFilter: c.Query("where"),
		MaxRows:     maxRows,
	}

	ext := "sql"
	contentType := "application/sql; charset=utf-8"
	switch strings.ToLower(params.Format) {
	case "csv":
		ext = "csv"
		contentType = "text/csv; charset=utf-8"
	case "json":
		ext = "json"
		contentType = "application/json; charset=utf-8"
	case "markdown", "md":
		ext = "md"
		contentType = "text/markdown; charset=utf-8"
	}

	safeName := strings.ReplaceAll(params.Table, " ", "_")
	if safeName == "" {
		safeName = "export"
	}
	filename := fmt.Sprintf("%s_%s.%s", safeName, time.Now().Format("20060102_150405"), ext)

	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Header("Content-Type", contentType)

	if err := h.exportSvc.StreamExport(c.Request.Context(), sess.Config.ID, params, c.Writer); err != nil {
		_, _ = fmt.Fprintf(c.Writer, "\n-- Export Error: %v\n", err)
	}
}

// Import handles uploaded .sql, .csv, or .json files or pasted import payloads.
func (h *ExportHandler) Import(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	schema := c.PostForm("schema")
	table := c.PostForm("table")
	format := strings.ToLower(strings.TrimSpace(c.PostForm("format")))

	var reader *strings.Reader
	fileHeader, err := c.FormFile("import_file")
	if err == nil && fileHeader != nil {
		f, openErr := fileHeader.Open()
		if openErr != nil {
			c.HTML(http.StatusOK, "toast.tmpl", gin.H{"Type": "error", "Title": "Import Failed", "Message": openErr.Error()})
			return
		}
		defer f.Close()
		if format == "" {
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(fileHeader.Filename)), ".")
			format = ext
		}
		count, impErr := h.exportSvc.ImportData(c.Request.Context(), sess.Config.ID, dbName, schema, table, format, f)
		if impErr != nil {
			c.HTML(http.StatusOK, "toast.tmpl", gin.H{"Type": "error", "Title": "Import Error", "Message": impErr.Error()})
			return
		}
		c.Header("HX-Trigger", "refreshSidebarTree, sqlLogUpdated")
		c.HTML(http.StatusOK, "toast.tmpl", gin.H{
			"Type":    "success",
			"Title":   "Import Completed",
			"Message": fmt.Sprintf("Successfully imported %d item(s) from %s.", count, fileHeader.Filename),
		})
		return
	}

	rawPayload := c.PostForm("raw_payload")
	if strings.TrimSpace(rawPayload) == "" {
		c.HTML(http.StatusOK, "toast.tmpl", gin.H{"Type": "error", "Title": "Import Failed", "Message": "Please upload a file or paste content to import."})
		return
	}
	reader = strings.NewReader(rawPayload)
	count, impErr := h.exportSvc.ImportData(c.Request.Context(), sess.Config.ID, dbName, schema, table, format, reader)
	if impErr != nil {
		c.HTML(http.StatusOK, "toast.tmpl", gin.H{"Type": "error", "Title": "Import Error", "Message": impErr.Error()})
		return
	}

	c.Header("HX-Trigger", "refreshSidebarTree, sqlLogUpdated")
	c.HTML(http.StatusOK, "toast.tmpl", gin.H{
		"Type":    "success",
		"Title":   "Import Completed",
		"Message": fmt.Sprintf("Successfully imported %d item(s).", count),
	})
}
