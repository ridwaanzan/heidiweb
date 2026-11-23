package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// AppDB wraps the internal SQLite database used to persist saved connections, history, and snippets.
type AppDB struct {
	DB       *sql.DB
	FilePath string
}

// OpenAppDB opens or creates the internal SQLite database and runs schema migrations.
func OpenAppDB(dbPath string, demoDBPath string) (*AppDB, error) {
	dir := filepath.Dir(dbPath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create app db directory: %w", err)
		}
	}

	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open internal sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping internal sqlite: %w", err)
	}

	appDB := &AppDB{
		DB:       db,
		FilePath: dbPath,
	}

	if err := appDB.RunMigrations(demoDBPath); err != nil {
		_ = db.Close()
		return nil, err
	}

	return appDB, nil
}

// Close closes the internal SQLite connection.
func (a *AppDB) Close() error {
	if a.DB != nil {
		return a.DB.Close()
	}
	return nil
}
