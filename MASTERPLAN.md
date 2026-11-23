# Masterplan: Web-Based Database Manager (HeidiSQL Web Alternative)

Dokumen ini merupakan cetak biru (*masterplan*) arsitektur, spesifikasi fitur, desain teknis, dan tahapan pengerjaan (*roadmap*) untuk pembangunan aplikasi **Web-Based Database Manager** (serupa dengan HeidiSQL / DBeaver / TablePlus dalam bentuk aplikasi web modern).

---

## 1. Visi & Gambaran Umum Proyek

Membangun aplikasi manajemen database berbasis web yang **ringan, cepat, interaktif, dan dapat di-deploy sebagai single binary** untuk mengelola database **Relational (RDBMS)** maupun **Document/NoSQL** dalam satu antarmuka terpadu bergaya desktop (HeidiSQL-like UX).

### Tech Stack Utama
- **Backend Language**: Go (Golang 1.23+)
- **Web Framework**: Gin Web Framework (`github.com/gin-gonic/gin`)
- **Frontend Templating**: Go `html/template` dengan file ekstensi `.tmpl`
- **Styling & UI**: TailwindCSS (kompilasi ke static CSS)
- **Frontend Interactivity**:
  - **HTMX** (untuk partial HTML/`.tmpl` rendering, navigasi tree, tab, dan tabel tanpa full-page reload)
  - **Alpine.js** (untuk state UI ringan di sisi klien: modal, dropdown, inline cell editing, splitter panel)
  - **CodeMirror 6** (untuk SQL Editor & JSON/MongoDB Query Console dengan syntax highlighting dan autocomplete)
- **Internal App Database**: SQLite (`modernc.org/sqlite` — Pure Go) untuk menyimpan daftar sesi koneksi (terenkripsi), riwayat query, snippet, dan preferensi pengguna.
- **Asset Bundling**: Go `embed.FS` untuk menyatukan seluruh file `.tmpl` dan aset statis ke dalam satu executable binary.

### Database yang Didukung
| Database | Kategori | Go Driver yang Digunakan | Catatan Implementasi |
| :--- | :--- | :--- | :--- |
| **PostgreSQL** | RDBMS | `github.com/jackc/pgx/v5/stdlib` | Mendukung multi-schema (`public`, dll), JSONB, Array, Enum, Materialized Views. |
| **MariaDB / MySQL** | RDBMS | `github.com/go-sql-driver/mysql` | Kompatibel penuh untuk MySQL 5.7/8.0+ dan MariaDB 10/11+. |
| **OracleDB** | RDBMS | `github.com/sijms/go-ora/v2` | **Pure Go driver** (tanpa perlu instalasi Oracle Instant Client / CGO). Mendukung Service Name, SID, dan TNS. |
| **SQLite** | RDBMS | `modernc.org/sqlite` | **Pure Go driver** (tanpa CGO). Mendukung manajemen file `.db` / `.sqlite` lokal di server. |
| **MongoDB** | NoSQL (Document) | `go.mongodb.org/mongo-driver` | Mendukung BSON, `ObjectId`, Dynamic Schema Sampling, Filter Query, dan Aggregation Pipeline. |

---

## 2. Arsitektur Sistem & Pola Desain

Untuk menyatukan 4 database relasional (dengan dialek SQL berbeda) dan 1 database NoSQL (berbasis dokumen JSON/BSON), sistem menggunakan **Unified Driver Adapter Pattern**.

```
+-----------------------------------------------------------------------+
|                   Browser UI (.tmpl + TailwindCSS)                    |
|   [Session Manager]  [Sidebar Tree]  [Data Grid]  [Query Console]     |
+-----------------------------------+-----------------------------------+
                                    | HTTP / HTMX Partial Requests
                                    v
+-----------------------------------------------------------------------+
|                        Gin HTTP Router & Handlers                     |
|    Auth/Session Middleware | HTML (.tmpl) Renderer | JSON/Export API  |
+-----------------------------------+-----------------------------------+
                                    |
                                    v
+-----------------------------------------------------------------------+
|                       Core Services & Pool Manager                    |
|  - ConnectionPoolManager (Active DB Sessions, Idle Timeout, SSH)      |
|  - CredentialVault (AES-256-GCM Encryption for Saved Passwords)       |
|  - QueryHistory & Snippet Service (Internal SQLite Storage)           |
+-----------------------------------+-----------------------------------+
                                    |
                    +---------------+---------------+
                    |                               |
                    v                               v
     +------------------------------+  +------------------------------+
     |   RelationalDriver Contract  |  |    DocumentDriver Contract   |
     |  (Dialect & SQL Introspector)|  |  (BSON & Collection Engine)  |
     +--------------+---------------+  +--------------+---------------+
                    |                                 |
      +---------+---+---+---------+                   |
      |         |       |         |                   |
      v         v       v         v                   v
  [Postgres] [MySQL] [Oracle] [SQLite]            [MongoDB]
```

### 2.1. Kontrak Abstraksi Driver (`internal/drivers`)

1. **`BaseDriver` (Semua Database)**
   - `Connect(ctx, config) error` & `Close() error`
   - `Ping(ctx) error`
   - `GetServerInfo(ctx) (*ServerInfo, error)` (Versi server, uptime, active connections/processes, server variables)
   - `ListDatabases(ctx) ([]DatabaseItem, error)`

