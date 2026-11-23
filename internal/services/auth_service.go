package services

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"database-manager/internal/auth"
	"database-manager/internal/database"
	"database-manager/internal/models"
)

var (
	ErrUserNotFound      = errors.New("pengguna tidak ditemukan")
	ErrUserInactive      = errors.New("akun belum diaktifkan atau menunggu persetujuan admin")
	ErrUserSuspended     = errors.New("akun ditangguhkan")
	ErrInvalidCreds      = errors.New("username/email atau password salah")
	ErrAccountLocked     = errors.New("akun terkunci sementara karena percobaan login gagal terlalu sering")
	ErrUserAlreadyExists = errors.New("username atau email sudah terdaftar")
	ErrSessionExpired    = errors.New("sesi telah kedaluwarsa")
)

type AuthService struct {
	appDB *database.AppDB
}

func NewAuthService(appDB *database.AppDB) *AuthService {
	return &AuthService{appDB: appDB}
}

// Register creates a new user account in SQLite.
func (s *AuthService) Register(email, username, password, fullName string) (*models.User, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	username = strings.TrimSpace(strings.ToLower(username))
	fullName = strings.TrimSpace(fullName)

	if email == "" || username == "" || fullName == "" {
		return nil, errors.New("semua field wajib diisi")
	}

	// Check if already exists in SQLite
	var existsCount int
	err := s.appDB.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE email = ? OR username = ?`, email, username).Scan(&existsCount)
	if err != nil {
		return nil, fmt.Errorf("check existing user: %w", err)
	}
	if existsCount > 0 {
		return nil, ErrUserAlreadyExists
	}

	hashedPassword, err := auth.HashPassword(password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	userID := fmt.Sprintf("usr_%d", time.Now().UnixNano())
	now := time.Now().UTC()

	// Default status is 'pending' unless it's the very first user (who becomes active SuperAdmin)
	status := models.StatusPending
	isSuperAdmin := false

	var totalUsers int
	_ = s.appDB.DB.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&totalUsers)
	if totalUsers == 0 {
		status = models.StatusActive
		isSuperAdmin = true
	}

	_, err = s.appDB.DB.Exec(`
INSERT INTO users (
	id, email, username, password_hash, full_name, avatar_url,
	status, is_superadmin, mfa_enabled, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, '', ?, ?, 0, ?, ?)`,
		userID, email, username, hashedPassword, fullName, string(status), isSuperAdmin, now, now)
	if err != nil {
		return nil, fmt.Errorf("insert user: %w", err)
	}

	// Assign default role (developer for normal users, superadmin for first user)
	defaultRole := "role_developer"
	if isSuperAdmin {
		defaultRole = "role_superadmin"
	}
	_, _ = s.appDB.DB.Exec(`INSERT OR IGNORE INTO user_roles (user_id, role_id, assigned_by, assigned_at) VALUES (?, ?, ?, ?)`,
		userID, defaultRole, userID, now)

	return &models.User{
		ID:           userID,
		Email:        email,
		Username:     username,
		FullName:     fullName,
		Status:       status,
		IsSuperAdmin: isSuperAdmin,
		CreatedAt:    now,
		UpdatedAt:    now,
	}, nil
}

// Authenticate verifies credentials and returns the User if valid.
func (s *AuthService) Authenticate(loginIdentifier, password string) (*models.User, error) {
	loginIdentifier = strings.TrimSpace(strings.ToLower(loginIdentifier))

	var u models.User
	var lockedUntil sql.NullTime
	var lastLoginAt sql.NullTime

	query := `
SELECT id, email, username, password_hash, full_name, avatar_url,
       status, is_superadmin, mfa_enabled, failed_login_attempts,
       locked_until, last_login_at, created_at, updated_at
FROM users
WHERE lower(email) = ? OR lower(username) = ?`

	err := s.appDB.DB.QueryRow(query, loginIdentifier, loginIdentifier).Scan(
		&u.ID, &u.Email, &u.Username, &u.PasswordHash, &u.FullName, &u.AvatarURL,
		&u.Status, &u.IsSuperAdmin, &u.MFAEnabled, &u.FailedLoginAttempts,
		&lockedUntil, &lastLoginAt, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrInvalidCreds
		}
		return nil, fmt.Errorf("query user: %w", err)
	}

	now := time.Now().UTC()
	if lockedUntil.Valid && lockedUntil.Time.After(now) {
		return nil, ErrAccountLocked
	}

	if u.Status == models.StatusPending {
		return nil, ErrUserInactive
	}
	if u.Status == models.StatusSuspended || u.Status == models.StatusRejected {
		return nil, ErrUserSuspended
	}

	valid, err := auth.VerifyPassword(password, u.PasswordHash)
	if err != nil || !valid {
		// Increment failed attempts
		newAttempts := u.FailedLoginAttempts + 1
		var lockTime *time.Time
		if newAttempts >= 5 {
			t := now.Add(15 * time.Minute)
			lockTime = &t
		}
		_, _ = s.appDB.DB.Exec(`UPDATE users SET failed_login_attempts = ?, locked_until = ?, updated_at = ? WHERE id = ?`,
			newAttempts, lockTime, now, u.ID)
		return nil, ErrInvalidCreds
	}

	// Reset failed attempts & update last login
	_, _ = s.appDB.DB.Exec(`UPDATE users SET failed_login_attempts = 0, locked_until = NULL, last_login_at = ?, updated_at = ? WHERE id = ?`,
		now, now, u.ID)
	u.LastLoginAt = &now

	// Fetch roles & permissions
	roles, perms, err := s.GetUserRolesAndPermissions(u.ID)
	if err == nil {
		u.Roles = roles
		u.Permissions = perms
	}

	return &u, nil
}

// CreateSession generates a new cryptographic session token and saves its hash into SQLite.
func (s *AuthService) CreateSession(userID, ipAddress, userAgent string, duration time.Duration) (string, *models.UserSession, error) {
	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		return "", nil, fmt.Errorf("generate random session bytes: %w", err)
	}
	rawToken := hex.EncodeToString(rawBytes)

	tokenHashBytes := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(tokenHashBytes[:])

	sessionID := fmt.Sprintf("sess_%d", time.Now().UnixNano())
	now := time.Now().UTC()
	expiresAt := now.Add(duration)

	_, err := s.appDB.DB.Exec(`
INSERT INTO user_sessions (
	id, user_id, session_token_hash, ip_address, user_agent, is_mfa_verified,
	expires_at, created_at, last_active_at
) VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?)`,
		sessionID, userID, tokenHash, ipAddress, userAgent, expiresAt, now, now)
	if err != nil {
		return "", nil, fmt.Errorf("insert session: %w", err)
	}

	session := &models.UserSession{
		ID:               sessionID,
		UserID:           userID,
		SessionTokenHash: tokenHash,
		IPAddress:        ipAddress,
		UserAgent:        userAgent,
		IsMFAVerified:    true,
		ExpiresAt:        expiresAt,
		CreatedAt:        now,
		LastActiveAt:     now,
	}

	return rawToken, session, nil
}

// ValidateSession verifies a raw cookie token against SQLite session table.
func (s *AuthService) ValidateSession(rawToken string) (*models.User, *models.UserSession, error) {
	if strings.TrimSpace(rawToken) == "" {
		return nil, nil, errors.New("empty session token")
	}

	tokenHashBytes := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(tokenHashBytes[:])

	var sess models.UserSession
	var u models.User
	var lockedUntil sql.NullTime
	var lastLoginAt sql.NullTime

	query := `
