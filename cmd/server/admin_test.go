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
	"database-manager/internal/models"
	"database-manager/internal/services"
)

func TestAdminDashboardAndRBAC(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "heidiweb-admin-test-*")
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

	// 1. Unauthenticated request to /admin/users must redirect to /login
	reqUnauth := httptest.NewRequest(http.MethodGet, "/admin/users", nil)
	wUnauth := httptest.NewRecorder()
	router.ServeHTTP(wUnauth, reqUnauth)
	if wUnauth.Code != http.StatusFound || wUnauth.Header().Get("Location") != "/login" {
		t.Fatalf("expected 302 redirect to /login for unauth user, got code %d location %s", wUnauth.Code, wUnauth.Header().Get("Location"))
	}

	// Authenticate as SuperAdmin
	adminUser, err := authSvc.Authenticate("admin", "admin12345")
	if err != nil {
		t.Fatalf("failed to authenticate admin: %v", err)
	}
	rawToken, _, err := authSvc.CreateSession(adminUser.ID, "127.0.0.1", "test-agent", 24*time.Hour)
	if err != nil {
		t.Fatalf("failed to create session: %v", err)
	}
	adminCookie := &http.Cookie{Name: "dbm_session", Value: rawToken}

	// 2. SuperAdmin access to /admin/users returns 200 OK and renders User Manager
	reqUsers := httptest.NewRequest(http.MethodGet, "/admin/users", nil)
	reqUsers.AddCookie(adminCookie)
	wUsers := httptest.NewRecorder()
	router.ServeHTTP(wUsers, reqUsers)
	if wUsers.Code != http.StatusOK {
		t.Fatalf("expected 200 on /admin/users, got %d", wUsers.Code)
	}
	bodyUsers := wUsers.Body.String()
	if !strings.Contains(bodyUsers, "User Manager") || !strings.Contains(bodyUsers, "admin@heidiweb.local") {
		t.Fatalf("expected User Manager table with admin user, got body: %s", bodyUsers)
	}

	// 3. Admin creates a new user
	createUserForm := url.Values{
		"full_name":     {"John Doe Developer"},
		"username":      {"johndoe"},
		"email":         {"johndoe@company.com"},
		"password":      {"password12345"},
		"roles[]":       {"role_developer"},
		"is_superadmin": {"0"},
	}
	reqCreateUser := httptest.NewRequest(http.MethodPost, "/admin/users/create", strings.NewReader(createUserForm.Encode()))
	reqCreateUser.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqCreateUser.AddCookie(adminCookie)
	wCreateUser := httptest.NewRecorder()
	router.ServeHTTP(wCreateUser, reqCreateUser)
	if wCreateUser.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect after user creation, got %d", wCreateUser.Code)
	}

	// Verify user exists
	users, err := rbacSvc.ListUsers()
	if err != nil {
		t.Fatalf("ListUsers error: %v", err)
	}
	var createdUser *models.User
	for _, u := range users {
		if u.Username == "johndoe" {
			createdUser = &u
			break
		}
	}
	if createdUser == nil {
		t.Fatalf("newly created user johndoe not found in database")
	}
	if createdUser.Status != models.StatusActive {
		t.Fatalf("expected status active, got %s", createdUser.Status)
	}

	// 4. Update user status to suspended
	statusForm := url.Values{"status": {"suspended"}}
	reqStatus := httptest.NewRequest(http.MethodPost, "/admin/users/"+createdUser.ID+"/status", strings.NewReader(statusForm.Encode()))
	reqStatus.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqStatus.AddCookie(adminCookie)
	wStatus := httptest.NewRecorder()
	router.ServeHTTP(wStatus, reqStatus)
	if wStatus.Code != http.StatusFound {
		t.Fatalf("expected 302 on update status, got %d", wStatus.Code)
	}
	uSuspended, _ := rbacSvc.GetUser(createdUser.ID)
	if uSuspended.Status != models.StatusSuspended {
		t.Fatalf("expected status suspended, got %s", uSuspended.Status)
	}

	// 5. Update user roles (assign DBA and Analyst)
	rolesForm := url.Values{
		"roles[]": {"role_dba", "role_analyst"},
	}
	reqRoles := httptest.NewRequest(http.MethodPost, "/admin/users/"+createdUser.ID+"/roles", strings.NewReader(rolesForm.Encode()))
	reqRoles.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqRoles.AddCookie(adminCookie)
	wRoles := httptest.NewRecorder()
	router.ServeHTTP(wRoles, reqRoles)
	if wRoles.Code != http.StatusFound {
		t.Fatalf("expected 302 on update roles, got %d", wRoles.Code)
	}
	uRoles, _ := rbacSvc.GetUser(createdUser.ID)
	if len(uRoles.Roles) != 2 {
		t.Fatalf("expected 2 roles assigned, got %d", len(uRoles.Roles))
	}

	// 6. Test Roles & Permissions Matrix Page
	reqRolesPage := httptest.NewRequest(http.MethodGet, "/admin/roles", nil)
	reqRolesPage.AddCookie(adminCookie)
	wRolesPage := httptest.NewRecorder()
	router.ServeHTTP(wRolesPage, reqRolesPage)
	if wRolesPage.Code != http.StatusOK {
		t.Fatalf("expected 200 on /admin/roles, got %d", wRolesPage.Code)
	}
	bodyRoles := wRolesPage.Body.String()
	if !strings.Contains(bodyRoles, "Matriks Hak Akses") || !strings.Contains(bodyRoles, "Database Administrator") {
		t.Fatalf("expected roles matrix in body, got: %s", bodyRoles)
	}

	// 7. Create a custom role
	createRoleForm := url.Values{
		"name":          {"QA Engineer"},
		"slug":          {"qa_engineer"},
		"description":   {"Role for testing databases"},
		"permissions[]": {"perm_query_dev", "perm_data_export"},
	}
	reqCreateRole := httptest.NewRequest(http.MethodPost, "/admin/roles/create", strings.NewReader(createRoleForm.Encode()))
	reqCreateRole.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqCreateRole.AddCookie(adminCookie)
	wCreateRole := httptest.NewRecorder()
	router.ServeHTTP(wCreateRole, reqCreateRole)
	if wCreateRole.Code != http.StatusFound {
		t.Fatalf("expected 302 on create role, got %d", wCreateRole.Code)
	}

	// 8. Test Connection Access Rights Page & Save ACL
	reqACLPage := httptest.NewRequest(http.MethodGet, "/admin/access-rights", nil)
	reqACLPage.AddCookie(adminCookie)
	wACLPage := httptest.NewRecorder()
	router.ServeHTTP(wACLPage, reqACLPage)
	if wACLPage.Code != http.StatusOK {
		t.Fatalf("expected 200 on /admin/access-rights, got %d", wACLPage.Code)
	}

	saveACLForm := url.Values{
		"connection_id":         {"demo-sqlite-store"},
		"grantee_type":          {"role"},
		"grantee_id":            {"role_qa_engineer"},
		"can_view":              {"1"},
		"can_read":              {"1"},
		"can_write":             {"1"},
		"can_export":            {"1"},
		"max_row_limit":         {"500"},
		"query_timeout_seconds": {"15"},
	}
	reqSaveACL := httptest.NewRequest(http.MethodPost, "/admin/access-rights/save", strings.NewReader(saveACLForm.Encode()))
	reqSaveACL.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqSaveACL.AddCookie(adminCookie)
	wSaveACL := httptest.NewRecorder()
	router.ServeHTTP(wSaveACL, reqSaveACL)
	if wSaveACL.Code != http.StatusFound {
		t.Fatalf("expected 302 on save connection ACL, got %d", wSaveACL.Code)
	}

	acls, err := rbacSvc.ListConnectionACLs()
	if err != nil {
		t.Fatalf("ListConnectionACLs error: %v", err)
	}
	if len(acls) == 0 {
		t.Fatalf("expected at least 1 saved connection ACL")
	}

	// 9. Test Audit Logs Page
	reqAudit := httptest.NewRequest(http.MethodGet, "/admin/audit-logs", nil)
	reqAudit.AddCookie(adminCookie)
	wAudit := httptest.NewRecorder()
	router.ServeHTTP(wAudit, reqAudit)
	if wAudit.Code != http.StatusOK {
		t.Fatalf("expected 200 on /admin/audit-logs, got %d", wAudit.Code)
	}
	bodyAudit := wAudit.Body.String()
	if !strings.Contains(bodyAudit, "ADMIN_CREATE_USER") {
		t.Fatalf("expected audit log to record ADMIN_CREATE_USER action")
	}
}