2. **`RelationalDriver` (PostgreSQL, MySQL/MariaDB, OracleDB, SQLite)**
   - `ListSchemas(ctx, dbName) ([]string, error)` *(khusus Postgres & Oracle; MySQL menggunakan database=schema; SQLite menggunakan `main`)*
   - `ListTables(ctx, dbName, schema) ([]TableSummary, error)` *(Nama, Engine, Rows, Data Size, Index Size, Collation, Comment)*
   - `ListViews(ctx, dbName, schema) ([]ViewSummary, error)`
   - `ListRoutines(ctx, dbName, schema) ([]RoutineSummary, error)` *(Procedures & Functions)*
   - `ListTriggers(ctx, dbName, schema) ([]TriggerSummary, error)`
   - `GetTableStructure(ctx, dbName, schema, table) (*TableStructure, error)` *(Columns, Primary Key, Foreign Keys, Indexes, Check Constraints)*
   - `GetTableDDL(ctx, dbName, schema, table) (string, error)` *(SHOW CREATE TABLE / rekonstruksi DDL)*
   - `FetchTableData(ctx, params DataFetchParams) (*DataGridResult, error)` *(Pagination, Multi-Sort, Quick Filter)*
   - `InsertRow(ctx, mutation RowMutation) error`
   - `UpdateCellOrRow(ctx, mutation RowMutation) error`
   - `DeleteRows(ctx, pkValues []map[string]any) (int64, error)`
   - `AlterTable(ctx, diff TableDiff) ([]string, error)` *(Preview SQL & Execute DDL)*
   - `ExecuteSQL(ctx, query string, maxRows int) (*QueryExecutionResult, error)`
   - `QuoteIdentifier(ident string) string` *(MySQL: `` `col` ``, Postgres/Oracle/SQLite: `"col"`)*

3. **`DocumentDriver` (MongoDB)**
   - `ListCollections(ctx, dbName) ([]CollectionSummary, error)` *(Nama, Document Count, Storage Size, Avg Obj Size, Indexes Count)*
   - `InferCollectionSchema(ctx, dbName, collection, sampleSize int) ([]InferredField, error)` *(Sampling N dokumen untuk menampilkan struktur field & persentase tipe data layaknya tabel)*
   - `ListIndexes(ctx, dbName, collection) ([]MongoIndex, error)`
   - `FindDocuments(ctx, params MongoFindParams) (*DocumentGridResult, error)` *(Filter JSON, Projection, Sort, Skip, Limit)*
   - `InsertDocument(ctx, dbName, collection, docJSON string) (any, error)`
   - `UpdateDocument(ctx, dbName, collection, id any, docJSON string) error`
   - `DeleteDocuments(ctx, dbName, collection, ids []any) (int64, error)`
   - `RunAggregation(ctx, dbName, collection, pipelineJSON string) (*DocumentGridResult, error)`
   - `RunCommand(ctx, dbName, commandJSON string) (string, error)`

### 2.2. Penanganan Khusus Antar-Database (Dialect Nuances)

- **PostgreSQL**:
  - Tidak bisa mengganti database (`USE db`) dalam satu koneksi TCP yang sama; `ConnectionPoolManager` otomatis membuat/mengambil sub-pool ketika user berpindah database di tree sidebar.
  - Introspection menggunakan `information_schema` dan `pg_catalog` (lebih cepat untuk ukuran tabel `pg_total_relation_size` dan definisi index `pg_indexes`).
- **MariaDB / MySQL**:
  - Introspection menggunakan `INFORMATION_SCHEMA.TABLES`, `COLUMNS`, `STATISTICS`, `KEY_COLUMN_USAGE`, dan `SHOW CREATE TABLE`.
- **OracleDB**:
  - Konsep **Schema = User**. Daftar schema diambil dari `ALL_USERS`, sedangkan tabel diambil dari `ALL_TABLES` / `ALL_TAB_COLUMNS` dengan filter `OWNER = :schema`.
  - Pagination menggunakan `OFFSET :offset ROWS FETCH NEXT :limit ROWS ONLY` (Oracle 12c+) dengan fallback query `ROWNUM` untuk versi lawas.
  - DDL tabel diambil menggunakan `DBMS_METADATA.GET_DDL('TABLE', :table, :schema)`.
- **SQLite**:
  - Koneksi berbasis path file lokal (dengan pembatasan direktori aman / sandboxed directory jika dikonfigurasi).
  - Introspection menggunakan `sqlite_master` dan `PRAGMA table_info()`, `PRAGMA index_list()`, `PRAGMA foreign_key_list()`.
- **MongoDB**:
  - Karena *schemaless*, aplikasi menyediakan **2 mode tampilan data**:
    1. **Table/Grid View**: Meratakan (*flatten*) dokumen level pertama menjadi kolom tabel berdasarkan hasil *Schema Sampling* 100 dokumen pada halaman aktif.
    2. **JSON/Tree View**: Menampilkan dokumen BSON lengkap dengan format warna tipe data (`ObjectId(...)`, `ISODate(...)`, `NumberLong(...)`) dan editor JSON modal/inline.

