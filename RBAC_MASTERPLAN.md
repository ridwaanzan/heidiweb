# MASTERPLAN: AUTHENTICATION, RBAC & ENTERPRISE SECURITY SYSTEM
## Web-Based Database Manager (Go Gin + TailwindCSS + HTMX + Alpine.js)

**Versi Dokumen:** 1.0.0  
**Tanggal:** 18 November 2026  
**Status:** Architecture Specification & Implementation Plan  
**Target File:** `RBAC_MASTERPLAN.md`

---

## 1. EXECUTIVE SUMMARY & ARSITEKTUR KEAMANAN

### 1.1 Latar Belakang & Tujuan
Aplikasi Database Manager berbasis web yang telah dibangun memiliki kapabilitas multi-driver (PostgreSQL, MySQL/MariaDB, Oracle, SQLite, MongoDB) dengan UI responsif. Namun, untuk digunakan pada lingkungan tim teknik, korporat, atau multi-pengguna, sistem memerlukan mekanisme **Identity & Access Management (IAM)** yang ketat:
1. Hanya pengguna terdaftar dan disetujui yang dapat mengakses aplikasi.
2. Setiap koneksi database memiliki kontrol akses terpisah (Prinsip *Least Privilege*).
3. Database produksi diproteksi dengan kontrol mutasi dan alur persetujuan.
4. Data sensitif (PII) dilindungi dengan penyamaran otomatis (*Dynamic Data Masking*).
5. Seluruh aktivitas terekam dalam log audit yang tidak dapat dimanipulasi (*Tamper-evident Audit Trail*).

### 1.2 Prinsip Desain Keamanan
```
+-----------------------------------------------------------------------------------+
|                               ZERO TRUST PERIMETER                                |
|                                                                                   |
|  [ Client Browser ]                                                               |
|         │                                                                         |
|         ▼ HTTPS                                                                   |
|  ┌─────────────────────────────────────────────────────────────────────────────┐  |
|  │ GIN HTTP SERVER (Reverse Proxy / TLS Termination)                           │  |
|  │                                                                             │  |
|  │  ┌───────────────────────────────────────────────────────────────────────┐  │  |
|  │  │ LAYER 1: Authentication & Session Engine                              │  │  |
|  │  │ - Secure HttpOnly Cookie / Cryptographic Session Hash                 │  │  |
|  │  │ - Argon2id Password Verification / MFA TOTP / OIDC SSO                │  │  |
|  │  └──────────────────────────────────┬────────────────────────────────────┘  │  |
|  │                                     │                                       │  |
|  │  ┌──────────────────────────────────▼────────────────────────────────────┐  │  |
|  │  │ LAYER 2: RBAC & Permission Enforcement Engine                         │  │  |
|  │  │ - System Role Verification (SuperAdmin, DBA, Dev, Analyst, Auditor)   │  │  |
|  │  │ - Connection ACL Evaluator (Entity: User / Role x Database Target)    │  │  |
|  │  └──────────────────────────────────┬────────────────────────────────────┘  │  |
|  │                                     │                                       │  |
|  │  ┌──────────────────────────────────▼────────────────────────────────────┐  │  |
|  │  │ LAYER 3: Query Governance & Guardrails Engine                         │  │  |
|  │  │ - AST Query Risk Analyzer (Cegah `DELETE`/`UPDATE` tanpa `WHERE`)     │  │  |
|  │  │ - Maker-Checker Approval Gatekeeper (Dual-Control mutasi Prod)       │  │  |
|  │  │ - Enforced Read-Only & Query Timeout Interceptor                      │  │  |
|  │  └──────────────────────────────────┬────────────────────────────────────┘  │  |
|  │                                     │                                       │  |
|  │  ┌──────────────────────────────────▼────────────────────────────────────┐  │  |
|  │  │ LAYER 4: Dynamic Data Masking (DDM) & DLP Export Watermark            │  │  |
|  │  │ - On-the-fly Regex & Column PII Scrubber (Credit Card, Email, NIK)    │  │  |
|  │  │ - Watermarked CSV/Excel Downloads (User Email, IP, Timestamp)        │  │  |
|  │  └──────────────────────────────────┬────────────────────────────────────┘  │  |
|  │                                     │                                       │  |
|  │  ┌──────────────────────────────────▼────────────────────────────────────┐  │  |
|  │  │ LAYER 5: Tamper-Evident Audit Ledger (SHA-256 Chained Log)            │  │  |
|  │  └───────────────────────────────────────────────────────────────────────┘  │  |
|  └─────────────────────────────────────┬───────────────────────────────────────┘  |
|                                        │                                          |
|         ▼ Encrypted DB Pool / SSH Tunnel                                          |
|  [ Target Databases: PostgreSQL / MySQL / Oracle / SQLite / MongoDB ]             |
+-----------------------------------------------------------------------------------+
```

---

## 2. DATABASE SCHEMA DESIGN (`app.db` - SQLite Internal)

Untuk mendukung otentikasi, otorisasi granular, dan audit, schema internal `app.db` diperluas dengan tabel-tabel berikut:

