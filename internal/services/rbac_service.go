package services

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"database-manager/internal/auth"
	"database-manager/internal/database"
	"database-manager/internal/models"
)

type RBACService struct {
	appDB *database.AppDB
}

func NewRBACService(appDB *database.AppDB) *RBACService {
	return &RBACService{appDB: appDB}
}

// ListUsers returns users with their assigned roles from SQLite.
func (s *RBACService) ListUsers() ([]models.User, error) {
	rows, err := s.appDB.DB.Query(`
SELECT id, email, username, full_name, avatar_url, status, is_superadmin,
       mfa_enabled, last_login_at, created_at, updated_at
FROM users
ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("query users: %w", err)
	}
	defer rows.Close()

	var users []models.User
	for rows.Next() {
		var u models.User
		var lastLoginAt sql.NullTime
		err := rows.Scan(
			&u.ID, &u.Email, &u.Username, &u.FullName, &u.AvatarURL, &u.Status,
			&u.IsSuperAdmin, &u.MFAEnabled, &lastLoginAt, &u.CreatedAt, &u.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		if lastLoginAt.Valid {
			u.LastLoginAt = &lastLoginAt.Time
		}
		users = append(users, u)
	}

	// Fetch roles for each user
	for i := range users {
		rRows, err := s.appDB.DB.Query(`
SELECT r.id, r.name, r.slug, r.description, r.is_system, r.created_at
FROM roles r
JOIN user_roles ur ON ur.role_id = r.id
WHERE ur.user_id = ?`, users[i].ID)
		if err == nil {
			for rRows.Next() {
				var r models.Role
				if err := rRows.Scan(&r.ID, &r.Name, &r.Slug, &r.Description, &r.IsSystem, &r.CreatedAt); err == nil {
					users[i].Roles = append(users[i].Roles, r)
				}
			}
			rRows.Close()
		}
	}

	return users, nil
}

// GetUser fetches a single user by ID with roles and permissions.
func (s *RBACService) GetUser(userID string) (*models.User, error) {
	var u models.User
	var lastLoginAt sql.NullTime
	err := s.appDB.DB.QueryRow(`
SELECT id, email, username, full_name, avatar_url, status, is_superadmin,
       mfa_enabled, last_login_at, created_at, updated_at
FROM users WHERE id = ?`, userID).Scan(
		&u.ID, &u.Email, &u.Username, &u.FullName, &u.AvatarURL, &u.Status,
		&u.IsSuperAdmin, &u.MFAEnabled, &lastLoginAt, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if lastLoginAt.Valid {
		u.LastLoginAt = &lastLoginAt.Time
	}

	rRows, err := s.appDB.DB.Query(`
SELECT r.id, r.name, r.slug, r.description, r.is_system, r.created_at
FROM roles r
JOIN user_roles ur ON ur.role_id = r.id
WHERE ur.user_id = ?`, u.ID)
	if err == nil {
		defer rRows.Close()
		for rRows.Next() {
			var r models.Role
			if err := rRows.Scan(&r.ID, &r.Name, &r.Slug, &r.Description, &r.IsSystem, &r.CreatedAt); err == nil {
				u.Roles = append(u.Roles, r)
			}
		}
	}

	return &u, nil
}

// CreateUser creates a new active user account directly from admin.
func (s *RBACService) CreateUser(email, username, password, fullName string, roleIDs []string, isSuperAdmin bool) (*models.User, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	username = strings.TrimSpace(strings.ToLower(username))
	fullName = strings.TrimSpace(fullName)

	if email == "" || username == "" || fullName == "" || password == "" {
		return nil, errors.New("semua bidang wajib diisi")
	}

	var count int
	err := s.appDB.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE email = ? OR username = ?`, email, username).Scan(&count)
	if err != nil {
		return nil, err
	}
	if count > 0 {
		return nil, errors.New("username atau email sudah terdaftar")
	}

	hashedPassword, err := auth.HashPassword(password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	userID := fmt.Sprintf("usr_%d", time.Now().UnixNano())
	now := time.Now().UTC()

	_, err = s.appDB.DB.Exec(`
INSERT INTO users (
	id, email, username, password_hash, full_name, avatar_url,
	status, is_superadmin, mfa_enabled, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, '', 'active', ?, 0, ?, ?)`,
		userID, email, username, hashedPassword, fullName, isSuperAdmin, now, now)
	if err != nil {
		return nil, fmt.Errorf("insert user: %w", err)
	}

	for _, rid := range roleIDs {
		if strings.TrimSpace(rid) != "" {
			_, _ = s.appDB.DB.Exec(`INSERT OR IGNORE INTO user_roles (user_id, role_id, assigned_by, assigned_at) VALUES (?, ?, 'admin', ?)`,
				userID, rid, now)
		}
	}

	return s.GetUser(userID)
}

// UpdateUserStatus updates a user's status (active, suspended, rejected) in SQLite.
func (s *RBACService) UpdateUserStatus(userID string, newStatus models.UserStatus) error {
	now := time.Now().UTC()
	_, err := s.appDB.DB.Exec(`UPDATE users SET status = ?, updated_at = ? WHERE id = ?`, string(newStatus), now, userID)
	return err
}

// UpdateUserRoles sets the assigned roles for a user.
func (s *RBACService) UpdateUserRoles(userID string, roleIDs []string, assignedBy string) error {
	tx, err := s.appDB.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM user_roles WHERE user_id = ?`, userID); err != nil {
		return err
	}

	now := time.Now().UTC()
	for _, rid := range roleIDs {
		rid = strings.TrimSpace(rid)
		if rid != "" {
			if _, err := tx.Exec(`INSERT INTO user_roles (user_id, role_id, assigned_by, assigned_at) VALUES (?, ?, ?, ?)`,
				userID, rid, assignedBy, now); err != nil {
				return err
			}
		}
	}

	return tx.Commit()
}

// ResetUserPassword updates a user's password and revokes their active sessions.
func (s *RBACService) ResetUserPassword(userID, newPassword string) error {
	if len(newPassword) < 8 {
		return errors.New("kata sandi baru minimal 8 karakter")
	}

	hashedPassword, err := auth.HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	now := time.Now().UTC()
	if _, err := s.appDB.DB.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hashedPassword, now, userID); err != nil {
		return err
	}

	// Revoke sessions so user must log in again
	_, _ = s.appDB.DB.Exec(`DELETE FROM user_sessions WHERE user_id = ?`, userID)
	return nil
}

// DeleteUser removes a user account, preventing deleting self or the only superadmin.
func (s *RBACService) DeleteUser(userID, currentUserID string) error {
	if userID == currentUserID {
		return errors.New("tidak dapat menghapus akun Anda sendiri")
	}

	var isSuperAdmin bool
	err := s.appDB.DB.QueryRow(`SELECT is_superadmin FROM users WHERE id = ?`, userID).Scan(&isSuperAdmin)
	if err != nil {
		return err
	}

	if isSuperAdmin {
		var superAdminCount int
		_ = s.appDB.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE is_superadmin = 1 AND status = 'active'`).Scan(&superAdminCount)
		if superAdminCount <= 1 {
			return errors.New("tidak dapat menghapus SuperAdmin terakhir di sistem")
		}
	}

	_, err = s.appDB.DB.Exec(`DELETE FROM users WHERE id = ?`, userID)
	return err
}

