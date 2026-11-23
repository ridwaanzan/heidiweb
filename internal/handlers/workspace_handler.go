package handlers

import (
	"net/http"

	"database-manager/internal/middleware"
	"database-manager/internal/services"

	"github.com/gin-gonic/gin"
)

// WorkspaceHandler handles the main 5-panel HeidiSQL workspace, sidebar tree, host tab, database summary tab, and SQL log.
type WorkspaceHandler struct {
	explorerSvc *services.ExplorerService
	connSvc     *services.ConnectionService
	pool        *services.PoolManager
}

// NewWorkspaceHandler creates a new WorkspaceHandler.
func NewWorkspaceHandler(explorerSvc *services.ExplorerService, connSvc *services.ConnectionService, pool *services.PoolManager) *WorkspaceHandler {
	return &WorkspaceHandler{
		explorerSvc: explorerSvc,
		connSvc:     connSvc,
		pool:        pool,
	}
}

// Dashboard renders the full 5-panel HeidiSQL Workspace page.
func (h *WorkspaceHandler) Dashboard(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	ctx := c.Request.Context()

	dbs, _ := h.explorerSvc.ListDatabases(ctx, sess.Config.ID)
	activeDB := c.Query("db")
	if activeDB == "" {
		activeDB = sess.Config.DatabaseName
	}
	if activeDB == "" && len(dbs) > 0 {
		activeDB = dbs[0].Name
	}
	activeSchema := c.Query("schema")

	var dbBundle *services.DatabaseObjectsBundle
	if activeDB != "" {
		dbBundle, _ = h.explorerSvc.GetDatabaseBundle(ctx, sess.Config.ID, activeDB, activeSchema)
		if dbBundle != nil && activeSchema == "" {
			activeSchema = dbBundle.Schema
		}
	}

	serverInfo, _ := h.explorerSvc.GetServerInfo(ctx, sess.Config.ID)
	allConns, _ := h.connSvc.ListAll(h.pool.ActiveIDs())

	RenderHTML(c, http.StatusOK, "dashboard.tmpl", gin.H{
		"Title":        sess.Config.Name + " — HeidiWeb Database Manager",
		"Session":      sess.Config,
		"AllSessions":  allConns,
		"Databases":    dbs,
		"ActiveDB":     activeDB,
		"ActiveSchema": activeSchema,
		"DBBundle":     dbBundle,
		"ServerInfo":   serverInfo,
		"Logs":         sess.GetLogs(),
		"CurrentUser":  middleware.GetCurrentUser(c),
	})
}

// SidebarTree renders the left database/table/collection explorer tree partial.
func (h *WorkspaceHandler) SidebarTree(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	ctx := c.Request.Context()

	dbs, err := h.explorerSvc.ListDatabases(ctx, sess.Config.ID)
	if err != nil {
		c.HTML(http.StatusOK, "toast.tmpl", gin.H{"Type": "error", "Message": err.Error()})
		return
	}

	activeDB := c.Query("db")
	if activeDB == "" && len(dbs) > 0 {
		activeDB = dbs[0].Name
	}
	activeSchema := c.Query("schema")

	var dbBundle *services.DatabaseObjectsBundle
	if activeDB != "" {
		dbBundle, _ = h.explorerSvc.GetDatabaseBundle(ctx, sess.Config.ID, activeDB, activeSchema)
		if dbBundle != nil && activeSchema == "" {
			activeSchema = dbBundle.Schema
		}
	}

	c.HTML(http.StatusOK, "sidebar_tree.tmpl", gin.H{
		"Session":      sess.Config,
		"Databases":    dbs,
		"ActiveDB":     activeDB,
		"ActiveSchema": activeSchema,
		"DBBundle":     dbBundle,
	})
}

// HostTab renders the Server Status, Variables, and Active Process List tab.
func (h *WorkspaceHandler) HostTab(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	info, err := h.explorerSvc.GetServerInfo(c.Request.Context(), sess.Config.ID)
	if err != nil {
		c.HTML(http.StatusOK, "toast.tmpl", gin.H{"Type": "error", "Message": err.Error()})
		return
	}
	c.HTML(http.StatusOK, "tab_host.tmpl", gin.H{
		"Session":    sess.Config,
		"ServerInfo": info,
	})
}

// KillProcess terminates a running query/process on the database server.
func (h *WorkspaceHandler) KillProcess(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	pid := c.PostForm("pid")
	err := h.explorerSvc.KillProcess(c.Request.Context(), sess.Config.ID, pid)
	info, _ := h.explorerSvc.GetServerInfo(c.Request.Context(), sess.Config.ID)

	data := gin.H{
		"Session":    sess.Config,
		"ServerInfo": info,
	}
	if err != nil {
		data["FlashError"] = err.Error()
	} else {
		data["FlashMessage"] = "Process " + pid + " terminated."
	}
	c.HTML(http.StatusOK, "tab_host.tmpl", data)
}

// DatabaseTab renders the Database / Schema Summary tab showing all tables/collections, views, routines, and triggers.
func (h *WorkspaceHandler) DatabaseTab(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	dbName := c.Query("db")
	if dbName == "" {
		dbName = sess.Config.DatabaseName
	}
	schema := c.Query("schema")

	bundle, err := h.explorerSvc.GetDatabaseBundle(c.Request.Context(), sess.Config.ID, dbName, schema)
	if err != nil {
		c.HTML(http.StatusOK, "toast.tmpl", gin.H{"Type": "error", "Message": err.Error()})
		return
	}

	c.HTML(http.StatusOK, "tab_database.tmpl", gin.H{
		"Session":      sess.Config,
		"ActiveDB":     dbName,
		"ActiveSchema": bundle.Schema,
		"DBBundle":     bundle,
	})
}

// Logs renders the bottom SQL / Command Log panel.
func (h *WorkspaceHandler) Logs(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	c.HTML(http.StatusOK, "bottom_sql_log.tmpl", gin.H{
		"Session": sess.Config,
		"Logs":    sess.GetLogs(),
	})
}

// ClearLogs clears the bottom SQL / Command Log panel.
func (h *WorkspaceHandler) ClearLogs(c *gin.Context) {
	sess := middleware.GetActiveSession(c)
	sess.ClearLogs()
	c.HTML(http.StatusOK, "bottom_sql_log.tmpl", gin.H{
		"Session": sess.Config,
		"Logs":    sess.GetLogs(),
	})
}