### 2.1 Schema DDL

```sql
-- 1. Users Table
CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,                       -- UUID v4
    email TEXT UNIQUE NOT NULL,                -- Work Email
    username TEXT UNIQUE NOT NULL,             -- Username login
    password_hash TEXT NOT NULL,               -- Argon2id / Bcrypt hash
    full_name TEXT NOT NULL,                   -- Display Name
    avatar_url TEXT DEFAULT '',                -- Profil picture URL
    status TEXT NOT NULL DEFAULT 'pending',    -- 'pending', 'active', 'suspended', 'rejected'
    is_superadmin BOOLEAN DEFAULT 0,           -- 1 = SuperAdmin (Bypass check)
    mfa_enabled BOOLEAN DEFAULT 0,             -- 1 = Requires TOTP
    mfa_secret TEXT DEFAULT '',                -- AES-256-GCM encrypted TOTP secret
    mfa_backup_codes TEXT DEFAULT '',          -- JSON array of hashed recovery codes
    failed_login_attempts INTEGER DEFAULT 0,   -- Rate-limit / Lockout tracking
    locked_until DATETIME DEFAULT NULL,        -- Account lockout timestamp
    last_login_at DATETIME DEFAULT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 2. System Roles Table
CREATE TABLE IF NOT EXISTS roles (
    id TEXT PRIMARY KEY,                       -- e.g. 'role_superadmin', 'role_dba', 'role_developer', 'role_analyst', 'role_auditor'
    name TEXT UNIQUE NOT NULL,                 -- Display Name
    slug TEXT UNIQUE NOT NULL,                 -- Identifier code
    description TEXT,
    is_system BOOLEAN DEFAULT 0,               -- 1 = System reserved, cannot be deleted
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 3. System Permissions Table
CREATE TABLE IF NOT EXISTS permissions (
    id TEXT PRIMARY KEY,                       -- e.g. 'perm_view_connections', 'perm_create_connection'
    code TEXT UNIQUE NOT NULL,                 -- 'connection:create', 'user:manage', 'query:execute_prod'
    category TEXT NOT NULL,                    -- 'system', 'connection', 'query', 'data_export', 'security'
    description TEXT NOT NULL
);

-- 4. Role to Permission Mapping
CREATE TABLE IF NOT EXISTS role_permissions (
    role_id TEXT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission_id TEXT NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
    PRIMARY KEY (role_id, permission_id)
);

-- 5. User to Role Mapping (Multi-role support)
CREATE TABLE IF NOT EXISTS user_roles (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id TEXT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    assigned_by TEXT REFERENCES users(id),
    assigned_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, role_id)
);

-- 6. User Sessions Table (Stateful Server Session with Fast Revocation)
CREATE TABLE IF NOT EXISTS user_sessions (
    id TEXT PRIMARY KEY,                       -- UUID v4
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_token_hash TEXT UNIQUE NOT NULL,   -- SHA-256 of raw cookie token
    ip_address TEXT,
    user_agent TEXT,
    is_mfa_verified BOOLEAN DEFAULT 0,         -- Intermediate session before 2FA check
    expires_at DATETIME NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    last_active_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 7. Connection ACLs (Access Control per Database Instance)
CREATE TABLE IF NOT EXISTS connection_acls (
    id TEXT PRIMARY KEY,
    connection_id TEXT NOT NULL REFERENCES saved_connections(id) ON DELETE CASCADE,
    grantee_type TEXT NOT NULL,                -- 'user' OR 'role'
    grantee_id TEXT NOT NULL,                  -- user_id or role_id
    can_view BOOLEAN DEFAULT 1,                -- Bisa melihat metadata & list tabel
    can_read BOOLEAN DEFAULT 1,                -- Bisa SELECT / find()
    can_write BOOLEAN DEFAULT 0,               -- Bisa INSERT / UPDATE / DELETE
    can_alter_ddl BOOLEAN DEFAULT 0,           -- Bisa CREATE / ALTER / DROP TABLE
    can_export BOOLEAN DEFAULT 0,              -- Bisa export CSV / Excel / JSON
    can_execute_raw BOOLEAN DEFAULT 0,         -- Bisa raw SQL editor tanpa guardrail
    max_row_limit INTEGER DEFAULT 1000,        -- Batasan limit query per eksekusi
    query_timeout_seconds INTEGER DEFAULT 30,  -- Batas max eksekusi query
    created_by TEXT REFERENCES users(id),
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (connection_id, grantee_type, grantee_id)
);

-- 8. Just-In-Time (JIT) / Break-Glass Access Grants (Inovasi 1)
CREATE TABLE IF NOT EXISTS access_requests (
    id TEXT PRIMARY KEY,
    ticket_reference TEXT,                     -- Nomor tiket Jira/ServiceNow/GitHub Issue
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    connection_id TEXT NOT NULL REFERENCES saved_connections(id) ON DELETE CASCADE,
    requested_privilege TEXT NOT NULL,         -- 'read_write', 'full_ddl', 'dba_admin'
    justification TEXT NOT NULL,               -- Alasan kebutuhan darurat / maintenance
    duration_minutes INTEGER NOT NULL,         -- Durasi akses (misal: 60 menit, 240 menit)
    status TEXT NOT NULL DEFAULT 'pending',    -- 'pending', 'approved', 'rejected', 'revoked', 'expired'
    approved_by TEXT REFERENCES users(id),
    approved_at DATETIME DEFAULT NULL,
    starts_at DATETIME DEFAULT NULL,
    expires_at DATETIME DEFAULT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 9. Maker-Checker Query Approval Table (Inovasi 2)
CREATE TABLE IF NOT EXISTS query_approvals (
    id TEXT PRIMARY KEY,
    request_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    connection_id TEXT NOT NULL REFERENCES saved_connections(id) ON DELETE CASCADE,
    sql_text TEXT NOT NULL,                    -- Query berbahaya (e.g. UPDATE tanpa WHERE atau DDL di Prod)
    query_hash TEXT NOT NULL,                  -- SHA-256 query
    risk_level TEXT NOT NULL,                  -- 'LOW', 'MEDIUM', 'HIGH', 'CRITICAL'
    risk_reason TEXT,                          -- Analisis parser (e.g. "DROP TABLE 'users' detected on PROD")
    status TEXT NOT NULL DEFAULT 'pending',    -- 'pending', 'approved', 'rejected', 'executed', 'expired'
    reviewed_by TEXT REFERENCES users(id),
    reviewed_at DATETIME DEFAULT NULL,
    executed_at DATETIME DEFAULT NULL,
    execution_result_json TEXT,                -- Ringkasan hasil / rows affected
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 10. Dynamic Data Masking (DDM) Rules (Inovasi 3)
CREATE TABLE IF NOT EXISTS data_masking_rules (
    id TEXT PRIMARY KEY,
    connection_id TEXT REFERENCES saved_connections(id) ON DELETE CASCADE, -- NULL = Global rule
    schema_pattern TEXT DEFAULT '*',           -- Wildcard atau nama spesifik
    table_pattern TEXT DEFAULT '*',            -- Wildcard atau nama spesifik
    column_pattern TEXT NOT NULL,              -- e.g. '*email*', '*card*', '*phone*', '*nik*'
    masking_type TEXT NOT NULL,                -- 'EMAIL', 'CREDIT_CARD', 'PHONE', 'HASH', 'NULLIFY', 'REDACT'
    exempt_roles TEXT DEFAULT '["role_superadmin","role_dba"]', -- JSON Array role yang melihat unmasked
    is_active BOOLEAN DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 11. Tamper-Evident Audit Ledger (Inovasi 5)
CREATE TABLE IF NOT EXISTS audit_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    log_id TEXT UNIQUE NOT NULL,               -- UUID
    prev_hash TEXT NOT NULL,                   -- SHA-256 dari baris log sebelumnya (Blockchain chain)
    curr_hash TEXT NOT NULL,                   -- SHA-256 (log_id + timestamp + user_id + action + prev_hash)
    event_timestamp DATETIME DEFAULT CURRENT_TIMESTAMP,
    user_id TEXT,                              -- NULL jika system event
    username TEXT,
    client_ip TEXT,
    user_agent TEXT,
    action TEXT NOT NULL,                      -- 'AUTH_LOGIN', 'QUERY_EXECUTE', 'EXPORT_DATA', 'ACL_MODIFY', etc.
    resource_type TEXT NOT NULL,               -- 'connection', 'table', 'user', 'query'
    resource_id TEXT,
    details_json TEXT,                         -- Metadata lengkap (query text, rows returned, error status)
    status TEXT NOT NULL,                      -- 'SUCCESS', 'DENIED', 'ERROR'
    execution_time_ms INTEGER DEFAULT 0
);
```