// AssignUserRole links a role to a user in SQLite.
func (s *RBACService) AssignUserRole(userID, roleID, assignedBy string) error {
	now := time.Now().UTC()
	_, err := s.appDB.DB.Exec(`
INSERT INTO user_roles (user_id, role_id, assigned_by, assigned_at)
VALUES (?, ?, ?, ?)
ON CONFLICT(user_id, role_id) DO NOTHING`, userID, roleID, assignedBy, now)
	return err
}

// RemoveUserRole revokes a role from a user in SQLite.
func (s *RBACService) RemoveUserRole(userID, roleID string) error {
	_, err := s.appDB.DB.Exec(`DELETE FROM user_roles WHERE user_id = ? AND role_id = ?`, userID, roleID)
	return err
}

// ListRoles returns all roles and their associated permissions.
func (s *RBACService) ListRoles() ([]models.Role, error) {
	rows, err := s.appDB.DB.Query(`
SELECT id, name, slug, description, is_system, created_at
FROM roles
ORDER BY is_system DESC, name ASC`)
	if err != nil {
		return nil, fmt.Errorf("query roles: %w", err)
	}
	defer rows.Close()

	var roles []models.Role
	for rows.Next() {
		var r models.Role
		if err := rows.Scan(&r.ID, &r.Name, &r.Slug, &r.Description, &r.IsSystem, &r.CreatedAt); err != nil {
			return nil, err
		}
		roles = append(roles, r)
	}

	for i := range roles {
		pRows, err := s.appDB.DB.Query(`
SELECT p.id, p.code, p.category, p.description
FROM permissions p
JOIN role_permissions rp ON rp.permission_id = p.id
WHERE rp.role_id = ?
ORDER BY p.category, p.code`, roles[i].ID)
		if err == nil {
			for pRows.Next() {
				var p models.Permission
				if err := pRows.Scan(&p.ID, &p.Code, &p.Category, &p.Description); err == nil {
					roles[i].Permissions = append(roles[i].Permissions, p)
				}
			}
			pRows.Close()
		}
	}

	return roles, nil
}