---

## 3. Desain Antarmuka Pengguna (UI/UX ala HeidiSQL)

Menggunakan kombinasi Go `.tmpl` + TailwindCSS + HTMX, tampilan utama dibagi menjadi 2 area besar:

### 3.1. Halaman Session Manager (Modal / Landing Screen)
- **Daftar Sesi di Kiri**: Hirarki folder koneksi (misal: *Local Dev*, *Staging*, *Production*) lengkap dengan badge warna dan ikon jenis database (Postgres, MySQL, Oracle, SQLite, Mongo).
- **Form Konfigurasi di Kanan (Tab-based)**:
  - **Tab Settings**: Network Type / DB Driver, Host/IP (atau File Path untuk SQLite, URI/SRV untuk MongoDB), Port, User, Password, Default Database/Schema, Service Name/SID (Oracle).
  - **Tab SSL/TLS**: Use SSL, CA Cert, Client Cert, Client Key, Verify Server Cert.
  - **Tab SSH Tunnel**: Gunakan SSH Tunnel (SSH Host, Port, User, Password / Private Key + Passphrase) untuk menjangkau DB di dalam jaringan privat.
  - **Tab Advanced**: Idle Timeout, Max Rows per Page, Read-Only Mode (mencegah `INSERT/UPDATE/DELETE/DROP` secara tidak sengaja di Production).
- **Tombol Aksi**: *Test Connection* (menampilkan latency ms & versi DB), *Save*, *Open / Connect*.

### 3.2. Halaman Workspace Utama (5-Panel Layout ala HeidiSQL)
1. **Top Toolbar & Breadcrumb**:
   - Sesi aktif, tombol Disconnect, Switch Session, Refresh (`F5`), New Query Tab, Export/Import Wizard, Table Creator, User Manager.
2. **Left Sidebar: Database Tree Explorer (Resizable)**:
   - Filter/Search box cepat untuk menyaring nama tabel/koleksi.
   - Hirarki: `Server` -> `Database / Schema` -> `Tables / Collections` (beserta ukuran & jumlah baris), `Views`, `Procedures/Functions`, `Triggers`, `Events/Sequences`.
3. **Center Workspace (Multi-Tab System)**:
   - **Tab `Host`**: Statistik server, grafik beban ringan, *Process List* (daftar query yang sedang berjalan + tombol `Kill Process`), *Server Variables*.
   - **Tab `Database: <nama>`**: Tabel ringkasan seluruh objek di database (Nama, Rows, Size, Engine, Created, Updated, Comment) + fitur *Bulk Drop / Truncate / Optimize*.
   - **Tab `Table: <nama>` (Structure / Designer)**:
     - Editor kolom (Nama, Tipe Data, Length/Set, Unsigned, Allow NULL, Zero Fill, Default Value, Auto Increment, Comment).
     - Editor Indexes & Foreign Keys di sub-tab samping.
     - Preview kode `CREATE TABLE` / `ALTER TABLE` sebelum tombol *Save* ditekan.
   - **Tab `Data: <nama>` (Data Grid / Document Explorer)**:
     - Filter bar cepat di bagian atas: `WHERE [ input kondisi SQL / JSON filter ] [Apply]`.
     - Tabel data dengan header yang bisa diklik untuk *Sort ASC/DESC* (termasuk multi-column sort).
     - Klik ganda (*double click*) pada sel untuk **Inline Edit**; baris yang diubah diberi highlight kuning sebelum di-commit atau auto-commit per baris.
     - Panel kanan opsional untuk melihat/mengedit nilai teks panjang (`TEXT`/`JSON`/`BLOB`).
     - Pagination bar: *First, Prev, Page X of Y, Next, Last, Page Size (50, 100, 500, 1000), Total Rows*.
   - **Tab `Query #1, #2...` (SQL / Command Console)**:
     - Editor kode di bagian atas (CodeMirror) + tombol *Run (`F9`)*, *Run Selection*, *Explain*, *Format SQL*, *Save Snippet*.
     - Hasil eksekusi di bagian bawah (mendukung multi-resultset jika menjalankan beberapa statement `SELECT` sekaligus, tab *Messages / Affected Rows*, dan tab *Execution Plan*).
4. **Bottom Collapsible Panel: SQL / Command Log**:
   - Seperti panel bawah HeidiSQL: mencatat setiap query internal yang dijalankan aplikasi (misal saat membuka tabel, melakukan sort, atau inline edit) lengkap dengan timestamp dan durasi eksekusi (`ms`).

---

## 4. Struktur Direktori Proyek