---

## 3. ROLE-BASED ACCESS CONTROL (RBAC) & PERMISSION MATRIX

### 3.1 Hierarki Standard Roles (Out-of-the-Box)

| Role Code | Role Name | Deskripsi Singkat | Target Pengguna |
| :--- | :--- | :--- | :--- |
| `role_superadmin` | **Super Administrator** | Akses mutlak ke seluruh sistem, manajemen user, role, setting global, dan audit log. | Lead Security & DevOps Lead |
| `role_dba` | **Database Administrator (DBA)** | Manajemen seluruh koneksi database, approval query berisiko, setting DDM, dan grant izin koneksi. | Tim Database Administrator |
| `role_developer` | **Developer / Engineer** | Akses baca-tulis penuh ke environment Dev/Staging, akses Read-Only terkontrol ke Production. | Software Engineer / QA |
| `role_analyst` | **Data Analyst / BI** | Hanya akses `SELECT` (Read-Only), export dibatasi rate-limit, kolom PII tersamar otomatis. | Data Analyst / Business Team |
| `role_auditor` | **Security / Compliance Auditor** | Read-Only ke Audit Logs, riwayat query, dan laporan kepatuhan. Tidak memiliki akses query data. | IT Auditor / Compliance Officer |

### 3.2 Permission Matrix Granular