// GetRole fetches a single role by ID with permissions.
func (s *RBACService) GetRole(roleID string) (*models.Role, error) {
	var r models.Role
	err := s.appDB.DB.QueryRow(`
SELECT id, name, slug, description, is_system, created_at
FROM roles WHERE id = ?`, roleID).Scan(&r.ID, &r.Name, &r.Slug, &r.Description, &r.IsSystem, &r.CreatedAt)
	if err != nil {
		return nil, err
	}

	pRows, err := s.appDB.DB.Query(`
SELECT p.id, p.code, p.category, p.description
FROM permissions p
JOIN role_permissions rp ON rp.permission_id = p.id
WHERE rp.role_id = ?
ORDER BY p.category, p.code`, r.ID)
	if err == nil {
		defer pRows.Close()
		for pRows.Next() {
			var p models.Permission
			if err := pRows.Scan(&p.ID, &p.Code, &p.Category, &p.Description); err == nil {
				r.Permissions = append(r.Permissions, p)
			}
		}
	}

	return &r, nil
}

// CreateRole creates a new custom role.
func (s *RBACService) CreateRole(name, slug, description string, permissionIDs []string) (*models.Role, error) {
	name = strings.TrimSpace(name)
	slug = strings.TrimSpace(strings.ToLower(slug))
	if name == "" || slug == "" {
		return nil, errors.New("nama role dan slug wajib diisi")
	}

	roleID := fmt.Sprintf("role_%s", slug)
	now := time.Now().UTC()

	_, err := s.appDB.DB.Exec(`
INSERT INTO roles (id, name, slug, description, is_system, created_at)
VALUES (?, ?, ?, ?, 0, ?)`, roleID, name, slug, description, now)
	if err != nil {
		return nil, fmt.Errorf("insert role: %w", err)
	}

	for _, pid := range permissionIDs {
		pid = strings.TrimSpace(pid)
		if pid != "" {
			_, _ = s.appDB.DB.Exec(`INSERT OR IGNORE INTO role_permissions (role_id, permission_id) VALUES (?, ?)`, roleID, pid)
		}
	}

	return s.GetRole(roleID)
}

// UpdateRolePermissions updates permissions for a role in a transaction.
func (s *RBACService) UpdateRolePermissions(roleID string, permissionIDs []string) error {
	tx, err := s.appDB.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM role_permissions WHERE role_id = ?`, roleID); err != nil {
		return err
	}

	for _, pid := range permissionIDs {
		pid = strings.TrimSpace(pid)
		if pid != "" {
			if _, err := tx.Exec(`INSERT INTO role_permissions (role_id, permission_id) VALUES (?, ?)`, roleID, pid); err != nil {
				return err
			}
		}
	}

	return tx.Commit()
}

// DeleteRole removes a custom role. System roles cannot be deleted.
func (s *RBACService) DeleteRole(roleID string) error {
	var isSystem bool
	err := s.appDB.DB.QueryRow(`SELECT is_system FROM roles WHERE id = ?`, roleID).Scan(&isSystem)
	if err != nil {
		return err
	}
	if isSystem {
		return errors.New("role sistem bawaan tidak dapat dihapus")
	}

	_, err = s.appDB.DB.Exec(`DELETE FROM roles WHERE id = ?`, roleID)
	return err
}

// ListPermissions returns all registered permissions ordered by category and code.
func (s *RBACService) ListPermissions() ([]models.Permission, error) {
	rows, err := s.appDB.DB.Query(`
SELECT id, code, category, description
FROM permissions
ORDER BY category ASC, code ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var perms []models.Permission
	for rows.Next() {
		var p models.Permission
		if err := rows.Scan(&p.ID, &p.Code, &p.Category, &p.Description); err != nil {
			return nil, err
		}
		perms = append(perms, p)
	}
	return perms, nil
}