```text
database-manager/
├── cmd/
│   └── server/
│       └── main.go                      # Entrypoint aplikasi, wiring dependency, start Gin server
├── internal/
│   ├── config/
│   │   └── config.go                    # Konfigurasi env/flag (Port, AppDBPath, EncryptionKey, Mode)
│   ├── crypto/
│   │   └── aes.go                       # Enkripsi AES-256-GCM untuk password DB & SSH key
│   ├── database/
│   │   ├── appdb.go                     # Koneksi SQLite internal untuk state aplikasi
│   │   └── migrations.go                # Auto-migration tabel connections, query_history, snippets
│   ├── models/
│   │   ├── connection.go                # Struct konfigurasi koneksi, SSH, SSL
│   │   ├── schema.go                    # Struct Database, Table, Column, Index, ForeignKey, Routine
│   │   ├── datagrid.go                  # Struct DataFetchParams, DataGridResult, RowMutation
│   │   └── document.go                  # Struct khusus MongoDB Document, InferredField, Pipeline
│   ├── drivers/
│   │   ├── driver.go                    # Interface BaseDriver, RelationalDriver, DocumentDriver
│   │   ├── registry.go                  # Factory pembuat instance driver berdasarkan tipe DB
│   │   ├── tunnel/
│   │   │   └── ssh.go                   # Dialer SSH Tunneling untuk TCP forwarding ke DB target
│   │   ├── postgres/
│   │   │   ├── driver.go                # Implementasi koneksi & server info PostgreSQL
│   │   │   ├── introspect.go            # Query pg_catalog & information_schema
│   │   │   ├── data.go                  # CRUD baris & pagination PostgreSQL
│   │   │   └── ddl.go                   # Generator CREATE/ALTER TABLE PostgreSQL
│   │   ├── mysql/
│   │   │   ├── driver.go                # Implementasi MariaDB / MySQL
│   │   │   ├── introspect.go            # Query INFORMATION_SCHEMA & SHOW commands
│   │   │   ├── data.go                  # CRUD baris & pagination MySQL
│   │   │   └── ddl.go                   # Generator CREATE/ALTER TABLE MySQL
│   │   ├── oracle/
│   │   │   ├── driver.go                # Implementasi OracleDB (go-ora/v2)
│   │   │   ├── introspect.go            # Query ALL_TABLES, ALL_TAB_COLUMNS, DBMS_METADATA
│   │   │   ├── data.go                  # CRUD baris (ROWID/PK) & pagination Oracle
│   │   │   └── ddl.go                   # Generator CREATE/ALTER TABLE Oracle
│   │   ├── sqlite/
│   │   │   ├── driver.go                # Implementasi SQLite (modernc.org/sqlite)
│   │   │   ├── introspect.go            # Query sqlite_master & PRAGMA
│   │   │   ├── data.go                  # CRUD baris (rowid/PK) & pagination SQLite
│   │   │   └── ddl.go                   # Generator DDL & table rebuild untuk ALTER di SQLite
│   │   └── mongodb/
│   │       ├── driver.go                # Implementasi MongoDB (mongo-driver)
│   │       ├── introspect.go            # List collections, stats, index, dynamic schema sampler
│   │       ├── document.go              # Find, Insert, Update, Delete by _id, Aggregation
│   │       └── bson_helper.go           # Konversi Extended JSON <-> BSON ObjectId/Date/Decimal128
│   ├── services/
│   │   ├── pool_manager.go              # Menyimpan koneksi DB yang sedang aktif per session ID
│   │   ├── connection_service.go        # CRUD daftar koneksi tersimpan
│   │   ├── explorer_service.go          # Orkestrasi tree sidebar, daftar tabel, struktur
│   │   ├── datagrid_service.go          # Orkestrasi baca/tulis baris data & dokumen
│   │   ├── query_service.go             # Eksekusi query bebas, history, snippets, explain
│   │   └── export_service.go            # Export/Import CSV, JSON, SQL Dump
│   ├── handlers/
│   │   ├── renderer.go                  # Custom Gin HTMLRender untuk multi-layout .tmpl
│   │   ├── session_handler.go           # Handler Session Manager (list, save, test, connect)
│   │   ├── workspace_handler.go         # Handler halaman utama workspace & tree explorer
│   │   ├── table_handler.go             # Handler struktur tabel, DDL, dan Table Designer
│   │   ├── datagrid_handler.go          # Handler tabel data, pagination, filter, inline CRUD
│   │   ├── mongo_handler.go             # Handler spesifik koleksi MongoDB & aggregation
│   │   ├── query_handler.go             # Handler Query Console & riwayat query
│   │   └── export_handler.go            # Handler download/upload dump & CSV/JSON
│   └── middleware/
│       ├── auth.go                      # Autentikasi aplikasi (opsional untuk deployment server)
│       ├── db_session.go                # Validasi koneksi DB aktif & proteksi Read-Only mode
│       └── query_logger.go              # Mengirim log query ke panel bawah UI (SSE / HTMX)
├── web/
│   ├── embed.go                         # Go embed.FS directive untuk templates & static
│   ├── templates/
│   │   ├── layouts/
│   │   │   ├── base.tmpl                # Kerangka HTML utama, load TailwindCSS, HTMX, Alpine
│   │   │   └── workspace.tmpl           # Layout 5-panel ala HeidiSQL
│   │   ├── pages/
│   │   │   ├── sessions.tmpl            # Halaman Session Manager
│   │   │   └── dashboard.tmpl           # Halaman Workspace utama
│   │   ├── partials/
│   │   │   ├── sidebar_tree.tmpl        # Tree node (Databases -> Tables/Collections/Views)
│   │   │   ├── tab_host.tmpl            # Konten tab informasi server & process list
│   │   │   ├── tab_database.tmpl        # Konten tab daftar objek dalam satu database/schema
│   │   │   ├── tab_table_structure.tmpl # Konten tab Table Designer (Columns, Indexes, FK, DDL)
│   │   │   ├── tab_data_grid.tmpl       # Konten tab Data Grid RDBMS (baris, kolom, filter, paging)
│   │   │   ├── tab_mongo_data.tmpl      # Konten tab Document Explorer MongoDB (Table & JSON view)
│   │   │   ├── tab_query_console.tmpl   # Konten tab SQL / Mongo Query Editor & hasil
│   │   │   └── bottom_sql_log.tmpl      # Log query internal di bagian bawah layar
│   │   └── components/
│   │       ├── modal_connection.tmpl    # Form tambah/edit koneksi
│   │       ├── modal_cell_editor.tmpl   # Editor popup untuk TEXT/JSON/BLOB panjang
│   │       ├── modal_export.tmpl        # Wizard export data (SQL, CSV, JSON)
│   │       └── toast.tmpl               # Notifikasi sukses/error
│   └── static/
│       ├── css/
│       │   ├── input.css                # Source TailwindCSS (@tailwind directives & custom scrollbars)
│       │   └── app.css                  # Compiled TailwindCSS
│       └── js/
│           ├── htmx.min.js              # HTMX library
│           ├── alpine.min.js            # Alpine.js library
│           ├── editor.js                # Integrasi CodeMirror 6 untuk SQL & JSON
│           └── workspace.js             # Keyboard shortcuts (F5, F9, Ctrl+S), panel resizer, grid helper
├── Makefile                             # Perintah build Tailwind, hot-reload dev, dan cross-compile Go
├── package.json                         # DevDependencies untuk TailwindCSS CLI & CodeMirror bundle
├── tailwind.config.js                   # Konfigurasi tema Tailwind (dense table layout, dark/light mode)
├── go.mod
└── MASTERPLAN.md
```