| Permission Code | SuperAdmin | DBA | Developer | Data Analyst | Auditor |
| :--- | :---: | :---: | :---: | :---: | :---: |
| `system:manage_users` |  Ya |  Tidak |  Tidak |  Tidak |  Tidak |
| `system:manage_roles` |  Ya |  Tidak |  Tidak |  Tidak |  Tidak |
| `system:view_audit_logs`|  Ya |  Ya |  Tidak |  Tidak |  Ya |
| `system:verify_audit_chain`| Ya | Tidak | Tidak |  Tidak |  Ya |
| `connection:create` |  Ya |  Ya |  Tidak |  Tidak |  Tidak |
| `connection:edit_global` | Ya |  Ya |  Tidak |  Tidak |  Tidak |
| `connection:assign_acl` |  Ya |  Ya |  Tidak |  Tidak |  Tidak |
| `connection:request_jit` |  Ya |  Ya |  Ya |  Tidak |  Tidak |
| `query:execute_dev` |  Ya |  Ya |  Ya |  Ya (Read) |  Tidak |
| `query:execute_prod_read`| Ya |  Ya |  Ya |  Ya (Masked)|  Tidak |
| `query:execute_prod_write`| Ya | Ya |  Approval |  Tidak |  Tidak |
| `query:execute_ddl` |  Ya |  Ya |  Staging Only| Tidak |  Tidak |
| `query:approve_request` |  Ya |  Ya |  Tidak |  Tidak |  Tidak |
| `data:export_csv_excel` |  Ya |  Ya |  Ya |  Ya (Watermarked)| Tidak |
| `data:view_unmasked_pii`|  Ya |  Ya |  Tidak |  Tidak |  Tidak |

---

## 4. ARSITEKTUR OTENTIKASI (AUTHENTICATION ENGINE)

### 4.1 Alur Registrasi & Verifikasi
Secara default, aplikasi diatur ke mode **Enterprise Private**:
1. **Mode A - Admin Invite (Rekomendasi Enterprise):**
   - SuperAdmin mengundang user via email atau men-generate *One-Time Invitation Link*.
   - User mengklik link, mengatur kata sandi, dan langsung mendapatkan role default.
2. **Mode B - Self-Registration dengan Approval Gatekeeper:**
   - Pengguna mendaftar dengan formulir registrasi (`/register`).
   - Akun masuk ke status `status = 'pending'`.
   - SuperAdmin/Admin menerima notifikasi dan melakukan review (Approve / Reject) dari Dashboard Manajemen User.
   - User dengan status `pending` tidak dapat login sampai disetujui.

### 4.2 Standar Password Hashing
- Menggunakan algoritma **Argon2id** (pilihan standar OWASP terbaru):
  - Memory: `64 MB (65536 KB)`
  - Iterasi: `3 kali`
  - Paralelisme: `2 thread`
  - Salt: 16-byte cryptographically secure random bytes via `crypto/rand`.
- Alternatif fallback otomatis: **Bcrypt** (cost 12).
- Kebijakan Kompleksitas: Minimal 10 karakter, mengandung kombinasi huruf besar, kecil, angka, dan karakter khusus. Proteksi terhadap kamus password populer.

### 4.3 Session Management & Token Storage
- Menggunakan model **Cryptographic Session Token** berbasis HTTP Cookie:
  - Cookie Name: `__Secure-dbm-session`
  - Format Token: 64-character alphanumeric string yang dihasilkan oleh `crypto/rand`.
  - Database Storage: Hanya menyimpan `SHA-256(raw_token)` untuk mencegah pembajakan sesi jika database terekspos.
  - Cookie Flags: `HttpOnly; Secure; SameSite=Lax; Path=/`
  - Session Expiry: Inactivity timeout 30 menit (sliding window) dan Absolute timeout 12 jam.
  - Instant Revocation: Tombol "Logout dari Semua Perangkat" yang menghapus semua record pada `user_sessions`.

### 4.4 Multi-Factor Authentication (MFA / 2FA)
- Standar **RFC 6238 TOTP** (kompatibel dengan Google Authenticator, Microsoft Authenticator, Authy, 1Password).
- Secret dienkripsi di `app.db` menggunakan AES-256-GCM.
- Disediakan **8 Kode Pemulihan Sekali Pakai (Backup Codes)** yang di-hash menggunakan SHA-256 saat user mengaktifkan 2FA.

### 4.5 Single Sign-On (SSO / OIDC)
- Integrasi OAuth2 / OpenID Connect (OIDC) siap pasang untuk:
  - **Google Workspace** (Pembatasan domain perusahaan: misal `@company.com`).
  - **GitHub Enterprise / Org**.
  - **Keycloak / Okta / Azure AD** (Enterprise SAML/OIDC).
- Auto-provisioning akun baru via SSO dengan pemetaan grup LDAP/OIDC ke Role aplikasi.

