package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"database-manager/internal/database"
	"database-manager/internal/models"
	"database-manager/internal/services"
)

func TestSQLiteAuthAndRBAC(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "heidiweb-rbac-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	dbPath := filepath.Join(tmpDir, "test_app.db")
	demoDBPath := filepath.Join(tmpDir, "test_demo.db")

	// 1. Initialize SQLite Database
	appDB, err := database.OpenAppDB(dbPath, demoDBPath)
	if err != nil {
		t.Fatalf("OpenAppDB failed: %v", err)
	}
	defer appDB.Close()

	// 2. Verify Table Existence in SQLite
	tables := []string{
		"users", "roles", "permissions", "role_permissions", "user_roles",
		"user_sessions", "connection_acls", "access_requests", "query_approvals",
		"data_masking_rules", "audit_logs",
	}

	for _, tbl := range tables {
		var name string
		err := appDB.DB.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&name)
		if err != nil {
			t.Fatalf("expected table %s in sqlite, but got error: %v", tbl, err)
		}
		if name != tbl {
			t.Fatalf("expected table %s, got %s", tbl, name)
		}
	}

	// 3. Verify Default Seed Data in SQLite
	var roleCount int
	if err := appDB.DB.QueryRow(`SELECT COUNT(*) FROM roles`).Scan(&roleCount); err != nil {
		t.Fatalf("count roles error: %v", err)
	}
	if roleCount < 5 {
		t.Fatalf("expected at least 5 default roles, got %d", roleCount)
	}

	var permCount int
	if err := appDB.DB.QueryRow(`SELECT COUNT(*) FROM permissions`).Scan(&permCount); err != nil {
		t.Fatalf("count permissions error: %v", err)
	}
	if permCount < 10 {
		t.Fatalf("expected at least 10 default permissions, got %d", permCount)
	}

	// 4. Verify Default SuperAdmin Authentication
	authSvc := services.NewAuthService(appDB)
	rbacSvc := services.NewRBACService(appDB)

	adminUser, err := authSvc.Authenticate("admin", "admin12345")
	if err != nil {
		t.Fatalf("failed to authenticate default admin: %v", err)
	}
	if !adminUser.IsSuperAdmin {
		t.Fatalf("expected admin to be superadmin, got false")
	}
	if adminUser.Status != models.StatusActive {
		t.Fatalf("expected admin status active, got %s", adminUser.Status)
	}

	// 5. Test Register New User in SQLite
	newUser, err := authSvc.Register("developer@test.local", "dev_andi", "SecurePassword123!", "Andi Pratama")
	if err != nil {
		t.Fatalf("failed to register new user: %v", err)
	}
	if newUser.Status != models.StatusPending {
		t.Fatalf("expected new user status pending, got %s", newUser.Status)
	}

	// Attempt to authenticate pending user should fail
	_, err = authSvc.Authenticate("dev_andi", "SecurePassword123!")
	if err != services.ErrUserInactive {
		t.Fatalf("expected ErrUserInactive for pending user, got %v", err)
	}

	// Approve user via RBAC Service
	if err := rbacSvc.UpdateUserStatus(newUser.ID, models.StatusActive); err != nil {
		t.Fatalf("failed to approve user status: %v", err)
	}

	// Now authentication succeeds
	activeDev, err := authSvc.Authenticate("dev_andi", "SecurePassword123!")
	if err != nil {
		t.Fatalf("failed to authenticate active developer: %v", err)
	}
	if activeDev.Username != "dev_andi" {
		t.Fatalf("expected username dev_andi, got %s", activeDev.Username)
	}

	// 6. Test Session Management in SQLite
	rawToken, session, err := authSvc.CreateSession(activeDev.ID, "127.0.0.1", "Mozilla/5.0 Test", 1*time.Hour)
	if err != nil {
		t.Fatalf("failed to create session: %v", err)
	}
	if rawToken == "" || session == nil {
		t.Fatalf("invalid session returned")
	}

	// Validate Session
	sessUser, validatedSess, err := authSvc.ValidateSession(rawToken)
	if err != nil {
		t.Fatalf("failed to validate session: %v", err)
	}
	if sessUser.ID != activeDev.ID {
		t.Fatalf("expected user id %s, got %s", activeDev.ID, sessUser.ID)
	}
	if validatedSess.ID != session.ID {
		t.Fatalf("session id mismatch")
	}

	// Revoke Session
	if err := authSvc.RevokeSession(rawToken); err != nil {
		t.Fatalf("failed to revoke session: %v", err)
	}
	_, _, err = authSvc.ValidateSession(rawToken)
	if err != services.ErrSessionExpired {
		t.Fatalf("expected ErrSessionExpired after revocation, got %v", err)
	}

	// 7. Test RBAC Permission & Connection ACL
	hasManageUsers := rbacSvc.CheckPermission(adminUser, "system:manage_users")
	if !hasManageUsers {
		t.Fatalf("expected superadmin to have system:manage_users")
	}

	devHasManageUsers := rbacSvc.CheckPermission(activeDev, "system:manage_users")
	if devHasManageUsers {
		t.Fatalf("developer should not have system:manage_users")
	}

	// Check Connection Access
	canReadDev, err := rbacSvc.CheckConnectionAccess(activeDev, "demo-sqlite-store", "read")
	if err != nil || !canReadDev {
		t.Fatalf("developer should be able to read by default, got %v (err: %v)", canReadDev, err)
	}
	canDDLDev, err := rbacSvc.CheckConnectionAccess(activeDev, "demo-sqlite-store", "ddl")
	if err != nil || canDDLDev {
		t.Fatalf("developer should not be able to DDL by default, got %v", canDDLDev)
	}

	// 8. Test Tamper-Evident Audit Logging in SQLite
	err = rbacSvc.LogAudit(adminUser.ID, adminUser.Username, "127.0.0.1", "UnitTest", "AUTH_LOGIN", "user", adminUser.ID, map[string]string{"method": "password"}, "SUCCESS", 12)
	if err != nil {
		t.Fatalf("failed to write audit log: %v", err)
	}
	err = rbacSvc.LogAudit(adminUser.ID, adminUser.Username, "127.0.0.1", "UnitTest", "QUERY_EXECUTE", "connection", "demo-sqlite-store", map[string]string{"sql": "SELECT 1"}, "SUCCESS", 5)
	if err != nil {
		t.Fatalf("failed to write second audit log: %v", err)
	}

	var logCount int
	if err := appDB.DB.QueryRow(`SELECT COUNT(*) FROM audit_logs`).Scan(&logCount); err != nil {
		t.Fatalf("count audit logs error: %v", err)
	}
	if logCount < 2 {
		t.Fatalf("expected at least 2 audit logs, got %d", logCount)
	}
}