---

## 5. Pembagian Phase Pengerjaan (Development Roadmap)

Pengerjaan dibagi menjadi **7 Phase terstruktur** agar setiap tahap menghasilkan fitur yang dapat diuji secara menyeluruh (*incremental delivery*).

---

### Phase 1: Foundation, Core Architecture & Session Manager
**Tujuan**: Membangun fondasi project Go + Gin + `.tmpl` + TailwindCSS, database internal aplikasi, serta fitur manajemen koneksi ke 5 jenis database.

1. **Inisialisasi Project & Tooling**:
   - Setup `go.mod`, struktur folder `cmd/`, `internal/`, `web/`.
   - Konfigurasi TailwindCSS dan custom template renderer Gin untuk mendukung pewarisan layout (`layouts/`, `pages/`, `partials/`, `components/*.tmpl`) beserta fungsi helper template (`formatBytes`, `truncate`, `jsonPretty`, `dbIcon`).
2. **Internal App Storage & Security**:
   - Setup database internal `app.db` (SQLite) dengan tabel:
     - `saved_connections` (id, name, group_name, color_tag, db_type, host, port, username, encrypted_password, database_name, service_name, file_path, ssl_config_json, ssh_config_json, is_read_only, created_at, updated_at)
     - `query_history` (id, connection_id, database_name, query_text, duration_ms, status, executed_at)
     - `saved_snippets` (id, title, db_type, query_text, created_at)
   - Implementasi modul `internal/crypto/aes.go` (AES-256-GCM) untuk mengenkripsi password database dan private key SSH sebelum disimpan ke `app.db`.
3. **Kontrak Driver & Connection Pool Manager**:
   - Definisi interface `BaseDriver`, `RelationalDriver`, dan `DocumentDriver`.
   - Implementasi fungsi `Connect()`, `Ping()`, dan `GetServerInfo()` untuk ke-5 driver (**PostgreSQL, MySQL/MariaDB, OracleDB, SQLite, MongoDB**).
   - Pembuatan `ConnectionPoolManager` yang mengelola koneksi aktif di memori, dilengkapi *idle connection reaper* (menutup koneksi otomatis jika tidak aktif selama N menit).
4. **UI Session Manager (`sessions.tmpl`)**:
   - Halaman manajemen sesi bergaya HeidiSQL: daftar koneksi per folder, form dinamis yang menyesuaikan field berdasarkan pilihan database (misal: memilih *SQLite* menampilkan input *File Path*; memilih *OracleDB* menampilkan pilihan *Service Name / SID*; memilih *MongoDB* menampilkan opsi *Standard / SRV URI*).
   - Fitur **Test Connection** via HTMX yang menampilkan status koneksi, versi engine database target, dan waktu respon (`ms`).

**Deliverable Phase 1**: Aplikasi dapat dijalankan, menyimpan kredensial secara aman, melakukan *Test Connection*, dan membuka sesi koneksi ke PostgreSQL, MySQL/MariaDB, OracleDB, SQLite, maupun MongoDB.

---

### Phase 2: Relational Engine & Schema Explorer (PostgreSQL, MySQL/MariaDB, SQLite)
**Tujuan**: Menghadirkan Workspace utama bergaya HeidiSQL dan kemampuan menjelajahi struktur database untuk 3 RDBMS paling umum terlebih dahulu.

