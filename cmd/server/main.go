package main

import (
	"context"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"database-manager/internal/config"
	"database-manager/internal/crypto"
	"database-manager/internal/database"
	"database-manager/internal/handlers"
	"database-manager/internal/i18n"
	"database-manager/internal/middleware"
	"database-manager/internal/services"
	"database-manager/web"

	"github.com/gin-gonic/gin"
)

func main() {
	cfg := config.Load()
	gin.SetMode(cfg.EnvMode)

	appDB, err := database.OpenAppDB(cfg.AppDBPath, cfg.DemoDBPath)
	if err != nil {
		log.Fatalf("Failed to initialize internal database: %v", err)
	}
	defer appDB.Close()

	vault := crypto.NewVault(cfg.DerivedAESKey())
	connSvc := services.NewConnectionService(appDB, vault)
	poolMgr := services.NewPoolManager(connSvc, cfg.IdleTimeout)
	defer poolMgr.CloseAll()

	explorerSvc := services.NewExplorerService(poolMgr)
	gridSvc := services.NewDataGridService(poolMgr)
	querySvc := services.NewQueryService(appDB, poolMgr, cfg.MaxQueryRows, cfg.QueryTimeout)
	exportSvc := services.NewExportService(poolMgr)
	authSvc := services.NewAuthService(appDB)
	rbacSvc := services.NewRBACService(appDB)

	router, err := setupRouter(cfg, connSvc, poolMgr, explorerSvc, gridSvc, querySvc, exportSvc, authSvc, rbacSvc)
	if err != nil {
		log.Fatalf("Failed to setup Gin router: %v", err)
	}

	addr := fmt.Sprintf("%s:%s", cfg.Host, cfg.Port)
	srv := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("HeidiWeb Database Manager listening on http://%s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down HeidiWeb Database Manager...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func setupRouter(
	cfg *config.Config,
	connSvc *services.ConnectionService,
	poolMgr *services.PoolManager,
	explorerSvc *services.ExplorerService,
	gridSvc *services.DataGridService,
	querySvc *services.QueryService,
	exportSvc *services.ExportService,
	authSvc *services.AuthService,
	rbacSvc *services.RBACService,
) (*gin.Engine, error) {
	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(i18n.Middleware())
	router.Use(middleware.AuthMiddleware(authSvc))

	tmpl, err := handlers.LoadTemplates(web.Assets)
	if err != nil {
		return nil, err
	}
	router.SetHTMLTemplate(tmpl)

	staticSubFS, err := fs.Sub(web.Assets, "static")
	if err != nil {
		return nil, err
	}
	router.StaticFS("/static", http.FS(staticSubFS))

	// Language Switcher Route
	router.GET("/set-lang", i18n.SetLanguageHandler)
	router.POST("/set-lang", i18n.SetLanguageHandler)

	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "ok",
			"drivers": []string{"postgres", "mysql", "mariadb", "oracle", "sqlite", "mongodb"},
		})
	})

	sessionHandler := handlers.NewSessionHandler(connSvc, poolMgr)
	authHandler := handlers.NewAuthHandler(authSvc, rbacSvc)
	adminHandler := handlers.NewAdminHandler(rbacSvc, connSvc)
	workspaceHandler := handlers.NewWorkspaceHandler(explorerSvc, connSvc, poolMgr)
	tableHandler := handlers.NewTableHandler(explorerSvc, gridSvc)
	gridHandler := handlers.NewDataGridHandler(gridSvc, cfg.DefaultPageSize)
	mongoHandler := handlers.NewMongoHandler(gridSvc, explorerSvc)
	queryHandler := handlers.NewQueryHandler(querySvc, explorerSvc)
	exportHandler := handlers.NewExportHandler(exportSvc, explorerSvc)

	// Authentication Routes
	router.GET("/login", authHandler.LoginPage)
	router.POST("/login", authHandler.Login)
	router.POST("/logout", authHandler.Logout)
	router.GET("/logout", authHandler.Logout)

	// Session Manager Routes
	router.GET("/", sessionHandler.Index)
	router.GET("/sessions/new", sessionHandler.NewForm)
	router.GET("/sessions/:id/form", sessionHandler.EditForm)
	router.POST("/sessions/save", sessionHandler.Save)
	router.POST("/sessions/test", sessionHandler.Test)
	router.POST("/sessions/:id/connect", sessionHandler.Connect)
	router.POST("/sessions/:id/disconnect", sessionHandler.Disconnect)
	router.DELETE("/sessions/:id", sessionHandler.Delete)

	// Admin / User Manager & RBAC Routes (Protected by RequireAdmin)
	admin := router.Group("/admin")
	admin.Use(middleware.RequireAdmin(rbacSvc, "system:manage_users", "system:manage_roles"))
	{
		admin.GET("", adminHandler.Index)
		admin.GET("/users", adminHandler.UsersPage)
		admin.POST("/users/create", adminHandler.CreateUser)
		admin.POST("/users/:id/status", adminHandler.UpdateUserStatus)
		admin.POST("/users/:id/roles", adminHandler.UpdateUserRoles)
		admin.POST("/users/:id/reset-password", adminHandler.ResetUserPassword)
		admin.POST("/users/:id/delete", adminHandler.DeleteUser)

		admin.GET("/roles", adminHandler.RolesPage)
		admin.POST("/roles/create", adminHandler.CreateRole)
		admin.POST("/roles/:id/permissions", adminHandler.UpdateRolePermissions)
		admin.POST("/roles/:id/delete", adminHandler.DeleteRole)

		admin.GET("/access-rights", adminHandler.AccessRightsPage)
		admin.POST("/access-rights/save", adminHandler.SaveAccessRight)
		admin.POST("/access-rights/:id/delete", adminHandler.DeleteAccessRight)

		admin.GET("/audit-logs", adminHandler.AuditLogsPage)
	}

	// Active Workspace Routes
	ws := router.Group("/workspace/:connID")
	ws.Use(middleware.RequireDBSession(poolMgr))
	ws.Use(middleware.QueryLoggerTrigger())
	{
		ws.GET("", workspaceHandler.Dashboard)
		ws.GET("/tree", workspaceHandler.SidebarTree)
		ws.GET("/host", workspaceHandler.HostTab)
		ws.POST("/host/kill", workspaceHandler.KillProcess)
		ws.GET("/database", workspaceHandler.DatabaseTab)
		ws.GET("/logs", workspaceHandler.Logs)
		ws.POST("/logs/clear", workspaceHandler.ClearLogs)

		// Relational Table Structure & Visual Designer
		ws.GET("/table/structure", tableHandler.Structure)
		ws.GET("/table/new", tableHandler.NewTableForm)
		ws.POST("/table/create", tableHandler.CreateTable)
		ws.POST("/table/alter", tableHandler.AlterTable)
		ws.POST("/table/drop", tableHandler.DropTable)
		ws.POST("/table/truncate", tableHandler.TruncateTable)

		// Relational Data Grid & Inline CRUD
		ws.GET("/table/data", gridHandler.View)
		ws.POST("/table/data/insert", gridHandler.InsertRow)
		ws.POST("/table/data/update", gridHandler.UpdateCell)
		ws.POST("/table/data/delete", gridHandler.DeleteRows)
		ws.GET("/table/data/cell-modal", gridHandler.CellEditorModal)

		// MongoDB Document Explorer, Schema Analyzer, Indexes & Aggregation
		ws.GET("/mongo/collection", mongoHandler.View)
		ws.POST("/mongo/collection/create", mongoHandler.CreateCollection)
		ws.POST("/mongo/collection/drop", mongoHandler.DropCollection)
		ws.POST("/mongo/document/insert", mongoHandler.InsertDocument)
		ws.POST("/mongo/document/update", mongoHandler.UpdateDocument)
		ws.POST("/mongo/document/delete", mongoHandler.DeleteDocument)
		ws.POST("/mongo/aggregate", mongoHandler.Aggregate)
		ws.POST("/mongo/index/create", mongoHandler.CreateIndex)
		ws.POST("/mongo/index/drop", mongoHandler.DropIndex)

		// Query Console, Explain Plan, Autocomplete & Snippets
		ws.GET("/query", queryHandler.Console)
		ws.POST("/query/execute", queryHandler.Execute)
		ws.GET("/query/autocomplete", queryHandler.Autocomplete)
		ws.POST("/query/snippets", queryHandler.SaveSnippet)
		ws.DELETE("/query/snippets/:snippetID", queryHandler.DeleteSnippet)

		// Export & Import Wizard
		ws.GET("/export/modal", exportHandler.Modal)
		ws.GET("/export/download", exportHandler.Download)
		ws.POST("/export/import", exportHandler.Import)
	}

	return router, nil
}