// ListConnectionACLs lists all access control rules with joined connection and grantee names.
func (s *RBACService) ListConnectionACLs() ([]models.ConnectionACL, error) {
	rows, err := s.appDB.DB.Query(`
SELECT a.id, a.connection_id, COALESCE(c.name, a.connection_id) AS connection_name,
       a.grantee_type, a.grantee_id,
       CASE 
         WHEN a.grantee_type = 'role' THEN COALESCE(r.name, a.grantee_id)
         ELSE COALESCE(u.full_name, u.username, a.grantee_id)
       END AS grantee_name,
       a.can_view, a.can_read, a.can_write, a.can_alter_ddl, a.can_export, a.can_execute_raw,
       a.max_row_limit, a.query_timeout_seconds, a.created_by, a.created_at
FROM connection_acls a
LEFT JOIN saved_connections c ON c.id = a.connection_id
LEFT JOIN roles r ON a.grantee_type = 'role' AND r.id = a.grantee_id
LEFT JOIN users u ON a.grantee_type = 'user' AND u.id = a.grantee_id
ORDER BY connection_name ASC, a.grantee_type DESC, grantee_name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var acls []models.ConnectionACL
	for rows.Next() {
		var a models.ConnectionACL
		err := rows.Scan(
			&a.ID, &a.ConnectionID, &a.ConnectionName,
			&a.GranteeType, &a.GranteeID, &a.GranteeName,
			&a.CanView, &a.CanRead, &a.CanWrite, &a.CanAlterDDL, &a.CanExport, &a.CanExecuteRaw,
			&a.MaxRowLimit, &a.QueryTimeoutSeconds, &a.CreatedBy, &a.CreatedAt,
		)
		if err != nil {
			return nil, err
		}
		acls = append(acls, a)
	}
	return acls, nil
}

// SaveConnectionACL inserts or updates an ACL rule for a connection and grantee.
func (s *RBACService) SaveConnectionACL(acl models.ConnectionACL, currentUserID string) error {
	if acl.ConnectionID == "" || acl.GranteeType == "" || acl.GranteeID == "" {
		return errors.New("koneksi dan penerima hak akses (role/user) wajib ditentukan")
	}

	if acl.ID == "" {
		acl.ID = fmt.Sprintf("acl_%d", time.Now().UnixNano())
	}
	now := time.Now().UTC()

	_, err := s.appDB.DB.Exec(`
INSERT INTO connection_acls (
	id, connection_id, grantee_type, grantee_id,
	can_view, can_read, can_write, can_alter_ddl, can_export, can_execute_raw,
	max_row_limit, query_timeout_seconds, created_by, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(connection_id, grantee_type, grantee_id) DO UPDATE SET
	can_view = excluded.can_view,
	can_read = excluded.can_read,
	can_write = excluded.can_write,
	can_alter_ddl = excluded.can_alter_ddl,
	can_export = excluded.can_export,
	can_execute_raw = excluded.can_execute_raw,
	max_row_limit = excluded.max_row_limit,
	query_timeout_seconds = excluded.query_timeout_seconds`,
		acl.ID, acl.ConnectionID, acl.GranteeType, acl.GranteeID,
		acl.CanView, acl.CanRead, acl.CanWrite, acl.CanAlterDDL, acl.CanExport, acl.CanExecuteRaw,
		acl.MaxRowLimit, acl.QueryTimeoutSeconds, currentUserID, now)
	return err
}

// DeleteConnectionACL removes an access control rule.
func (s *RBACService) DeleteConnectionACL(aclID string) error {
	_, err := s.appDB.DB.Exec(`DELETE FROM connection_acls WHERE id = ?`, aclID)
	return err
}

// ListAuditLogs retrieves the most recent audit logs.
func (s *RBACService) ListAuditLogs(limit int) ([]models.AuditLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	rows, err := s.appDB.DB.Query(`
SELECT id, log_id, prev_hash, curr_hash, event_timestamp, user_id, username,
       client_ip, user_agent, action, resource_type, resource_id, details_json,
       status, execution_time_ms
FROM audit_logs
ORDER BY id DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []models.AuditLog
	for rows.Next() {
		var l models.AuditLog
		var uID sql.NullString
		err := rows.Scan(
			&l.ID, &l.LogID, &l.PrevHash, &l.CurrHash, &l.EventTimestamp,
			&uID, &l.Username, &l.ClientIP, &l.UserAgent, &l.Action,
			&l.ResourceType, &l.ResourceID, &l.DetailsJSON, &l.Status, &l.ExecutionTimeMS,
		)
		if err != nil {
			return nil, err
		}
		if uID.Valid {
			l.UserID = &uID.String
		}
		logs = append(logs, l)
	}
	return logs, nil
}

// CheckPermission checks if a user has a specific permission code.
func (s *RBACService) CheckPermission(user *models.User, permCode string) bool {
	if user == nil {
		return false
	}
	if user.IsSuperAdmin {
		return true // SuperAdmin has all permissions
	}
	for _, p := range user.Permissions {
		if p.Code == permCode {
			return true
		}
	}
	return false
}

// CheckConnectionAccess checks whether a user can perform an action on a connection.
func (s *RBACService) CheckConnectionAccess(user *models.User, connectionID, action string) (bool, error) {
	if user == nil {
		return false, errors.New("unauthenticated")
	}
	if user.IsSuperAdmin {
		return true, nil // SuperAdmin bypasses connection ACL
	}

	// 1. Check direct user ACL
	var canView, canRead, canWrite, canAlterDDL, canExport, canExecuteRaw bool
	err := s.appDB.DB.QueryRow(`
SELECT can_view, can_read, can_write, can_alter_ddl, can_export, can_execute_raw
FROM connection_acls
WHERE connection_id = ? AND grantee_type = 'user' AND grantee_id = ?`, connectionID, user.ID).Scan(
		&canView, &canRead, &canWrite, &canAlterDDL, &canExport, &canExecuteRaw,
	)
	if err == nil {
		return matchAction(action, canView, canRead, canWrite, canAlterDDL, canExport, canExecuteRaw), nil
	}

	// 2. Check role ACLs for all roles assigned to user
	for _, role := range user.Roles {
		err := s.appDB.DB.QueryRow(`
SELECT can_view, can_read, can_write, can_alter_ddl, can_export, can_execute_raw
FROM connection_acls
WHERE connection_id = ? AND grantee_type = 'role' AND grantee_id = ?`, connectionID, role.ID).Scan(
			&canView, &canRead, &canWrite, &canAlterDDL, &canExport, &canExecuteRaw,
		)
		if err == nil && matchAction(action, canView, canRead, canWrite, canAlterDDL, canExport, canExecuteRaw) {
			return true, nil
		}
	}

	// 3. Fallback: by default, if no explicit ACL exists:
	// DBA has write access; Developer has read-write; Analyst has read; others denied.
	for _, role := range user.Roles {
		switch role.Slug {
		case "dba":
			return true, nil
		case "developer":
			if action == "ddl" {
				return false, nil // Dev cannot DDL by default
			}
			return true, nil
		case "analyst":
			if action == "view" || action == "read" || action == "export" {
				return true, nil
			}
			return false, nil
		}
	}

	return false, nil
}

func matchAction(action string, canView, canRead, canWrite, canAlterDDL, canExport, canExecuteRaw bool) bool {
	switch action {
	case "view":
		return canView
	case "read":
		return canRead
	case "write":
		return canWrite
	case "ddl":
		return canAlterDDL
	case "export":
		return canExport
	case "raw":
		return canExecuteRaw
	default:
		return false
	}
}

// LogAudit records an immutable audit log entry into SQLite with chained hashing.
func (s *RBACService) LogAudit(userID, username, clientIP, userAgent, action, resType, resID string, details any, status string, execTimeMS int) error {
	var prevHash string
	err := s.appDB.DB.QueryRow(`SELECT curr_hash FROM audit_logs ORDER BY id DESC LIMIT 1`).Scan(&prevHash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			prevHash = "0000000000000000000000000000000000000000000000000000000000000000"
		} else {
			return err
		}
	}

	logID := fmt.Sprintf("audit_%d", time.Now().UnixNano())
	now := time.Now().UTC()

	detailsBytes, _ := json.Marshal(details)
	detailsStr := string(detailsBytes)

	// Calculate SHA-256 chained hash
	payload := fmt.Sprintf("%s:%s:%s:%s:%s:%s:%s", logID, now.Format(time.RFC3339Nano), userID, action, resID, detailsStr, prevHash)
	sum := sha256.Sum256([]byte(payload))
	currHash := hex.EncodeToString(sum[:])

	var uID *string
	if userID != "" {
		uID = &userID
	}

	_, err = s.appDB.DB.Exec(`
INSERT INTO audit_logs (
	log_id, prev_hash, curr_hash, event_timestamp, user_id, username,
	client_ip, user_agent, action, resource_type, resource_id, details_json,
	status, execution_time_ms
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		logID, prevHash, currHash, now, uID, username, clientIP, userAgent,
		action, resType, resID, detailsStr, status, execTimeMS)
	return err
}