1. **Workspace Layout (`workspace.tmpl` & `dashboard.tmpl`)**:
   - Implementasi layout 5-panel dengan *resizable sidebar* dan *bottom SQL log panel*.
   - Sistem multi-tab di bagian tengah dan mekanisme *Query Logger* yang mencatat setiap query metadata yang dijalankan aplikasi ke panel log bawah.
2. **Implementasi Introspection (`postgres`, `mysql`, `sqlite`)**:
   - Query daftar database & schema.
   - Query daftar Tables, Views, Procedures/Functions, dan Triggers beserta metadatanya (jumlah baris estimasi/akurat, ukuran data, engine, collation).
   - Query detail struktur tabel: daftar kolom (tipe, length, nullable, default, extra/auto_increment), Primary Key, Indexes, Foreign Keys, serta ekstraksi DDL (`CREATE TABLE`).
3. **UI Sidebar Tree Explorer & Host/Database Summary Tabs**:
   - Lazy-loading tree node menggunakan HTMX (`hx-get="/workspace/:sessionID/tree/..."`) agar tetap responsif meskipun database memiliki ribuan tabel.
   - **Tab Host**: Menampilkan versi server, uptime, statistik dasar, daftar *Active Processes* (`pg_stat_activity` / `SHOW FULL PROCESSLIST`), dan tombol *Kill Query/Process*.
   - **Tab Database**: Tabel ringkasan seluruh tabel di database aktif lengkap dengan pencarian cepat, total ukuran, dan tombol aksi (*Empty/Truncate*, *Drop*).
   - **Tab Table Structure (Read-Only Inspector + DDL View)**: Menampilkan detail kolom, index, foreign key, dan kode DDL dengan syntax highlighting.

**Deliverable Phase 2**: Pengguna dapat masuk ke workspace PostgreSQL, MySQL/MariaDB, dan SQLite, menavigasi tree database di sidebar, memantau process server, dan menginspeksi struktur tabel serta DDL.

---

### Phase 3: Data Grid, Inline Editing & Table Designer (RDBMS)
**Tujuan**: Memberikan pengalaman melihat, memfilter, mengedit baris data secara langsung di tabel (seperti spreadsheet), serta membuat/mengubah struktur tabel melalui GUI.

1. **Interactive Data Grid (`tab_data_grid.tmpl`)**:
   - Menampilkan isi tabel dengan layout padat (*dense table*) ala HeidiSQL.
   - **Pagination & Sorting**: Navigasi halaman (`LIMIT` & `OFFSET`), pilihan jumlah baris per halaman, dan klik header kolom untuk *Sort ASC/DESC*.
   - **Quick Filter Bar**: Input kondisi `WHERE` cepat di atas tabel (contoh: `status = 'active' AND created_at > '2026-01-01'`) serta klik kanan pada sel untuk *"Filter by this value"*.
   - **Penanganan Tipe Data Khusus**: Badge visual untuk nilai `NULL`, tampilan heksadesimal/ukuran untuk `BLOB/BYTEA`, dan format rapi untuk kolom `JSON/JSONB`.
2. **Inline CRUD Operations (Baris & Sel)**:
   - **Identifikasi Baris Unik**: Menggunakan Primary Key atau Unique Key (atau `ctid` di Postgres / `rowid` di SQLite & Oracle jika tabel tidak memiliki Primary Key).
   - **Double-Click Inline Edit**: Mengubah nilai sel langsung di tempat, mengatur nilai menjadi `NULL` atau `DEFAULT`, atau membuka modal editor untuk teks panjang/JSON.
   - **Insert, Duplicate & Delete Row**: Tambah baris baru di grid, duplikasi baris terpilih, dan hapus banyak baris sekaligus dengan konfirmasi preview statement `DELETE`.
   - Proteksi otomatis: Jika koneksi berada dalam **Read-Only Mode**, seluruh aksi mutasi ditolak di level middleware & tombol dinonaktifkan di UI.
3. **Visual Table Designer (Create & Alter Table)**:
   - Form interaktif di **Tab Table** untuk membuat tabel baru atau memodifikasi tabel yang sudah ada:
     - Tambah, ubah, urutkan, atau hapus kolom.
     - Tambah/hapus Index (`PRIMARY`, `UNIQUE`, `INDEX`, `FULLTEXT`) dan Foreign Key (`ON DELETE`, `ON UPDATE`).
   - **Live DDL Diff Preview**: Menampilkan query `CREATE TABLE` atau `ALTER TABLE` yang dihasilkan sebelum dieksekusi ke database.

**Deliverable Phase 3**: Pengelolaan data penuh (baca, filter, sort, tambah, edit inline, hapus) dan modifikasi skema tabel secara visual untuk PostgreSQL, MySQL/MariaDB, dan SQLite.

---

### Phase 4: Integrasi Penuh OracleDB & Enterprise Dialect
**Tujuan**: Mengimplementasikan seluruh kapabilitas RDBMS (Explorer, Data Grid, Inline CRUD, Table Designer) untuk **OracleDB** menggunakan driver Pure Go `go-ora/v2`.

