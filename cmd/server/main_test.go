package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"database-manager/internal/config"
	"database-manager/internal/crypto"
	"database-manager/internal/database"
	"database-manager/internal/drivers"
	"database-manager/internal/drivers/mongodb"
	"database-manager/internal/models"
	"database-manager/internal/services"
)

func TestFullEndToEndPhases1To7(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		Host:            "127.0.0.1",
		Port:            "8080",
		EnvMode:         "test",
		AppDBPath:       filepath.Join(tmpDir, "app.db"),
		DemoDBPath:      filepath.Join(tmpDir, "demo_store.db"),
		EncryptionKey:   "unit-test-secret-passphrase-2026",
		DefaultPageSize: 50,
		MaxQueryRows:    500,
		IdleTimeout:     10 * time.Minute,
		QueryTimeout:    15 * time.Second,
	}

	// Phase 1: Test AES-256-GCM Vault
	vault := crypto.NewVault(cfg.DerivedAESKey())
	enc, err := vault.Encrypt("super-secret-db-pass")
	if err != nil {
		t.Fatalf("Vault.Encrypt failed: %v", err)
	}
	dec, err := vault.Decrypt(enc)
	if err != nil || dec != "super-secret-db-pass" {
		t.Fatalf("Vault.Decrypt mismatch: got %q, err %v", dec, err)
	}

	// Phase 1: Open internal AppDB & verify seeded Demo SQLite DB
	appDB, err := database.OpenAppDB(cfg.AppDBPath, cfg.DemoDBPath)
	if err != nil {
		t.Fatalf("OpenAppDB failed: %v", err)
	}
	defer appDB.Close()

	connSvc := services.NewConnectionService(appDB, vault)
	poolMgr := services.NewPoolManager(connSvc, cfg.IdleTimeout)
	defer poolMgr.CloseAll()

	// Verify all 5 database driver types are registered
	for _, dt := range []models.DatabaseType{
		models.DBPostgres,
		models.DBMySQL,
		models.DBMariaDB,
		models.DBOracle,
		models.DBSQLite,
		models.DBMongoDB,
	} {
		drv, err := drivers.NewDriver(dt)
		if err != nil || drv == nil {
			t.Fatalf("Driver %s failed to instantiate: %v", dt, err)
		}
	}

	// Phase 5: Verify MongoDB BSON helpers
	filt, err := mongodb.ParseBSONFilter(`{"status": "ACTIVE", "_id": "507f1f77bcf86cd799439011"}`)
	if err != nil || len(filt) != 2 {
		t.Fatalf("ParseBSONFilter failed: %v", err)
	}

	explorerSvc := services.NewExplorerService(poolMgr)
	gridSvc := services.NewDataGridService(poolMgr)
	querySvc := services.NewQueryService(appDB, poolMgr, cfg.MaxQueryRows, cfg.QueryTimeout)
	exportSvc := services.NewExportService(poolMgr)
	authSvc := services.NewAuthService(appDB)
	rbacSvc := services.NewRBACService(appDB)

	router, err := setupRouter(cfg, connSvc, poolMgr, explorerSvc, gridSvc, querySvc, exportSvc, authSvc, rbacSvc)
	if err != nil {
		t.Fatalf("setupRouter failed: %v", err)
	}

	adminUser, err := authSvc.Authenticate("admin", "admin12345")
	if err != nil {
		t.Fatalf("failed to authenticate admin: %v", err)
	}
	rawToken, _, err := authSvc.CreateSession(adminUser.ID, "127.0.0.1", "test-agent", 24*time.Hour)
	if err != nil {
		t.Fatalf("failed to create session: %v", err)
	}
	authCookie := &http.Cookie{Name: "dbm_session", Value: rawToken}

	// 1. Test Session Manager Index Page
	w := performRequest(router, "GET", "/", nil, authCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Demo E-Commerce Store (SQLite)") {
		t.Fatalf("GET / failed: status=%d", w.Code)
	}

	// 2. Test Workspace Dashboard on Demo SQLite Session
	w = performRequest(router, "GET", "/workspace/demo-sqlite-store", nil, authCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "products") {
		t.Fatalf("GET /workspace/demo-sqlite-store failed: status=%d", w.Code)
	}

	// 3. Test Host Tab
	w = performRequest(router, "GET", "/workspace/demo-sqlite-store/host", nil, authCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "SQLite") {
		t.Fatalf("GET /host failed: status=%d", w.Code)
	}

	// 4. Test Table Structure Inspector
	w = performRequest(router, "GET", "/workspace/demo-sqlite-store/table/structure?db=main&schema=main&table=products", nil, authCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "sku") {
		t.Fatalf("GET /table/structure failed: status=%d", w.Code)
	}

	// 5. Test Data Grid with WHERE Filter & Sorting
	w = performRequest(router, "GET", "/workspace/demo-sqlite-store/table/data?db=main&schema=main&table=products&where=price+%3E+200&sort=price&dir=DESC", nil, authCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "SRV-NVME-2TB") {
		t.Fatalf("GET /table/data failed: status=%d", w.Code)
	}

	// 6. Test Inline Cell Update
	updForm := url.Values{
		"database": {"main"},
		"schema":   {"main"},
		"table":    {"products"},
		"pk_json":  {`{"id":"1"}`},
		"column":   {"stock"},
		"value":    {"99"},
		"is_null":  {"false"},
	}
	w = performRequest(router, "POST", "/workspace/demo-sqlite-store/table/data/update", updForm, authCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Cell Updated") {
		t.Fatalf("POST /table/data/update failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 7. Test Visual Table Creator
	createForm := url.Values{
		"database":      {"main"},
		"schema":        {"main"},
		"table_name":    {"audit_events"},
		"col_name[]":    {"id", "event_name"},
		"col_type[]":    {"INTEGER", "VARCHAR"},
		"col_length[]":  {"", "120"},
		"col_nullable[]": {"false", "false"},
		"col_pk[]":      {"true", "false"},
		"col_autoinc[]": {"true", "false"},
	}
	w = performRequest(router, "POST", "/workspace/demo-sqlite-store/table/create", createForm, authCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "audit_events") {
		t.Fatalf("POST /table/create failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 8. Test Query Console Execution & Explain Plan
	qForm := url.Values{
		"database": {"main"},
		"schema":   {"main"},
		"query":    {"SELECT sku, name, stock FROM products WHERE id = 1;"},
		"action":   {"execute"},
	}
	w = performRequest(router, "POST", "/workspace/demo-sqlite-store/query/execute", qForm, authCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "99") {
		t.Fatalf("POST /query/execute failed: status=%d", w.Code)
	}

	// 9. Test Export (SQL Dump, CSV, JSON)
	for _, fmtType := range []string{"sql", "csv", "json", "markdown"} {
		w = performRequest(router, "GET", "/workspace/demo-sqlite-store/export/download?db=main&schema=main&table=categories&format="+fmtType+"&include_ddl=true&include_data=true", nil, authCookie)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "HW-SRV") {
			t.Fatalf("Export format %s failed: status=%d", fmtType, w.Code)
		}
	}

	// 10. Test Read-Only Guardrail (Phase 7)
	roConn, err := connSvc.Save(models.ConnectionConfig{
		ID:         "readonly-sqlite",
		Name:       "Read-Only SQLite",
		DBType:     models.DBSQLite,
		FilePath:   cfg.DemoDBPath,
		IsReadOnly: true,
	})
	if err != nil {
		t.Fatalf("Save Read-Only connection failed: %v", err)
	}
	w = performRequest(router, "POST", "/workspace/"+roConn.ID+"/query/execute", url.Values{
		"database": {"main"},
		"query":    {"DELETE FROM categories;"},
	}, authCookie)
	if !strings.Contains(w.Body.String(), "Read-Only mode") {
		t.Fatalf("Expected Read-Only mode guardrail error, got: %s", w.Body.String())
	}
}

func performRequest(r http.Handler, method, path string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	var bodyReader *strings.Reader
	if form != nil {
		bodyReader = strings.NewReader(form.Encode())
	} else {
		bodyReader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, bodyReader)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	req.Header.Set("HX-Request", "true")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}
