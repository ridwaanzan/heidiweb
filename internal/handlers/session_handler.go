package handlers

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"database-manager/internal/middleware"
	"database-manager/internal/models"
	"database-manager/internal/services"

	"github.com/gin-gonic/gin"
)

// SessionHandler handles all Session Manager HTTP and HTMX endpoints.
type SessionHandler struct {
	connSvc *services.ConnectionService
	pool    *services.PoolManager
}

// NewSessionHandler creates a new SessionHandler.
func NewSessionHandler(connSvc *services.ConnectionService, pool *services.PoolManager) *SessionHandler {
	return &SessionHandler{
		connSvc: connSvc,
		pool:    pool,
	}
}

// Index renders the HeidiSQL-style Session Manager landing page.
func (h *SessionHandler) Index(c *gin.Context) {
	groups, err := h.connSvc.ListGrouped(h.pool.ActiveIDs())
	if err != nil {
		c.String(http.StatusInternalServerError, "Failed to load sessions: %v", err)
		return
	}

	selectedID := c.Query("selected")
	var selectedConn models.ConnectionConfig
	found := false

	for _, g := range groups {
		for _, item := range g.Connections {
			if selectedID != "" && item.ID == selectedID {
				selectedConn = item
				found = true
				break
			}
		}
	}
	if !found && len(groups) > 0 && len(groups[0].Connections) > 0 {
		selectedConn = groups[0].Connections[0]
	} else if !found {
		selectedConn = models.ConnectionConfig{
			Name:              "New Connection",
			GroupName:         "Local Development",
			ColorTag:          "emerald",
			DBType:            models.DBPostgres,
			Host:              "127.0.0.1",
			Port:              5432,
			Username:          "postgres",
			DatabaseName:      "postgres",
			OracleConnectMode: "service",
		}
	}

	RenderHTML(c, http.StatusOK, "sessions.tmpl", gin.H{
		"Title":        "Session Manager — HeidiWeb Database Manager",
		"ActiveNav":    "sessions",
		"Groups":       groups,
		"SelectedConn": selectedConn,
		"Error":        c.Query("error"),
		"Message":      c.Query("msg"),
		"CurrentUser":  middleware.GetCurrentUser(c),
	})
}

// NewForm returns an empty connection configuration form partial.
func (h *SessionHandler) NewForm(c *gin.Context) {
	dbType := models.DatabaseType(c.DefaultQuery("type", "postgres"))
	conn := models.ConnectionConfig{
		Name:              "New " + dbType.Label() + " Session",
		GroupName:         "Local Development",
		ColorTag:          "emerald",
		DBType:            dbType,
		Host:              "127.0.0.1",
		Port:              dbType.DefaultPort(),
		OracleConnectMode: "service",
	}
	RenderHTML(c, http.StatusOK, "modal_connection.tmpl", gin.H{
		"SelectedConn": conn,
	})
}

// EditForm loads a saved connection configuration into the Session Manager form partial.
func (h *SessionHandler) EditForm(c *gin.Context) {
	id := c.Param("id")
	cfg, err := h.connSvc.GetByID(id)
	if err != nil {
		c.HTML(http.StatusNotFound, "toast.tmpl", gin.H{
			"Type":    "error",
			"Message": "Connection not found: " + err.Error(),
		})
		return
	}
	cfg.IsConnected = h.pool.ActiveIDs()[cfg.ID]
	RenderHTML(c, http.StatusOK, "modal_connection.tmpl", gin.H{
		"SelectedConn": *cfg,
	})
}

// Save creates or updates a connection configuration.
func (h *SessionHandler) Save(c *gin.Context) {
	cfg := parseConnectionForm(c)
	saved, err := h.connSvc.Save(cfg)
	if err != nil {
		if c.GetHeader("HX-Request") == "true" {
			c.HTML(http.StatusBadRequest, "toast.tmpl", gin.H{
				"Type":    "error",
				"Message": "Save failed: " + err.Error(),
			})
			return
		}
		c.Redirect(http.StatusFound, "/?error="+err.Error())
		return
	}

	// If user clicked "Save & Connect", connect immediately and redirect to Workspace
	if c.PostForm("action") == "save_and_connect" {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
		defer cancel()
		if _, err := h.pool.Connect(ctx, saved.ID); err != nil {
			if c.GetHeader("HX-Request") == "true" {
				c.HTML(http.StatusBadGateway, "toast.tmpl", gin.H{
					"Type":    "error",
					"Message": "Connection failed: " + err.Error(),
				})
				return
			}
			c.Redirect(http.StatusFound, "/?selected="+saved.ID+"&error="+err.Error())
			return
		}
		targetURL := "/workspace/" + saved.ID
		if c.GetHeader("HX-Request") == "true" {
			c.Header("HX-Redirect", targetURL)
			c.Status(http.StatusOK)
			return
		}
		c.Redirect(http.StatusFound, targetURL)
		return
	}

	targetURL := "/?selected=" + saved.ID + "&msg=Session+saved+successfully"
	if c.GetHeader("HX-Request") == "true" {
		c.Header("HX-Redirect", targetURL)
		c.Status(http.StatusOK)
		return
	}
	c.Redirect(http.StatusFound, targetURL)
}