1. **Oracle Schema & Metadata Introspection (`internal/drivers/oracle`)**:
   - Pemetaan skema berbasis `ALL_USERS` (dengan filter default ke schema milik user yang login agar tidak lambat memuat puluhan schema sistem bawaan Oracle seperti `SYS`/`SYSTEM` kecuali diminta).
   - Introspection tabel (`ALL_TABLES`), kolom (`ALL_TAB_COLUMNS`), constraints (`ALL_CONSTRAINTS`, `ALL_CONS_COLUMNS`), indexes (`ALL_INDEXES`, `ALL_IND_COLUMNS`), views (`ALL_VIEWS`), sequences (`ALL_SEQUENCES`), triggers (`ALL_TRIGGERS`), dan PL/SQL packages/procedures (`ALL_OBJECTS`, `ALL_SOURCE`).
   - Ekstraksi DDL menggunakan `DBMS_METADATA.GET_DDL`.
2. **Oracle Data Grid & Dialect Handling**:
   - Implementasi pagination kompatibel Oracle (`OFFSET :offset ROWS FETCH NEXT :limit ROWS ONLY` dengan deteksi versi untuk fallback `ROWNUM`).
   - Penggunaan `ROWID` maupun Primary Key untuk *Inline Update* dan *Delete* baris yang presisi dan cepat.
   - Penanganan tipe data spesifik Oracle: `VARCHAR2`, `NVARCHAR2`, `NUMBER(p,s)`, `DATE`, `TIMESTAMP WITH TIME ZONE`, `CLOB`, `BLOB`, `RAW`.
3. **Oracle Table Designer & Sequences**:
   - Pembuatan dan perubahan tabel dengan tipe data standar Oracle, termasuk pengelolaan `IDENTITY` column (Oracle 12c+) atau pembuatan `SEQUENCE` + `TRIGGER` otomatis.

**Deliverable Phase 4**: Dukungan kelas satu (*first-class support*) untuk OracleDB tanpa ketergantungan library C eksternal.

---

### Phase 5: MongoDB (NoSQL) Engine & Document Explorer
**Tujuan**: Menghadirkan pengalaman manajemen MongoDB yang menyatu secara harmonis dengan antarmuka HeidiSQL, baik dalam bentuk dokumen JSON maupun tabel.

1. **MongoDB Introspection & Dynamic Schema Analyzer (`internal/drivers/mongodb`)**:
   - Menampilkan daftar database, daftar collection beserta statistik (`collStats`: jumlah dokumen, ukuran data, ukuran index).
   - **Schema Sampler**: Mengambil sampel N dokumen (misal 100 dokumen terbaru) untuk menganalisis struktur field, nested object, dan distribusi tipe data BSON (`String`, `ObjectId`, `Int32`, `Int64`, `Double`, `Date`, `Boolean`, `Array`, `Object`), lalu menampilkannya di tab *Structure* layaknya daftar kolom tabel.
   - Manajemen Index MongoDB: melihat daftar index (single, compound, text, TTL, geospatial), membuat index baru, dan menghapus index.
2. **Dual-Mode Document Explorer (`tab_mongo_data.tmpl`)**:
   - **Mode 1: Table / Grid View**: Menampilkan dokumen dalam baris dan kolom berdasarkan field hasil *Schema Sampler* agar mudah dibandingkan seperti tabel SQL. Sel bertipe objek/array dapat di-expand.
   - **Mode 2: JSON / Tree View**: Menampilkan dokumen satu per satu atau dalam daftar akordeon dengan format Extended JSON berwarna dan tombol *Edit Document*, *Clone Document*, *Delete Document*.
3. **MongoDB Query Bar & Aggregation Builder**:
   - Filter bar khusus MongoDB di bagian atas:
     - `Filter`: `{ "status": "ACTIVE", "age": { "$gte": 21 } }`
     - `Project`: `{ "password": 0 }`
     - `Sort`: `{ "created_at": -1 }`
     - `Skip` & `Limit`
   - **Aggregation Pipeline Tab**: Antarmuka bertahap (*stage-by-stage* seperti `$match`, `$group`, `$lookup`, `$project`, `$sort`) dengan preview output dokumen di setiap stage.

**Deliverable Phase 5**: Manajemen penuh database NoSQL MongoDB (Collections, Schema Inference, Dual-View Data Grid/JSON, CRUD Dokumen berdasar `_id`, Index Manager, dan Aggregation Pipeline).

---

### Phase 6: Query Console, Autocomplete & Import/Export Tools
**Tujuan**: Menyediakan konsol eksekusi query profesional serta fitur pertukaran data (ekspor/impor).

1. **Multi-Tab Query Console (`tab_query_console.tmpl`)**:
   - Integrasi **CodeMirror 6** dengan mode bahasa dinamis sesuai koneksi aktif (`sql-postgresql`, `sql-mysql`, `sql-plsql`, `sql-sqlite`, atau `json/javascript` untuk perintah MongoDB).
   - **Context-Aware Autocomplete**: Mengirimkan metadata daftar nama tabel dan kolom dari schema aktif ke editor sehingga pengetikan query menampilkan saran tabel/kolom secara otomatis.
   - **Multi-Statement Execution**: Mendukung eksekusi seluruh isi editor (`F9`) atau hanya teks yang diblok (*Run Selection*), serta menampilkan beberapa tab hasil jika pengguna menjalankan lebih dari satu query `SELECT`.
   - **Execution Plan (`EXPLAIN`)**: Tombol khusus untuk menjalankan `EXPLAIN` / `EXPLAIN ANALYZE` (RDBMS) atau `.explain("executionStats")` (MongoDB) untuk analisis performa query.
