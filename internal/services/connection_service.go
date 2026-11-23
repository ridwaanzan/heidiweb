package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"database-manager/internal/crypto"
	"database-manager/internal/database"
	"database-manager/internal/drivers"
	"database-manager/internal/models"

	"github.com/google/uuid"
)

// ConnectionService manages saved database connections and credential encryption.
type ConnectionService struct {
	appDB *database.AppDB
	vault *crypto.Vault
}

// NewConnectionService creates a new ConnectionService.
func NewConnectionService(appDB *database.AppDB, vault *crypto.Vault) *ConnectionService {
	return &ConnectionService{
		appDB: appDB,
		vault: vault,
	}
}

// ListAll returns all saved connections with decrypted credentials for internal use.
func (s *ConnectionService) ListAll(activeIDs map[string]bool) ([]models.ConnectionConfig, error) {
	rows, err := s.appDB.DB.Query(`
SELECT
	id, name, group_name, color_tag, db_type, host, port, username, encrypted_password,
	database_name, service_name, oracle_connect_mode, file_path, connection_uri,
	ssl_config_json, ssh_config_json, is_read_only, created_at, updated_at
FROM saved_connections
ORDER BY group_name, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []models.ConnectionConfig
	for rows.Next() {
		cfg, err := s.scanRow(rows)
		if err != nil {
			continue
		}
		if activeIDs != nil {
			cfg.IsConnected = activeIDs[cfg.ID]
		}
		list = append(list, cfg)
	}
	return list, nil
}

// ListGrouped groups saved connections by GroupName for the HeidiSQL Session Manager tree.
func (s *ConnectionService) ListGrouped(activeIDs map[string]bool) ([]models.ConnectionGroup, error) {
	all, err := s.ListAll(activeIDs)
	if err != nil {
		return nil, err
	}
	groupMap := make(map[string][]models.ConnectionConfig)
	var groupOrder []string
	for _, c := range all {
		grp := strings.TrimSpace(c.GroupName)
		if grp == "" {
			grp = "General"
		}
		if _, exists := groupMap[grp]; !exists {
			groupOrder = append(groupOrder, grp)
		}
		groupMap[grp] = append(groupMap[grp], c)
	}
	sort.SliceStable(groupOrder, func(i, j int) bool {
		if groupOrder[i] == "Quick Start Demo" {
			return true
		}
		if groupOrder[j] == "Quick Start Demo" {
			return false
		}
		return groupOrder[i] < groupOrder[j]
	})

	var groups []models.ConnectionGroup
	for _, gName := range groupOrder {
		groups = append(groups, models.ConnectionGroup{
			Name:        gName,
			Connections: groupMap[gName],
		})
	}
	return groups, nil
}

// GetByID fetches a saved connection configuration by ID and decrypts its password/SSH credentials.
func (s *ConnectionService) GetByID(id string) (*models.ConnectionConfig, error) {
	row := s.appDB.DB.QueryRow(`
SELECT
	id, name, group_name, color_tag, db_type, host, port, username, encrypted_password,
	database_name, service_name, oracle_connect_mode, file_path, connection_uri,
	ssl_config_json, ssh_config_json, is_read_only, created_at, updated_at
FROM saved_connections
WHERE id = ?`, id)

	cfg, err := s.scanRow(row)
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Save creates or updates a connection configuration in app.db with AES-256-GCM encryption.
func (s *ConnectionService) Save(cfg models.ConnectionConfig) (*models.ConnectionConfig, error) {
	if strings.TrimSpace(cfg.Name) == "" {
		return nil, errors.New("connection name is required")
	}
	if cfg.DBType == "" {
		cfg.DBType = models.DBPostgres
	}
	if strings.TrimSpace(cfg.GroupName) == "" {
		cfg.GroupName = "Local Development"
	}
	if strings.TrimSpace(cfg.ColorTag) == "" {
		cfg.ColorTag = "emerald"
	}
	if cfg.Port <= 0 && cfg.DBType != models.DBSQLite {
		cfg.Port = cfg.DBType.DefaultPort()
	}
	if cfg.OracleConnectMode == "" {
		cfg.OracleConnectMode = "service"
	}

	now := time.Now().UTC()
	isNew := false
	if strings.TrimSpace(cfg.ID) == "" {
		cfg.ID = uuid.NewString()
		cfg.CreatedAt = now
		isNew = true
	} else {
		existing, err := s.GetByID(cfg.ID)
		if err == nil && existing != nil {
			cfg.CreatedAt = existing.CreatedAt
			// Preserve existing password if user left password field blank during edit
			if cfg.Password == "" {
				cfg.Password = existing.Password
			}
			if cfg.SSHConfig.Password == "" {
				cfg.SSHConfig.Password = existing.SSHConfig.Password
			}
			if cfg.SSHConfig.PrivateKey == "" {
				cfg.SSHConfig.PrivateKey = existing.SSHConfig.PrivateKey
			}
		} else {
			cfg.CreatedAt = now
			isNew = true
		}
	}
	cfg.UpdatedAt = now

	encPass, err := s.vault.Encrypt(cfg.Password)
	if err != nil {
		return nil, fmt.Errorf("encrypt password: %w", err)
	}

	sshForDisk := cfg.SSHConfig
	if sshForDisk.Password != "" {
		sshForDisk.Password, _ = s.vault.Encrypt(sshForDisk.Password)
	}
	if sshForDisk.PrivateKey != "" {
		sshForDisk.PrivateKey, _ = s.vault.Encrypt(sshForDisk.PrivateKey)
	}
	if sshForDisk.Passphrase != "" {
		sshForDisk.Passphrase, _ = s.vault.Encrypt(sshForDisk.Passphrase)
	}

	sslJSON, _ := json.Marshal(cfg.SSLConfig)
	sshJSON, _ := json.Marshal(sshForDisk)
	roInt := 0
	if cfg.IsReadOnly {
		roInt = 1
	}

	if isNew {
		_, err = s.appDB.DB.Exec(`
INSERT INTO saved_connections (
	id, name, group_name, color_tag, db_type, host, port, username, encrypted_password,
	database_name, service_name, oracle_connect_mode, file_path, connection_uri,
	ssl_config_json, ssh_config_json, is_read_only, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			cfg.ID, cfg.Name, cfg.GroupName, cfg.ColorTag, string(cfg.DBType),
			cfg.Host, cfg.Port, cfg.Username, encPass,
			cfg.DatabaseName, cfg.ServiceName, cfg.OracleConnectMode, cfg.FilePath, cfg.ConnectionURI,
			string(sslJSON), string(sshJSON), roInt, cfg.CreatedAt, cfg.UpdatedAt,
		)
	} else {
		_, err = s.appDB.DB.Exec(`
UPDATE saved_connections SET
	name = ?, group_name = ?, color_tag = ?, db_type = ?, host = ?, port = ?,
	username = ?, encrypted_password = ?, database_name = ?, service_name = ?,
	oracle_connect_mode = ?, file_path = ?, connection_uri = ?,
	ssl_config_json = ?, ssh_config_json = ?, is_read_only = ?, updated_at = ?
WHERE id = ?`,
			cfg.Name, cfg.GroupName, cfg.ColorTag, string(cfg.DBType),
			cfg.Host, cfg.Port, cfg.Username, encPass,
			cfg.DatabaseName, cfg.ServiceName, cfg.OracleConnectMode, cfg.FilePath, cfg.ConnectionURI,
			string(sslJSON), string(sshJSON), roInt, cfg.UpdatedAt, cfg.ID,
		)
	}
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Delete removes a saved connection from app.db.
func (s *ConnectionService) Delete(id string) error {
	_, err := s.appDB.DB.Exec(`DELETE FROM saved_connections WHERE id = ?`, id)
	return err
}

// TestConnection tests connectivity to the target database and returns latency (ms) and server info.
func (s *ConnectionService) TestConnection(ctx context.Context, cfg models.ConnectionConfig) (int64, *models.ServerInfo, error) {
	if cfg.ID != "" && cfg.Password == "" {
		if saved, err := s.GetByID(cfg.ID); err == nil && saved != nil {
			cfg.Password = saved.Password
			if cfg.SSHConfig.Password == "" {
				cfg.SSHConfig.Password = saved.SSHConfig.Password
			}
			if cfg.SSHConfig.PrivateKey == "" {
				cfg.SSHConfig.PrivateKey = saved.SSHConfig.PrivateKey
			}
		}
	}

	drv, err := drivers.NewDriver(cfg.DBType)
	if err != nil {
		return 0, nil, err
	}
	defer drv.Close()

	start := time.Now()
	if err := drv.Connect(ctx, cfg); err != nil {
		return time.Since(start).Milliseconds(), nil, err
	}
	latency := time.Since(start).Milliseconds()

	info, err := drv.GetServerInfo(ctx)
	if err != nil {
		info = &models.ServerInfo{
			Product: cfg.DBType.Label(),
			Version: "Connected",
		}
	}
	return latency, info, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func (s *ConnectionService) scanRow(r rowScanner) (models.ConnectionConfig, error) {
	var cfg models.ConnectionConfig
	var dbTypeStr, sslJSON, sshJSON string
	var roInt int

	err := r.Scan(
		&cfg.ID, &cfg.Name, &cfg.GroupName, &cfg.ColorTag, &dbTypeStr,
		&cfg.Host, &cfg.Port, &cfg.Username, &cfg.EncryptedPassword,
		&cfg.DatabaseName, &cfg.ServiceName, &cfg.OracleConnectMode,
		&cfg.FilePath, &cfg.ConnectionURI, &sslJSON, &sshJSON,
		&roInt, &cfg.CreatedAt, &cfg.UpdatedAt,
	)
	if err != nil {
		return cfg, err
	}
	cfg.DBType = models.DatabaseType(dbTypeStr)
	cfg.IsReadOnly = roInt == 1

	if cfg.EncryptedPassword != "" {
		if plain, err := s.vault.Decrypt(cfg.EncryptedPassword); err == nil {
			cfg.Password = plain
		}
	}
	_ = json.Unmarshal([]byte(sslJSON), &cfg.SSLConfig)
	_ = json.Unmarshal([]byte(sshJSON), &cfg.SSHConfig)
	if cfg.SSHConfig.Password != "" {
		if plain, err := s.vault.Decrypt(cfg.SSHConfig.Password); err == nil {
			cfg.SSHConfig.Password = plain
		}
	}
	if cfg.SSHConfig.PrivateKey != "" {
		if plain, err := s.vault.Decrypt(cfg.SSHConfig.PrivateKey); err == nil {
			cfg.SSHConfig.PrivateKey = plain
		}
	}
	if cfg.SSHConfig.Passphrase != "" {
		if plain, err := s.vault.Decrypt(cfg.SSHConfig.Passphrase); err == nil {
			cfg.SSHConfig.Passphrase = plain
		}
	}
	return cfg, nil
}
