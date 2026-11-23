package models

import (
	"time"
)

type UserStatus string

const (
	StatusPending   UserStatus = "pending"
	StatusActive    UserStatus = "active"
	StatusSuspended UserStatus = "suspended"
	StatusRejected  UserStatus = "rejected"
)

// User represents an authenticated account stored in SQLite (app.db).
type User struct {
	ID                  string     `json:"id"`
	Email               string     `json:"email"`
	Username            string     `json:"username"`
	PasswordHash        string     `json:"-"`
	FullName            string     `json:"full_name"`
	AvatarURL           string     `json:"avatar_url"`
	Status              UserStatus `json:"status"`
	IsSuperAdmin        bool       `json:"is_superadmin"`
	MFAEnabled          bool       `json:"mfa_enabled"`
	MFASecret           string     `json:"-"`
	MFABackupCodes      string     `json:"-"`
	FailedLoginAttempts int        `json:"-"`
	LockedUntil         *time.Time `json:"locked_until,omitempty"`
	LastLoginAt         *time.Time `json:"last_login_at,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`

	Roles       []Role       `json:"roles,omitempty"`
	Permissions []Permission `json:"permissions,omitempty"`
}

// Role represents a system or custom RBAC role.
type Role struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Slug        string       `json:"slug"`
	Description string       `json:"description"`
	IsSystem    bool         `json:"is_system"`
	CreatedAt   time.Time    `json:"created_at"`
	Permissions []Permission `json:"permissions,omitempty"`
}

// Permission represents a discrete capability in the system.
type Permission struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Category    string `json:"category"`
	Description string `json:"description"`
}

// UserSession represents an active login session.
type UserSession struct {
	ID               string    `json:"id"`
	UserID           string    `json:"user_id"`
	SessionTokenHash string    `json:"-"`
	IPAddress        string    `json:"ip_address"`
	UserAgent        string    `json:"user_agent"`
	IsMFAVerified    bool      `json:"is_mfa_verified"`
	ExpiresAt        time.Time `json:"expires_at"`
	CreatedAt        time.Time `json:"created_at"`
	LastActiveAt     time.Time `json:"last_active_at"`

	User *User `json:"user,omitempty"`
}

// ConnectionACL represents granular permission for a user or role on a saved database connection.
type ConnectionACL struct {
	ID                  string    `json:"id"`
	ConnectionID        string    `json:"connection_id"`
	ConnectionName      string    `json:"connection_name,omitempty"`
	GranteeType         string    `json:"grantee_type"` // "user" or "role"
	GranteeID           string    `json:"grantee_id"`
	GranteeName         string    `json:"grantee_name,omitempty"`
	CanView             bool      `json:"can_view"`
	CanRead             bool      `json:"can_read"`
	CanWrite            bool      `json:"can_write"`
	CanAlterDDL         bool      `json:"can_alter_ddl"`
	CanExport           bool      `json:"can_export"`
	CanExecuteRaw       bool      `json:"can_execute_raw"`
	MaxRowLimit         int       `json:"max_row_limit"`
	QueryTimeoutSeconds int       `json:"query_timeout_seconds"`
	CreatedBy           string    `json:"created_by"`
	CreatedAt           time.Time `json:"created_at"`
}

// AccessRequest represents a Just-In-Time (JIT) temporary access request (Break-Glass).
type AccessRequest struct {
	ID                 string     `json:"id"`
	TicketReference    string     `json:"ticket_reference"`
	UserID             string     `json:"user_id"`
	ConnectionID       string     `json:"connection_id"`
	RequestedPrivilege string     `json:"requested_privilege"`
	Justification      string     `json:"justification"`
	DurationMinutes    int        `json:"duration_minutes"`
	Status             string     `json:"status"` // "pending", "approved", "rejected", "expired"
	ApprovedBy         *string    `json:"approved_by,omitempty"`
	ApprovedAt         *time.Time `json:"approved_at,omitempty"`
	StartsAt           *time.Time `json:"starts_at,omitempty"`
	ExpiresAt          *time.Time `json:"expires_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
}

// QueryApproval represents a query requiring Maker-Checker review before execution on Production.
type QueryApproval struct {
	ID                  string     `json:"id"`
	RequestUserID       string     `json:"request_user_id"`
	ConnectionID        string     `json:"connection_id"`
	SQLText             string     `json:"sql_text"`
	QueryHash           string     `json:"query_hash"`
	RiskLevel           string     `json:"risk_level"`
	RiskReason          string     `json:"risk_reason"`
	Status              string     `json:"status"` // "pending", "approved", "rejected", "executed"
	ReviewedBy          *string    `json:"reviewed_by,omitempty"`
	ReviewedAt          *time.Time `json:"reviewed_at,omitempty"`
	ExecutedAt          *time.Time `json:"executed_at,omitempty"`
	ExecutionResultJSON string     `json:"execution_result_json,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
}

// DataMaskingRule defines Dynamic Data Masking rules for sensitive columns.
type DataMaskingRule struct {
	ID            string    `json:"id"`
	ConnectionID  *string   `json:"connection_id,omitempty"`
	SchemaPattern string    `json:"schema_pattern"`
	TablePattern  string    `json:"table_pattern"`
	ColumnPattern string    `json:"column_pattern"`
	MaskingType   string    `json:"masking_type"` // "EMAIL", "CREDIT_CARD", "PHONE", "REDACT", "HASH"
	ExemptRoles   string    `json:"exempt_roles"` // JSON array of role slugs
	IsActive      bool      `json:"is_active"`
	CreatedAt     time.Time `json:"created_at"`
}

// AuditLog represents a tamper-evident audit entry stored in SQLite.
type AuditLog struct {
	ID              int64     `json:"id"`
	LogID           string    `json:"log_id"`
	PrevHash        string    `json:"prev_hash"`
	CurrHash        string    `json:"curr_hash"`
	EventTimestamp  time.Time `json:"event_timestamp"`
	UserID          *string   `json:"user_id,omitempty"`
	Username        string    `json:"username"`
	ClientIP        string    `json:"client_ip"`
	UserAgent       string    `json:"user_agent"`
	Action          string    `json:"action"`
	ResourceType    string    `json:"resource_type"`
	ResourceID      string    `json:"resource_id"`
	DetailsJSON     string    `json:"details_json"`
	Status          string    `json:"status"`
	ExecutionTimeMS int       `json:"execution_time_ms"`
}
