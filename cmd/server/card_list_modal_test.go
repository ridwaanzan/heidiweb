package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"database-manager/internal/config"
	"database-manager/internal/crypto"
	"database-manager/internal/database"
	"database-manager/internal/services"
)

func TestCardListAndModalPopup(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "heidiweb-cards-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	dbPath := filepath.Join(tmpDir, "test_app.db")
	demoDBPath := filepath.Join(tmpDir, "test_demo.db")

	cfg := &config.Config{
		AppDBPath:       dbPath,
		DemoDBPath:      demoDBPath,
		EnvMode:         "test",
		EncryptionKey:   "unit-test-secret-passphrase-2026",
		IdleTimeout:     10 * time.Minute,
		MaxQueryRows:    1000,
		QueryTimeout:    15 * time.Second,
		DefaultPageSize: 50,
	}

	appDB, err := database.OpenAppDB(cfg.AppDBPath, cfg.DemoDBPath)
	if err != nil {
		t.Fatalf("OpenAppDB failed: %v", err)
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

	// 1. Test GET / renders Card List
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(authCookie)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET /, got %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "Total") || !strings.Contains(body, "modal-container") {
		t.Fatalf("expected card list page with modal-container")
	}
	if !strings.Contains(body, "Demo E-Commerce Store (SQLite)") {
		t.Fatalf("expected demo connection card in card list")
	}

	// 2. Test GET /sessions/{id}/form returns Popup Modal
	reqForm := httptest.NewRequest(http.MethodGet, "/sessions/demo-sqlite-store/form", nil)
	reqForm.AddCookie(authCookie)
	reqForm.Header.Set("HX-Request", "true")
	wForm := httptest.NewRecorder()
	router.ServeHTTP(wForm, reqForm)

	if wForm.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET /sessions/demo-sqlite-store/form, got %d", wForm.Code)
	}
	formBody := wForm.Body.String()
	if !strings.Contains(formBody, "connection-modal-backdrop") {
		t.Fatalf("expected popup modal backdrop in form response")
	}
	if !strings.Contains(formBody, "Edit Connection:") {
		t.Fatalf("expected modal title 'Edit Connection:'")
	}
	if !strings.Contains(formBody, "modal-container") {
		t.Fatalf("expected close handler targeting modal-container")
	}

	// 3. Test GET /sessions/new?type=postgres returns New Connection Popup Modal
	reqNew := httptest.NewRequest(http.MethodGet, "/sessions/new?type=postgres", nil)
	reqNew.AddCookie(authCookie)
	reqNew.Header.Set("HX-Request", "true")
	wNew := httptest.NewRecorder()
	router.ServeHTTP(wNew, reqNew)

	if wNew.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET /sessions/new, got %d", wNew.Code)
	}
	newBody := wNew.Body.String()
	if !strings.Contains(newBody, "New Database Connection") && !strings.Contains(newBody, "New PostgreSQL Session") {
		t.Fatalf("expected new connection title in popup modal")
	}

	// 4. Test POST /sessions/save via HTMX
	formData := url.Values{}
	formData.Set("name", "Card Test DB")
	formData.Set("group_name", "Test Group")
	formData.Set("color_tag", "purple")
	formData.Set("db_type", "sqlite")
	formData.Set("file_path", filepath.Join(tmpDir, "card_test.db"))

	reqSave := httptest.NewRequest(http.MethodPost, "/sessions/save", strings.NewReader(formData.Encode()))
	reqSave.AddCookie(authCookie)
	reqSave.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqSave.Header.Set("HX-Request", "true")
	wSave := httptest.NewRecorder()
	router.ServeHTTP(wSave, reqSave)

	if wSave.Code != http.StatusOK {
		t.Fatalf("expected 200 on save with HX-Redirect, got %d", wSave.Code)
	}
	redirectHeader := wSave.Header().Get("HX-Redirect")
	if !strings.Contains(redirectHeader, "msg=Session+saved+successfully") {
		t.Fatalf("expected HX-Redirect header on save, got %q", redirectHeader)
	}
}