---

## 5. FITUR INOVATIF UNGGULAN (SECURITY & VALUE-ADD)

### Inovasi 1: Just-In-Time (JIT) / Break-Glass Emergency Access
*Masalah Tradisional:* Memberikan akses permanen Write/Admin pada database produksi kepada developer menimbulkan risiko celah keamanan audit SOC2/ISO27001 dan insiden *human error*.  
*Solusi Inovatif:*
- Developer memiliki akses *Read-Only* secara default.
- Jika ada *bug* mendesak atau migrasi hotfix, developer mengajukan tiket **"Break-Glass Access"** selama **60 menit**.
- Form pengajuan mewajibkan: Tiket insiden (e.g. Jira `PROD-4091`), alasan teknis, dan level hak akses.
- DBA / Lead menerima notifikasi (Webhook Slack/Discord/Email) dan menekan **"Approve"**.
- Setelah 60 menit, hak akses secara otomatis terhapus tanpa intervensi manual.

### Inovasi 2: Dual-Control Maker-Checker Query Approval (Safe-Execution)
*Masalah Tradisional:* Perintah `UPDATE`, `DELETE`, atau DDL `ALTER/DROP` sering tidak sengaja tereksekusi pada database produksi.  
*Solusi Inovatif:*
- Koneksi dengan tag `PROD` dapat mengaktifkan opsi **"Enforce Maker-Checker"**.
- Ketika query terdeteksi memodifikasi data atau skema:
  1. Query tidak langsung dijalankan ke database target.
  2. Query masuk ke status `Pending Approval`.
  3. Lead Engineer atau DBA mereview SQL text, estimasi dampak, dan visualisasi baris terdampak.
  4. Begitu di-approve, query dieksekusi secara atomic dan hasilnya dilaporkan ke pemohon.

### Inovasi 3: Dynamic Data Masking (DDM) Engine On-the-Fly
*Masalah Tradisional:* Data Analyst butuh menganalisis data transaksi tapi tidak boleh melihat nomor kartu kredit, NIK, atau gaji pengguna.  
*Solusi Inovatif:*
- Mesin penyaring di *Application Layer* Go yang mencegat hasil `SELECT` sebelum di-render ke UI/HTMX.
- Aturan penyusupan berdasarkan nama kolom atau pola regex data:
  - Email: `j***@company.com`
  - Credit Card: `****-****-****-1234`
  - Phone: `+62-812-****-5678`
  - Salary / NIK: `[REDACTED]`
- Role dengan hak khusus (`role_superadmin`, `role_dba`) dapat membuka proteksi dengan input alasan audit log.

### Inovasi 4: Query Risk Analyzer & AI Safe-Guards (Anti-Disaster AST)
*Solusi Inovatif:*
- Parser AST SQL lokal (tanpa dependensi eksternal) yang memvalidasi syntax sebelum dieksekusi:
  - **Peringatan Kritis:** `UPDATE` atau `DELETE` tanpa klausa `WHERE`.
  - **Peringatan Bahaya:** `DROP DATABASE`, `DROP TABLE`, `TRUNCATE TABLE`.
  - **Peringatan Performa:** `SELECT *` pada tabel berukuran > 1 juta baris tanpa klausa `LIMIT`.
- UI menampilkan modal konfirmasi dengan pengetikan manual (e.g. *"Ketik 'CONFIRM DELETE' untuk melanjutkan"*).

### Inovasi 5: Tamper-Evident Cryptographic Audit Ledger
*Masalah Tradisional:* Audit log biasa rawan diedit oleh penyerang yang berhasil mendapatkan akses OS/SQLite.  
*Solusi Inovatif:*
- Setiap baris audit log memiliki field `prev_hash` dan `curr_hash`:
  $$\text{curr\_hash} = \text{SHA256}(\text{id} + \text{timestamp} + \text{user\_id} + \text{action} + \text{prev\_hash})$$
- Menyerupai struktur *cryptographic blockchain ledger*.
- Dilengkapi tombol verifikasi integritas: Tombol di dashboard auditor memindai seluruh baris audit log untuk mendeteksi apakah ada log yang dihapus, disisipkan, atau diubah.

### Inovasi 6: Anti Data-Leakage Protection (DLP) & Export Watermarking
*Solusi Inovatif:*
- Setiap file yang diexport (CSV, Excel, JSON):
  - Disematkan invisible & visible watermark: *"Exported by [user@email.com] on [2026-11-18 15:30 UTC] from IP [192.168.1.50]"*.
  - Rate-limit ketat: Maksimal 5 export per jam per user kecuali diizinkan SuperAdmin.
  - Setiap aktivitas export dicatat dengan hash konten file di audit log.

---

## 6. DETAIL STRUKTUR KODE GO & INTERFACES

