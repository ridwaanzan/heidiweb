package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"database-manager/internal/middleware"
	"database-manager/internal/models"
	"database-manager/internal/services"

	"github.com/gin-gonic/gin"
)

type AdminHandler struct {
	rbacSvc *services.RBACService
	connSvc *services.ConnectionService
}

func NewAdminHandler(rbacSvc *services.RBACService, connSvc *services.ConnectionService) *AdminHandler {
	return &AdminHandler{
		rbacSvc: rbacSvc,
		connSvc: connSvc,
	}
}

// Index redirects to /admin/users.
func (h *AdminHandler) Index(c *gin.Context) {
	c.Redirect(http.StatusFound, "/admin/users")
}

// UsersPage displays the User Manager dashboard tab.
func (h *AdminHandler) UsersPage(c *gin.Context) {
	users, err := h.rbacSvc.ListUsers()
	if err != nil {
		c.String(http.StatusInternalServerError, "Gagal memuat data pengguna: %v", err)
		return
	}

	roles, err := h.rbacSvc.ListRoles()
	if err != nil {
		c.String(http.StatusInternalServerError, "Gagal memuat roles: %v", err)
		return
	}

	RenderHTML(c, http.StatusOK, "admin_users.tmpl", gin.H{
		"Title":       "User Manager — HeidiWeb Admin",
		"ActiveTab":   "users",
		"ActiveNav":   "users",
		"CurrentUser": middleware.GetCurrentUser(c),
		"Users":       users,
		"Roles":       roles,
		"Error":       c.Query("error"),
		"Message":     c.Query("msg"),
	})
}

// CreateUser handles direct user creation by an administrator.
func (h *AdminHandler) CreateUser(c *gin.Context) {
	currentUser := middleware.GetCurrentUser(c)
	email := strings.TrimSpace(c.PostForm("email"))
	username := strings.TrimSpace(c.PostForm("username"))
	fullName := strings.TrimSpace(c.PostForm("full_name"))
	password := c.PostForm("password")
	isSuperAdmin := c.PostForm("is_superadmin") == "1" || c.PostForm("is_superadmin") == "true"
	roleIDs := c.PostFormArray("roles[]")

	newUser, err := h.rbacSvc.CreateUser(email, username, password, fullName, roleIDs, isSuperAdmin)
	if err != nil {
		c.Redirect(http.StatusFound, "/admin/users?error="+err.Error())
		return
	}

	_ = h.rbacSvc.LogAudit(currentUser.ID, currentUser.Username, c.ClientIP(), c.Request.UserAgent(),
		"ADMIN_CREATE_USER", "user", newUser.ID, map[string]any{"username": newUser.Username, "roles": roleIDs}, "SUCCESS", 0)

	c.Redirect(http.StatusFound, "/admin/users?msg=Pengguna+berhasil+dibuat")
}

// UpdateUserStatus updates user status (active, suspended, rejected).
func (h *AdminHandler) UpdateUserStatus(c *gin.Context) {
	currentUser := middleware.GetCurrentUser(c)
	userID := c.Param("id")
	newStatus := models.UserStatus(c.PostForm("status"))

	if userID == currentUser.ID && newStatus != models.StatusActive {
		c.Redirect(http.StatusFound, "/admin/users?error=Tidak+dapat+mengubah+status+akun+Anda+sendiri")
		return
	}

	err := h.rbacSvc.UpdateUserStatus(userID, newStatus)
	if err != nil {
		c.Redirect(http.StatusFound, "/admin/users?error="+err.Error())
		return
	}

	_ = h.rbacSvc.LogAudit(currentUser.ID, currentUser.Username, c.ClientIP(), c.Request.UserAgent(),
		"ADMIN_UPDATE_STATUS", "user", userID, map[string]string{"new_status": string(newStatus)}, "SUCCESS", 0)

	c.Redirect(http.StatusFound, "/admin/users?msg=Status+pengguna+berhasil+diperbarui")
}

// UpdateUserRoles assigns or updates roles for a user.
func (h *AdminHandler) UpdateUserRoles(c *gin.Context) {
	currentUser := middleware.GetCurrentUser(c)
	userID := c.Param("id")
	roleIDs := c.PostFormArray("roles[]")

	err := h.rbacSvc.UpdateUserRoles(userID, roleIDs, currentUser.ID)
	if err != nil {
		c.Redirect(http.StatusFound, "/admin/users?error="+err.Error())
		return
	}

	_ = h.rbacSvc.LogAudit(currentUser.ID, currentUser.Username, c.ClientIP(), c.Request.UserAgent(),
		"ADMIN_UPDATE_USER_ROLES", "user", userID, map[string]any{"roles": roleIDs}, "SUCCESS", 0)

	c.Redirect(http.StatusFound, "/admin/users?msg=Peran+pengguna+berhasil+disimpan")
}