// Test tests the connection parameters from the form without navigating away.
func (h *SessionHandler) Test(c *gin.Context) {
	cfg := parseConnectionForm(c)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()

	latency, info, err := h.connSvc.TestConnection(ctx, cfg)
	if err != nil {
		c.HTML(http.StatusOK, "toast.tmpl", gin.H{
			"Type":    "error",
			"Title":   "Connection Failed (" + strconv.FormatInt(latency, 10) + " ms)",
			"Message": err.Error(),
		})
		return
	}

	c.HTML(http.StatusOK, "toast.tmpl", gin.H{
		"Type":    "success",
		"Title":   "Connected in " + strconv.FormatInt(latency, 10) + " ms",
		"Message": info.Product + " — " + info.Version,
	})
}

// Connect opens a saved session and redirects to the Workspace.
func (h *SessionHandler) Connect(c *gin.Context) {
	id := c.Param("id")
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()

	if _, err := h.pool.Connect(ctx, id); err != nil {
		if c.GetHeader("HX-Request") == "true" {
			c.HTML(http.StatusOK, "toast.tmpl", gin.H{
				"Type":    "error",
				"Title":   "Cannot Connect",
				"Message": err.Error(),
			})
			return
		}
		c.Redirect(http.StatusFound, "/?selected="+id+"&error="+err.Error())
		return
	}

	targetURL := "/workspace/" + id
	if c.GetHeader("HX-Request") == "true" {
		c.Header("HX-Redirect", targetURL)
		c.Status(http.StatusOK)
		return
	}
	c.Redirect(http.StatusFound, targetURL)
}

// Disconnect closes an active session and returns to Session Manager.
func (h *SessionHandler) Disconnect(c *gin.Context) {
	id := c.Param("id")
	_ = h.pool.Disconnect(id)
	if c.GetHeader("HX-Request") == "true" {
		c.Header("HX-Redirect", "/?selected="+id)
		c.Status(http.StatusOK)
		return
	}
	c.Redirect(http.StatusFound, "/?selected="+id)
}

// Delete removes a saved connection session.
func (h *SessionHandler) Delete(c *gin.Context) {
	id := c.Param("id")
	_ = h.pool.Disconnect(id)
	_ = h.connSvc.Delete(id)
	if c.GetHeader("HX-Request") == "true" {
		c.Header("HX-Redirect", "/")
		c.Status(http.StatusOK)
		return
	}
	c.Redirect(http.StatusFound, "/")
}

func parseConnectionForm(c *gin.Context) models.ConnectionConfig {
	port, _ := strconv.Atoi(c.PostForm("port"))
	sshPort, _ := strconv.Atoi(c.PostForm("ssh_port"))
	if sshPort <= 0 {
		sshPort = 22
	}

	return models.ConnectionConfig{
		ID:                strings.TrimSpace(c.PostForm("id")),
		Name:              strings.TrimSpace(c.PostForm("name")),
		GroupName:         strings.TrimSpace(c.PostForm("group_name")),
		ColorTag:          strings.TrimSpace(c.PostForm("color_tag")),
		DBType:            models.DatabaseType(strings.TrimSpace(c.PostForm("db_type"))),
		Host:              strings.TrimSpace(c.PostForm("host")),
		Port:              port,
		Username:          strings.TrimSpace(c.PostForm("username")),
		Password:          c.PostForm("password"),
		DatabaseName:      strings.TrimSpace(c.PostForm("database_name")),
		ServiceName:       strings.TrimSpace(c.PostForm("service_name")),
		OracleConnectMode: strings.TrimSpace(c.PostForm("oracle_connect_mode")),
		FilePath:          strings.TrimSpace(c.PostForm("file_path")),
		ConnectionURI:     strings.TrimSpace(c.PostForm("connection_uri")),
		IsReadOnly:        c.PostForm("is_read_only") == "on" || c.PostForm("is_read_only") == "true" || c.PostForm("is_read_only") == "1",
		SSLConfig: models.SSLConfig{
			Enabled:    c.PostForm("ssl_enabled") == "on" || c.PostForm("ssl_enabled") == "true",
			Mode:       strings.TrimSpace(c.PostForm("ssl_mode")),
			CACert:     c.PostForm("ssl_ca_cert"),
			ClientCert: c.PostForm("ssl_client_cert"),
			ClientKey:  c.PostForm("ssl_client_key"),
			SkipVerify: c.PostForm("ssl_skip_verify") == "on" || c.PostForm("ssl_skip_verify") == "true",
		},
		SSHConfig: models.SSHConfig{
			Enabled:    c.PostForm("ssh_enabled") == "on" || c.PostForm("ssh_enabled") == "true",
			Host:       strings.TrimSpace(c.PostForm("ssh_host")),
			Port:       sshPort,
			User:       strings.TrimSpace(c.PostForm("ssh_user")),
			AuthMethod: strings.TrimSpace(c.PostForm("ssh_auth_method")),
			Password:   c.PostForm("ssh_password"),
			PrivateKey: c.PostForm("ssh_private_key"),
			Passphrase: c.PostForm("ssh_passphrase"),
		},
	}
}