2. **Query History & Saved Snippets**:
   - Pencatatan otomatis setiap query yang dijalankan pengguna ke `app.db` lengkap dengan waktu eksekusi dan durasi.
   - Fitur pencarian riwayat query dan penyimpanan query favorit (*Snippets / Bookmarks*) yang bisa diberi nama dan tag.
3. **Data Export & Import Wizard (`export_service.go`)**:
   - **Export Data Grid / Query Result**: Ekspor ke format **CSV**, **JSON**, **SQL `INSERT` Statements**, atau **Markdown Table** secara *streaming* (`http.Flusher`) agar hemat RAM.
   - **Database / Table SQL Dump**: Ekspor struktur (`CREATE TABLE`) dan/atau isi data (`INSERT INTO`) untuk backup cepat.
   - **Import Wizard**: Upload file `.sql` untuk dieksekusi secara batch, atau upload file `.csv` / `.json` dengan pemetaan kolom ke tabel/koleksi target.

**Deliverable Phase 6**: Query Console lengkap dengan autocomplete, riwayat query, analisis `EXPLAIN`, serta fitur ekspor/impor lintas format.

---

### Phase 7: Security, SSH Tunneling, Polish & Single-Binary Packaging
**Tujuan**: Memastikan aplikasi siap digunakan di lingkungan produksi (*production-ready*), aman, mendukung jaringan privat melalui SSH, dan mudah didistribusikan.

1. **SSH Tunneling & SSL/TLS penuh (`internal/drivers/tunnel/ssh.go`)**:
   - Implementasi dialer SSH (`golang.org/x/crypto/ssh`) untuk mem-forward koneksi TCP lokal ke database PostgreSQL, MySQL, OracleDB, maupun MongoDB yang berada di balik *bastion host*.
   - Dukungan autentikasi SSH berbasis Password maupun Private Key (RSA, Ed25519, ECDSA) + Passphrase.
2. **Keamanan Aplikasi & Guardrails**:
   - **App Login Protection**: Middleware autentikasi (Username/Password atau Token) opsional yang diaktifkan melalui environment variable saat aplikasi di-host di server bersama/VPS.
   - **Query Timeout & Row Limit Guard**: Mencegah browser atau server hang akibat query tanpa `LIMIT` pada tabel ratusan juta baris dengan membatasi jumlah fetch default dan menyediakan *Cancel Running Query* via `context.WithCancel`.
   - **Identifier Sanitization**: Seluruh nama database, schema, tabel, dan kolom yang dirangkai ke dalam query dinamis wajib melewati fungsi `QuoteIdentifier()` sesuai dialek masing-masing database, sementara seluruh nilai data menggunakan *Parameterized Queries* (`$1`, `?`, `:1`).
3. **UI Polish & Keyboard Shortcuts**:
   - Dukungan **Dark Mode & Light Mode** berbasis TailwindCSS.
   - Shortcut keyboard produktivitas: `F5` (Refresh), `F9` / `Ctrl+Enter` (Run Query), `Ctrl+T` (New Query Tab), `Ctrl+S` (Save Changes), `Esc` (Cancel Inline Edit).
4. **Single-Binary Packaging & Containerization**:
   - Integrasi penuh `embed.FS` sehingga seluruh `.tmpl`, CSS, dan JS terkompilasi ke dalam satu file binary tanpa dependensi folder eksternal.
   - Penyediaan `Makefile` untuk cross-compilation (`linux/amd64`, `linux/arm64`, `darwin/arm64`, `windows/amd64`) dan `Dockerfile` multi-stage berbasis Alpine/Distroless.

**Deliverable Phase 7**: Aplikasi utuh yang aman, mendukung SSH Tunnel, memiliki UX setara aplikasi desktop, dan terbundel dalam satu binary siap pakai.

---

## 6. Standar Kualitas & Pengujian (Verification Criteria)

1. **Zero C-Dependency (CGO_ENABLED=0)**:
   - Seluruh 5 driver database menggunakan implementasi Pure Go (`pgx`, `go-sql-driver/mysql`, `go-ora/v2`, `modernc.org/sqlite`, `mongo-driver`), sehingga aplikasi dapat di-compile dengan `CGO_ENABLED=0 go build` di OS mana pun tanpa memerlukan library C eksternal.
2. **Docker Compose Testbench**:
   - Menyediakan file `docker-compose.dev.yml` berisi container uji coba untuk PostgreSQL, MariaDB, Oracle XE/Free, dan MongoDB beserta script seeding data awal untuk menguji setiap phase secara otomatis.
3. **Memory Safety**:
   - Pembacaan hasil query selalu dibatasi oleh *pagination* atau *streaming* untuk menjaga penggunaan RAM backend tetap rendah (< 50 MB pada kondisi idle).