// ResetUserPassword resets a user's password.
func (h *AdminHandler) ResetUserPassword(c *gin.Context) {
	currentUser := middleware.GetCurrentUser(c)
	userID := c.Param("id")
	newPass := c.PostForm("new_password")

	err := h.rbacSvc.ResetUserPassword(userID, newPass)
	if err != nil {
		c.Redirect(http.StatusFound, "/admin/users?error="+err.Error())
		return
	}

	_ = h.rbacSvc.LogAudit(currentUser.ID, currentUser.Username, c.ClientIP(), c.Request.UserAgent(),
		"ADMIN_RESET_PASSWORD", "user", userID, map[string]string{"action": "password_reset"}, "SUCCESS", 0)

	c.Redirect(http.StatusFound, "/admin/users?msg=Kata+sandi+pengguna+berhasil+diperbarui")
}

// DeleteUser permanently deletes a user account.
func (h *AdminHandler) DeleteUser(c *gin.Context) {
	currentUser := middleware.GetCurrentUser(c)
	userID := c.Param("id")

	err := h.rbacSvc.DeleteUser(userID, currentUser.ID)
	if err != nil {
		c.Redirect(http.StatusFound, "/admin/users?error="+err.Error())
		return
	}

	_ = h.rbacSvc.LogAudit(currentUser.ID, currentUser.Username, c.ClientIP(), c.Request.UserAgent(),
		"ADMIN_DELETE_USER", "user", userID, map[string]string{"deleted_user_id": userID}, "SUCCESS", 0)

	c.Redirect(http.StatusFound, "/admin/users?msg=Pengguna+berhasil+dihapus")
}

// RolesPage renders the Roles & Permissions matrix page.
func (h *AdminHandler) RolesPage(c *gin.Context) {
	roles, err := h.rbacSvc.ListRoles()
	if err != nil {
		c.String(http.StatusInternalServerError, "Gagal memuat roles: %v", err)
		return
	}

	perms, err := h.rbacSvc.ListPermissions()
	if err != nil {
		c.String(http.StatusInternalServerError, "Gagal memuat permissions: %v", err)
		return
	}

	RenderHTML(c, http.StatusOK, "admin_roles.tmpl", gin.H{
		"Title":       "Roles & RBAC Matrix — HeidiWeb Admin",
		"ActiveTab":   "roles",
		"ActiveNav":   "roles",
		"CurrentUser": middleware.GetCurrentUser(c),
		"Roles":       roles,
		"Permissions": perms,
		"Error":       c.Query("error"),
		"Message":     c.Query("msg"),
	})
}

// CreateRole creates a new custom role.
func (h *AdminHandler) CreateRole(c *gin.Context) {
	currentUser := middleware.GetCurrentUser(c)
	name := strings.TrimSpace(c.PostForm("name"))
	slug := strings.TrimSpace(c.PostForm("slug"))
	desc := strings.TrimSpace(c.PostForm("description"))
	permIDs := c.PostFormArray("permissions[]")

	newRole, err := h.rbacSvc.CreateRole(name, slug, desc, permIDs)
	if err != nil {
		c.Redirect(http.StatusFound, "/admin/roles?error="+err.Error())
		return
	}

	_ = h.rbacSvc.LogAudit(currentUser.ID, currentUser.Username, c.ClientIP(), c.Request.UserAgent(),
		"ADMIN_CREATE_ROLE", "role", newRole.ID, map[string]any{"slug": newRole.Slug, "perms": permIDs}, "SUCCESS", 0)

	c.Redirect(http.StatusFound, "/admin/roles?msg=Peran+baru+berhasil+dibuat")
}

// UpdateRolePermissions updates the permission checklist for a role.
func (h *AdminHandler) UpdateRolePermissions(c *gin.Context) {
	currentUser := middleware.GetCurrentUser(c)
	roleID := c.Param("id")
	permIDs := c.PostFormArray("permissions[]")

	err := h.rbacSvc.UpdateRolePermissions(roleID, permIDs)
	if err != nil {
		c.Redirect(http.StatusFound, "/admin/roles?error="+err.Error())
		return
	}

	_ = h.rbacSvc.LogAudit(currentUser.ID, currentUser.Username, c.ClientIP(), c.Request.UserAgent(),
		"ADMIN_UPDATE_ROLE_PERMS", "role", roleID, map[string]any{"perms": permIDs}, "SUCCESS", 0)

	c.Redirect(http.StatusFound, "/admin/roles?msg=Hak+akses+peran+berhasil+diperbarui")
}

// DeleteRole removes a custom role.
func (h *AdminHandler) DeleteRole(c *gin.Context) {
	currentUser := middleware.GetCurrentUser(c)
	roleID := c.Param("id")

	err := h.rbacSvc.DeleteRole(roleID)
	if err != nil {
		c.Redirect(http.StatusFound, "/admin/roles?error="+err.Error())
		return
	}

	_ = h.rbacSvc.LogAudit(currentUser.ID, currentUser.Username, c.ClientIP(), c.Request.UserAgent(),
		"ADMIN_DELETE_ROLE", "role", roleID, map[string]string{"deleted_role_id": roleID}, "SUCCESS", 0)

	c.Redirect(http.StatusFound, "/admin/roles?msg=Peran+berhasil+dihapus")
}