### 6.1 Package Directory Layout
```
internal/
├── auth/                       # Modul Otentikasi
│   ├── password.go             # Implementasi Argon2id & Bcrypt
│   ├── session.go              # Session manager & cookie helpers
│   ├── totp.go                 # RFC 6238 TOTP generator & validator
│   └── oidc.go                 # OAuth2 / OIDC client provider
├── rbac/                       # Modul Otorisasi & Akses
│   ├── permissions.go          # Definisi konstanta hak akses & evaluasi
│   ├── policy_enforcer.go      # Evaluasi hak akses user x connection
│   └── context.go              # Helper penarik identity dari gin.Context
├── security/                   # Modul Proteksi Lanjut
│   ├── ddm.go                  # Dynamic Data Masking regex & rules
│   ├── query_analyzer.go       # SQL AST validator (Anti-Disaster)
│   ├── audit_chain.go          # Cryptographic chained audit logger
│   └── dlp_watermark.go        # CSV/Excel steganography & watermark
├── models/
│   ├── user.go                 # Struct User, Role, Permission
│   ├── acl.go                  # Struct ConnectionACL, AccessRequest
│   └── audit.go                # Struct AuditLog, QueryApproval
└── handlers/
    ├── auth_handler.go         # Login, Register, Logout, 2FA setup
    ├── user_admin_handler.go   # Admin UI untuk manage user & role
    ├── acl_handler.go          # UI untuk assign hak akses per koneksi
    ├── jit_handler.go          # Request & Approval Break-Glass
    └── audit_handler.go        # UI Viewer & Integrity Checker Audit
```

### 6.2 Definisi Type & Interface Utama

```go
// internal/models/user.go
package models

import "time"

type UserStatus string
const (
    StatusPending   UserStatus = "pending"
    StatusActive    UserStatus = "active"
    StatusSuspended UserStatus = "suspended"
)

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
    FailedLoginAttempts int        `json:"-"`
    LockedUntil         *time.Time `json:"-"`
    LastLoginAt         *time.Time `json:"last_login_at"`
    CreatedAt           time.Time  `json:"created_at"`
    UpdatedAt           time.Time  `json:"updated_at"`
    Roles               []Role     `json:"roles,omitempty"`
}

type Role struct {
    ID          string       `json:"id"`
    Name        string       `json:"name"`
    Slug        string       `json:"slug"`
    Description string       `json:"description"`
    IsSystem    bool         `json:"is_system"`
    Permissions []Permission `json:"permissions,omitempty"`
}

// internal/rbac/policy_enforcer.go
package rbac

import (
    "context"
    "database-manager/internal/models"
)

type PolicyEnforcer interface {
    // Memeriksa izin umum sistem
    HasPermission(ctx context.Context, userID string, permCode string) (bool, error)
    
    // Memeriksa izin spesifik pada koneksi database
    CanAccessConnection(ctx context.Context, userID string, connectionID string, action models.ActionType) (bool, models.ConnectionACL, error)
    
    // Memeriksa apakah koneksi memerlukan dual-approval query
    RequiresApproval(ctx context.Context, connectionID string, sqlQuery string) (bool, string, error)
}
```

---

## 7. ROADMAP PENGERJAAN (7 PHASES)

Setiap phase dirancang independen, terukur, dan dapat diverifikasi melalui automated tests.

```
┌──────────────┐     ┌──────────────┐     ┌──────────────┐     ┌──────────────┐
│   PHASE 1    │────>│   PHASE 2    │────>│   PHASE 3    │────>│   PHASE 4    │
│ Auth Core &  │     │ RBAC Engine &│     │Connection ACL│     │ Dynamic Data │
│ Session DB   │     │ Permissions  │     │& Safe-Guards │     │ Masking (DDM)│
└──────────────┘     └──────────────┘     └──────────────┘     └──────────────┘
                                                                       │
┌──────────────┐     ┌──────────────┐     ┌──────────────┐             │
│   PHASE 7    │<────│   PHASE 6    │<────│   PHASE 5    │<────────────┘
│ Tamper-Proof │     │ Enterprise   │     │ JIT Access & │
│ Audit & DLP  │     │ 2FA & SSO    │     │Maker-Checker │
└──────────────┘     └──────────────┘     └──────────────┘
```

---

### PHASE 1: Authentication Core & Secure Session Management
**Fokus:** Membangun fondasi otentikasi aman, penyimpanan kata sandi modern, dan UI Login/Register.

1. **Database Schema Setup:**
   - Eksekusi migrasi tabel `users` dan `user_sessions`.
   - Seed otomatis akun awal SuperAdmin saat sistem pertama kali dijalankan (jika belum ada user terdaftar).
2. **Password Security:**
   - Implementasi package `internal/auth/password.go` menggunakan `golang.org/x/crypto/argon2`.
   - Validator kompleksitas kata sandi (panjang minimum, entropi karakter).
3. **Session & Cookie Engine:**
   - Handler cookie `__Secure-dbm-session` dengan token CSPRNG 64 karakter.
   - Session store di SQLite dengan lookup berbasis `SHA-256(token)`.
   - Middleware `RequireAuth` untuk memproteksi semua route workspace dan API.
