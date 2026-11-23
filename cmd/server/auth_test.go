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
	"database-manager/internal/middleware"
	"database-manager/internal/services"
)

func TestAuthenticationFlow(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "heidiweb-auth-flow-*")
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

	// 1. Unauthenticated GET / must redirect to /login
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	w1 := httptest.NewRecorder()
	router.ServeHTTP(w1, req1)
	if w1.Code != http.StatusFound || w1.Header().Get("Location") != "/login" {
		t.Fatalf("expected redirect to /login (302), got code %d, location %s", w1.Code, w1.Header().Get("Location"))
	}

	// 2. Unauthenticated HTMX request must return 401 with HX-Redirect header
	reqHTMX := httptest.NewRequest(http.MethodGet, "/sessions/new", nil)
	reqHTMX.Header.Set("HX-Request", "true")
	wHTMX := httptest.NewRecorder()
	router.ServeHTTP(wHTMX, reqHTMX)
	if wHTMX.Code != http.StatusUnauthorized || wHTMX.Header().Get("HX-Redirect") != "/login" {
		t.Fatalf("expected 401 and HX-Redirect: /login, got code %d, HX-Redirect: %s", wHTMX.Code, wHTMX.Header().Get("HX-Redirect"))
	}

	// 3. GET /login renders login page
	reqLogin := httptest.NewRequest(http.MethodGet, "/login", nil)
	wLogin := httptest.NewRecorder()
	router.ServeHTTP(wLogin, reqLogin)
	if wLogin.Code != http.StatusOK || !strings.Contains(wLogin.Body.String(), "Masuk ke akun Anda") {
		t.Fatalf("expected 200 on /login with login form, got %d", wLogin.Code)
	}

	// 4. POST /login with incorrect password fails
	badLoginForm := url.Values{
		"username": {"admin"},
		"password": {"wrong-password"},
	}
	reqBadLogin := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(badLoginForm.Encode()))
	reqBadLogin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wBadLogin := httptest.NewRecorder()
	router.ServeHTTP(wBadLogin, reqBadLogin)
	if wBadLogin.Code != http.StatusUnauthorized || !strings.Contains(wBadLogin.Body.String(), "salah") {
		t.Fatalf("expected 401 on bad credentials, got %d body=%s", wBadLogin.Code, wBadLogin.Body.String())
	}

	// 5. POST /login with correct password succeeds and sets dbm_session cookie
	loginForm := url.Values{
		"username": {"admin"},
		"password": {"admin12345"},
	}
	reqGoodLogin := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(loginForm.Encode()))
	reqGoodLogin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wGoodLogin := httptest.NewRecorder()
	router.ServeHTTP(wGoodLogin, reqGoodLogin)
	if wGoodLogin.Code != http.StatusFound || wGoodLogin.Header().Get("Location") != "/" {
		t.Fatalf("expected 302 redirect to /, got %d location=%s", wGoodLogin.Code, wGoodLogin.Header().Get("Location"))
	}

	// Extract dbm_session cookie
	var sessionCookie *http.Cookie
	for _, c := range wGoodLogin.Result().Cookies() {
		if c.Name == middleware.SessionCookieName {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatalf("expected dbm_session cookie in login response")
	}

	// 6. Access GET / with valid session cookie succeeds
	reqAuth := httptest.NewRequest(http.MethodGet, "/", nil)
	reqAuth.AddCookie(sessionCookie)
	wAuth := httptest.NewRecorder()
	router.ServeHTTP(wAuth, reqAuth)
	if wAuth.Code != http.StatusOK {
		t.Fatalf("expected 200 on authenticated GET /, got %d", wAuth.Code)
	}
	if !strings.Contains(wAuth.Body.String(), "admin") || !strings.Contains(wAuth.Body.String(), "Logout") {
		t.Fatalf("expected user admin and logout button in response, got %s", wAuth.Body.String())
	}

	// 7. GET /logout terminates session and clears cookie
	reqLogout := httptest.NewRequest(http.MethodGet, "/logout", nil)
	reqLogout.AddCookie(sessionCookie)
	wLogout := httptest.NewRecorder()
	router.ServeHTTP(wLogout, reqLogout)
	if wLogout.Code != http.StatusFound {
		t.Fatalf("expected 302 on logout, got %d", wLogout.Code)
	}

	// 8. Subsequent access with the logged-out cookie redirects to /login
	reqAfterLogout := httptest.NewRequest(http.MethodGet, "/", nil)
	reqAfterLogout.AddCookie(sessionCookie)
	wAfterLogout := httptest.NewRecorder()
	router.ServeHTTP(wAfterLogout, reqAfterLogout)
	if wAfterLogout.Code != http.StatusFound || wAfterLogout.Header().Get("Location") != "/login" {
		t.Fatalf("expected redirect to /login after logout, got %d location=%s", wAfterLogout.Code, wAfterLogout.Header().Get("Location"))
	}
}