// AccessRightsPage renders the Connection ACL dashboard tab.
func (h *AdminHandler) AccessRightsPage(c *gin.Context) {
	acls, err := h.rbacSvc.ListConnectionACLs()
	if err != nil {
		c.String(http.StatusInternalServerError, "Gagal memuat aturan akses koneksi: %v", err)
		return
	}

	conns, _ := h.connSvc.ListAll(nil)
	roles, _ := h.rbacSvc.ListRoles()
	users, _ := h.rbacSvc.ListUsers()

	RenderHTML(c, http.StatusOK, "admin_access_rights.tmpl", gin.H{
		"Title":       "Connection Access Rights — HeidiWeb Admin",
		"ActiveTab":   "access",
		"ActiveNav":   "access",
		"CurrentUser": middleware.GetCurrentUser(c),
		"ACLs":        acls,
		"Connections": conns,
		"Roles":       roles,
		"Users":       users,
		"Error":       c.Query("error"),
		"Message":     c.Query("msg"),
	})
}

// SaveAccessRight creates or updates an access rule for a connection.
func (h *AdminHandler) SaveAccessRight(c *gin.Context) {
	currentUser := middleware.GetCurrentUser(c)
	maxRow, _ := strconv.Atoi(c.DefaultPostForm("max_row_limit", "1000"))
	timeout, _ := strconv.Atoi(c.DefaultPostForm("query_timeout_seconds", "30"))

	acl := models.ConnectionACL{
		ID:                  strings.TrimSpace(c.PostForm("id")),
		ConnectionID:        strings.TrimSpace(c.PostForm("connection_id")),
		GranteeType:         strings.TrimSpace(c.PostForm("grantee_type")),
		GranteeID:           strings.TrimSpace(c.PostForm("grantee_id")),
		CanView:             c.PostForm("can_view") == "1" || c.PostForm("can_view") == "true",
		CanRead:             c.PostForm("can_read") == "1" || c.PostForm("can_read") == "true",
		CanWrite:            c.PostForm("can_write") == "1" || c.PostForm("can_write") == "true",
		CanAlterDDL:         c.PostForm("can_alter_ddl") == "1" || c.PostForm("can_alter_ddl") == "true",
		CanExport:           c.PostForm("can_export") == "1" || c.PostForm("can_export") == "true",
		CanExecuteRaw:       c.PostForm("can_execute_raw") == "1" || c.PostForm("can_execute_raw") == "true",
		MaxRowLimit:         maxRow,
		QueryTimeoutSeconds: timeout,
	}

	err := h.rbacSvc.SaveConnectionACL(acl, currentUser.ID)
	if err != nil {
		c.Redirect(http.StatusFound, "/admin/access-rights?error="+err.Error())
		return
	}

	_ = h.rbacSvc.LogAudit(currentUser.ID, currentUser.Username, c.ClientIP(), c.Request.UserAgent(),
		"ADMIN_SAVE_ACL", "connection_acl", acl.ConnectionID, map[string]any{"grantee": acl.GranteeID, "type": acl.GranteeType}, "SUCCESS", 0)

	c.Redirect(http.StatusFound, "/admin/access-rights?msg=Aturan+hak+akses+koneksi+berhasil+disimpan")
}

// DeleteAccessRight removes an access rule.
func (h *AdminHandler) DeleteAccessRight(c *gin.Context) {
	currentUser := middleware.GetCurrentUser(c)
	aclID := c.Param("id")

	err := h.rbacSvc.DeleteConnectionACL(aclID)
	if err != nil {
		c.Redirect(http.StatusFound, "/admin/access-rights?error="+err.Error())
		return
	}

	_ = h.rbacSvc.LogAudit(currentUser.ID, currentUser.Username, c.ClientIP(), c.Request.UserAgent(),
		"ADMIN_DELETE_ACL", "connection_acl", aclID, map[string]string{"deleted_acl_id": aclID}, "SUCCESS", 0)

	c.Redirect(http.StatusFound, "/admin/access-rights?msg=Aturan+hak+akses+berhasil+dihapus")
}

// AuditLogsPage displays the tamper-evident audit logs.
func (h *AdminHandler) AuditLogsPage(c *gin.Context) {
	logs, err := h.rbacSvc.ListAuditLogs(100)
	if err != nil {
		c.String(http.StatusInternalServerError, "Gagal memuat audit log: %v", err)
		return
	}

	RenderHTML(c, http.StatusOK, "admin_audit_logs.tmpl", gin.H{
		"Title":       "Security Audit Logs — HeidiWeb Admin",
		"ActiveTab":   "audit",
		"ActiveNav":   "audit",
		"CurrentUser": middleware.GetCurrentUser(c),
		"AuditLogs":   logs,
		"Error":       c.Query("error"),
		"Message":     c.Query("msg"),
	})
}