SELECT s.id, s.user_id, s.session_token_hash, s.ip_address, s.user_agent, s.is_mfa_verified,
       s.expires_at, s.created_at, s.last_active_at,
       u.id, u.email, u.username, u.full_name, u.avatar_url, u.status, u.is_superadmin,
       u.mfa_enabled, u.failed_login_attempts, u.locked_until, u.last_login_at, u.created_at, u.updated_at
FROM user_sessions s
JOIN users u ON u.id = s.user_id
WHERE s.session_token_hash = ?`

	err := s.appDB.DB.QueryRow(query, tokenHash).Scan(
		&sess.ID, &sess.UserID, &sess.SessionTokenHash, &sess.IPAddress, &sess.UserAgent, &sess.IsMFAVerified,
		&sess.ExpiresAt, &sess.CreatedAt, &sess.LastActiveAt,
		&u.ID, &u.Email, &u.Username, &u.FullName, &u.AvatarURL, &u.Status, &u.IsSuperAdmin,
		&u.MFAEnabled, &u.FailedLoginAttempts, &lockedUntil, &lastLoginAt, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrSessionExpired
		}
		return nil, nil, fmt.Errorf("query session: %w", err)
	}

	now := time.Now().UTC()
	if sess.ExpiresAt.Before(now) {
		_ = s.RevokeSession(rawToken)
		return nil, nil, ErrSessionExpired
	}

	if u.Status != models.StatusActive {
		return nil, nil, ErrUserSuspended
	}

	// Update last active
	_, _ = s.appDB.DB.Exec(`UPDATE user_sessions SET last_active_at = ? WHERE id = ?`, now, sess.ID)
	sess.LastActiveAt = now

	// Fetch roles & permissions
	roles, perms, err := s.GetUserRolesAndPermissions(u.ID)
	if err == nil {
		u.Roles = roles
		u.Permissions = perms
	}
	sess.User = &u

	return &u, &sess, nil
}

// RevokeSession removes a session from SQLite.
func (s *AuthService) RevokeSession(rawToken string) error {
	tokenHashBytes := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(tokenHashBytes[:])
	_, err := s.appDB.DB.Exec(`DELETE FROM user_sessions WHERE session_token_hash = ?`, tokenHash)
	return err
}

// RevokeAllUserSessions logs out a user from all devices.
func (s *AuthService) RevokeAllUserSessions(userID string) error {
	_, err := s.appDB.DB.Exec(`DELETE FROM user_sessions WHERE user_id = ?`, userID)
	return err
}

// GetUserRolesAndPermissions fetches all assigned roles and active permissions for a user from SQLite.
func (s *AuthService) GetUserRolesAndPermissions(userID string) ([]models.Role, []models.Permission, error) {
	roleRows, err := s.appDB.DB.Query(`