4. **UI & Templates:**
   - Halaman Login modern (`web/templates/pages/login.tmpl`) dengan TailwindCSS.
   - Halaman Registrasi (`web/templates/pages/register.tmpl`) dengan status feedback.
   - Indikator profil pengguna pada sidebar workspace dan tombol Logout.
5. **Kriteria Selesai Phase 1:**
   - Server tidak dapat diakses tanpa login.
   - User baru bisa mendaftar, SuperAdmin awal bisa login.
   - Sesi terhapus saat klik Logout.

---

### PHASE 2: RBAC Policy Engine & Role Management Dashboard
**Fokus:** Membangun matriks peran sistem dan antarmuka manajemen hak akses.

1. **Schema & Seeding:**
   - Migrasi tabel `roles`, `permissions`, `role_permissions`, dan `user_roles`.
   - Seed 5 peran sistem standar: `SuperAdmin`, `DBA`, `Developer`, `Data Analyst`, `Auditor`.
   - Seed daftar permission komprehensif.
2. **Middleware Otorisasi:**
   - `RequirePermission(permCode string)`: Middleware Gin yang memeriksa apakah user aktif memiliki izin yang sesuai.
   - Evaluasi multi-role (jika user memiliki >1 role, izin bersifat akumulatif).
3. **Admin User Management UI:**
   - Halaman `/admin/users` untuk melihat daftar pengguna, status pending, aktif, atau suspensi.
   - Aksi cepat Approve / Reject untuk pendaftaran pengguna baru.
   - Modal edit role penugasan pengguna.
4. **Admin Role Management UI:**
   - Halaman `/admin/roles` untuk melihat matriks izin dan konfigurasi custom role.
5. **Kriteria Selesai Phase 2:**
   - Route `/admin/*` hanya bisa dibuka oleh role `SuperAdmin`.
   - User non-admin yang mengakses rute admin mendapatkan respon `403 Forbidden` (HTMX modal alert).

---

### PHASE 3: Connection-Level ACL & Query Guardrails
**Fokus:** Mengunci koneksi database per pengguna/peran dan mencegah kesalahan eksekusi query fatal.

1. **Connection Access Matrix:**
   - Migrasi tabel `connection_acls`.
   - Modifikasi `ConnectionService`: User hanya dapat melihat dan membuka database yang telah di-grant kepadanya atau perannya.
   - Penandaan lingkungan database (*Environment Tagging*): `Development`, `Staging`, `Production`.
2. **Query Execution Guardrails:**
   - Parser query untuk mendeteksi tipe statement (`SELECT`, `INSERT`, `UPDATE`, `DELETE`, `DDL`).
   - Validasi hak akses: Jika koneksi di-grant *Read-Only*, query mutasi (`INSERT/UPDATE/DELETE`) langsung ditolak sebelum dikirim ke database.
3. **Anti-Disaster AST Protection:**
   - Mencegah eksekusi `DELETE` / `UPDATE` tanpa klausa `WHERE`.
   - Modal peringatan interaktif jika query mengandung perintah destruktif di environment Production.
4. **Koneksi ACL Management UI:**
   - Tab "Access Control" pada modal konfigurasi koneksi: Menentukan role atau user mana yang bisa Read, Write, atau DDL.
5. **Kriteria Selesai Phase 3:**
   - Pengguna dengan role Analyst tidak bisa mengeksekusi `DROP TABLE` atau `UPDATE`.
   - Query `DELETE FROM table;` tanpa `WHERE` diblokir oleh sistem dengan penjelasan error yang jelas.

---

### PHASE 4: Dynamic Data Masking (DDM) Engine
**Fokus:** Menyaring dan menyamarkan data sensitif (PII) secara otomatis pada hasil query.

1. **Engine Penyaring Data:**
   - Implementasi `internal/security/ddm.go`.
   - Detektor kolom otomatis berbasis heuristik & regex (email, nomor kartu, nomor telepon, gaji).
   - Strategi penyusupan:
     - `EMAIL`: `j****@gmail.com`
     - `CREDIT_CARD`: `****-****-****-9821`
     - `PHONE`: `+62-812-****-3321`
     - `REDACT`: `[PROTECTED PII]`
2. **Integrasi Data Grid & Query Result:**
   - Mencegat output hasil query pada `DatagridService` dan `QueryService`.
   - Jika role pengguna tidak masuk dalam daftar pengecualian (`exempt_roles`), data disamarkan sebelum diubah menjadi JSON/HTML.
3. **UI Manajemen Aturan DDM:**
   - Menu pengaturan di `/admin/masking`: Menambah pola kolom dan menentukan role yang dikecualikan.
4. **Kriteria Selesai Phase 4:**
   - Saat Data Analyst menjalankan `SELECT * FROM customers;`, kolom `email` dan `phone` tampil tersamar pada grid table.
   - Saat DBA menjalankan query yang sama, data tampil utuh (unmasked).

---

### PHASE 5: Just-In-Time (JIT) Break-Glass & Maker-Checker Workflow
**Fokus:** Menghadirkan alur persetujuan query berisiko dan akses darurat sementara.

