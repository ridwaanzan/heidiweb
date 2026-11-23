package handlers

import (
	"net/http"
	"strconv"

	"database-manager/internal/middleware"
	"database-manager/internal/services"

	"github.com/gin-gonic/gin"
)

// QueryHandler handles the SQL / MongoDB Query Console, Explain Plan, Autocomplete schema, History, and Snippets.
type QueryHandler struct {
	querySvc    *services.QueryService
	explorerSvc *services.ExplorerService
}

// NewQueryHandler creates a new QueryHandler.
func NewQueryHandler(querySvc *services.QueryService, explorerSvc *services.ExplorerService) *QueryHandler {
	return &QueryHandler{
		querySvc:    querySvc,
		explorerSvc: explorerSvc,
	}
}

// Console renders the Query Console tab (`tab_query_console.tmpl`).
func (h *QueryHandler) Console(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.Query("db")
	if dbName == "" {
		dbName = sess.Config.DatabaseName
	}
	schema := c.Query("schema")
	initialQuery := c.Query("q")

	history, _ := h.querySvc.ListHistory(sess.Config.ID, 35)
	snippets, _ := h.querySvc.ListSnippets(sess.Config.DBType)
	autoSchema, _ := h.explorerSvc.GetAutocompleteSchema(c.Request.Context(), sess.Config.ID, dbName, schema)

	c.HTML(http.StatusOK, "tab_query_console.tmpl", gin.H{
		"Session":            sess.Config,
		"ActiveDB":           dbName,
		"ActiveSchema":       schema,
		"QueryText":          initialQuery,
		"History":            history,
		"Snippets":           snippets,
		"AutocompleteSchema": autoSchema,
	})
}

// Execute runs the submitted SQL script or MongoDB command and renders the Query Console with results.
func (h *QueryHandler) Execute(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.PostForm("database")
	schema := c.PostForm("schema")
	query := c.PostForm("query")
	action := c.PostForm("action")

	var execRes any
	var err error
	if action == "explain" {
		execRes, err = h.querySvc.Explain(c.Request.Context(), sess.Config.ID, dbName, query)
	} else {
		execRes, err = h.querySvc.Execute(c.Request.Context(), sess.Config.ID, dbName, query)
	}

	history, _ := h.querySvc.ListHistory(sess.Config.ID, 35)
	snippets, _ := h.querySvc.ListSnippets(sess.Config.DBType)
	autoSchema, _ := h.explorerSvc.GetAutocompleteSchema(c.Request.Context(), sess.Config.ID, dbName, schema)

	data := gin.H{
		"Session":            sess.Config,
		"ActiveDB":           dbName,
		"ActiveSchema":       schema,
		"QueryText":          query,
		"ExecResult":         execRes,
		"History":            history,
		"Snippets":           snippets,
		"AutocompleteSchema": autoSchema,
		"IsExplain":          action == "explain",
	}
	if err != nil {
		data["FlashError"] = err.Error()
	}
	c.HTML(http.StatusOK, "tab_query_console.tmpl", data)
}

// Autocomplete returns JSON table->column dictionary for the CodeMirror SQL editor.
func (h *QueryHandler) Autocomplete(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.Query("db")
	schema := c.Query("schema")
	dict, err := h.explorerSvc.GetAutocompleteSchema(c.Request.Context(), sess.Config.ID, dbName, schema)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"tables": map[string][]string{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"tables": dict})
}

// SaveSnippet saves a query snippet/bookmark to app.db.
func (h *QueryHandler) SaveSnippet(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	title := c.PostForm("title")
	query := c.PostForm("query")
	dbName := c.PostForm("database")
	schema := c.PostForm("schema")

	_, err := h.querySvc.SaveSnippet(title, sess.Config.DBType, query)
	history, _ := h.querySvc.ListHistory(sess.Config.ID, 35)
	snippets, _ := h.querySvc.ListSnippets(sess.Config.DBType)
	autoSchema, _ := h.explorerSvc.GetAutocompleteSchema(c.Request.Context(), sess.Config.ID, dbName, schema)

	data := gin.H{
		"Session":            sess.Config,
		"ActiveDB":           dbName,
		"ActiveSchema":       schema,
		"QueryText":          query,
		"History":            history,
		"Snippets":           snippets,
		"AutocompleteSchema": autoSchema,
	}
	if err != nil {
		data["FlashError"] = err.Error()
	} else {
		data["FlashMessage"] = "Snippet '" + title + "' saved."
	}
	c.HTML(http.StatusOK, "tab_query_console.tmpl", data)
}

// DeleteSnippet deletes a saved snippet by ID.
func (h *QueryHandler) DeleteSnippet(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	id, _ := strconv.ParseInt(c.Param("snippetID"), 10, 64)
	_ = h.querySvc.DeleteSnippet(id)

	history, _ := h.querySvc.ListHistory(sess.Config.ID, 35)
	snippets, _ := h.querySvc.ListSnippets(sess.Config.DBType)

	c.HTML(http.StatusOK, "tab_query_console.tmpl", gin.H{
		"Session":      sess.Config,
		"ActiveDB":     sess.Config.DatabaseName,
		"History":      history,
		"Snippets":     snippets,
		"FlashMessage": "Snippet deleted.",
	})
}