SELECT r.id, r.name, r.slug, r.description, r.is_system, r.created_at
FROM roles r
JOIN user_roles ur ON ur.role_id = r.id
WHERE ur.user_id = ?`, userID)
	if err != nil {
		return nil, nil, err
	}
	defer roleRows.Close()

	var roles []models.Role
	roleIDs := make([]string, 0)
	for roleRows.Next() {
		var r models.Role
		if err := roleRows.Scan(&r.ID, &r.Name, &r.Slug, &r.Description, &r.IsSystem, &r.CreatedAt); err != nil {
			return nil, nil, err
		}
		roles = append(roles, r)
		roleIDs = append(roleIDs, r.ID)
	}

	permMap := make(map[string]models.Permission)
	for _, rid := range roleIDs {
		pRows, err := s.appDB.DB.Query(`
SELECT p.id, p.code, p.category, p.description
FROM permissions p
JOIN role_permissions rp ON rp.permission_id = p.id
WHERE rp.role_id = ?`, rid)
		if err != nil {
			continue
		}
		for pRows.Next() {
			var p models.Permission
			if err := pRows.Scan(&p.ID, &p.Code, &p.Category, &p.Description); err == nil {
				permMap[p.Code] = p
			}
		}
		pRows.Close()
	}

	perms := make([]models.Permission, 0, len(permMap))
	for _, p := range permMap {
		perms = append(perms, p)
	}

	return roles, perms, nil
}