1. **Fitur Just-In-Time (JIT) Access:**
   - Migrasi tabel `access_requests`.
   - Tombol "Minta Akses Sementara" pada koneksi database produksi.
   - Form input: No. Tiket, Alasan, Durasi (30, 60, 120 menit).
   - Dashboard Approval untuk DBA: tombol Approve / Reject sekali klik.
   - Background goroutine worker yang otomatis me-revoke hak akses ketika timer berakhir.
2. **Maker-Checker Query Approval:**
   - Migrasi tabel `query_approvals`.
   - Opsi koneksi: "Wajibkan Review untuk Mutasi Data".
   - Jika developer menjalankan `UPDATE` di production, query masuk ke antrean pending.
   - Notifikasi badge pada navigasi untuk DBA/Lead Reviewer.
   - Diff viewer SQL sebelum query dieksekusi.
3. **Kriteria Selesai Phase 5:**
   - Developer bisa mengajukan akses 30 menit; setelah di-approve oleh admin, developer bisa mengedit data.
   - Setelah 30 menit, hak akses kembali ke *Read-Only* secara otomatis.

---

### PHASE 6: Multi-Factor Authentication (2FA) & Enterprise SSO
**Fokus:** Mengamankan akun pengguna dengan faktor otentikasi kedua dan integrasi identitas korporat.

1. **MFA TOTP Implementation:**
   - Pembuatan QR-Code setup menggunakan standar TOTP (RFC 6238).
   - Verifikasi kode 6 digit saat login.
   - Penyediaan 8 kode darurat (*Emergency Recovery Codes*).
   - Enkripsi secret TOTP di database menggunakan AES-256-GCM.
2. **Single Sign-On (OIDC / OAuth2):**
   - Integrasi login Google Workspace dan GitHub.
   - Pemetaan email domain otomatis (misal: otomatis assign role Developer untuk domain internal kantor).
3. **Kriteria Selesai Phase 6:**
   - Pengguna dapat mengaktifkan 2FA dari halaman profil.
   - Login meminta verifikasi kode Authenticator jika 2FA aktif.

---

### PHASE 7: Tamper-Evident Audit Ledger & DLP Watermarking
**Fokus:** Kepatuhan audit regulasi (SOC2, ISO27001, GDPR) dan pencegahan kebocoran data.

1. **Cryptographic Chained Audit Logging:**
   - Setiap aksi (Login, Query, Edit ACL, Export Data) mencatat hash SHA-256 berantai yang merujuk pada hash log sebelumnya.
   - Background task pemverifikasi integritas (*Integrity Checker*) untuk mendeteksi manipulasi database.
2. **Audit Viewer UI:**
   - Halaman `/admin/audit` dengan filter tanggal, user, tipe aksi, dan status.
   - Detail modal riwayat query dan parameter eksekusi.
   - Tombol "Verify Audit Integrity" dengan indikator status hijau (*Verified Valid*) atau merah (*Tampered Detected*).
3. **Export Watermarking & DLP:**
   - Metadata pengguna dan timestamp disematkan ke dalam footer file CSV/Excel yang diunduh.
   - Rate limiting download untuk mencegah scraping massal database.
4. **Kriteria Selesai Phase 7:**
   - Seluruh eksekusi query terekam lengkap dengan durasi dan rows affected.
   - File ekspor memiliki jejak identitas pengunduh.

---

## 8. STRATEGI TESTING & VALIDASI

Setiap phase akan diuji dengan skenario:
1. **Unit Testing:**
   - Enkripsi/Dekripsi token & password hash Argon2id (`internal/auth`).
   - Logika evaluasi izin RBAC & ACL (`internal/rbac`).
   - Algoritma hashing berantai Audit Log (`internal/security/audit_chain.go`).
   - Regex masker data sensitif (`internal/security/ddm.go`).
2. **Integration Testing:**
   - Simulasi alur Login -> Eksekusi Query -> Validasi Audit Log.
   - Pengujian pembatasan hak akses (Simulasi user Analyst mencoba menjalankan query `DROP TABLE`).
   - Pengujian kedaluwarsa JIT Access secara otomatis.
3. **Security Penetration Testing Checks:**
   - Proteksi CSRF pada request form HTMX.
   - SQL Injection guard pada koneksi internal `app.db`.
   - Brute-force account lockout test.

---

## 9. RINGKASAN & LANGKAH SELANJUTNYA

Masterplan ini menyediakan fondasi keamanan kelas enterprise (*enterprise-grade*) yang siap diimplementasikan secara modular di atas aplikasi Database Manager yang sudah berjalan.

**Langkah Implementasi yang Direkomendasikan:**
1. Mulai pengerjaan dari **Phase 1** (Schema user, Argon2id, Session Engine, dan Login/Register UI).
2. Lanjutkan bertahap ke **Phase 2 & 3** untuk mengunci kontrol akses koneksi.
3. Terapkan fitur-fitur inovatif pada **Phase 4 sampai 7** sesuai kebutuhan lingkungan deployment.
