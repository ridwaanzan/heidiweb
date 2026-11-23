package models

import "time"

// DatabaseType represents one of the supported database engines.
type DatabaseType string

const (
	DBPostgres DatabaseType = "postgres"
	DBMySQL    DatabaseType = "mysql"
	DBMariaDB  DatabaseType = "mariadb"
	DBOracle   DatabaseType = "oracle"
	DBSQLite   DatabaseType = "sqlite"
	DBMongoDB  DatabaseType = "mongodb"
)

// IsRelational returns true if the database engine is a relational SQL database.
func (dt DatabaseType) IsRelational() bool {
	return dt != DBMongoDB
}

// Label returns a human-friendly name for the database engine.
func (dt DatabaseType) Label() string {
	switch dt {
	case DBPostgres:
		return "PostgreSQL"
	case DBMySQL:
		return "MySQL"
	case DBMariaDB:
		return "MariaDB"
	case DBOracle:
		return "OracleDB"
	case DBSQLite:
		return "SQLite"
	case DBMongoDB:
		return "MongoDB"
	default:
		return string(dt)
	}
}

// DefaultPort returns the default TCP port for the database engine.
func (dt DatabaseType) DefaultPort() int {
	switch dt {
	case DBPostgres:
		return 5432
	case DBMySQL, DBMariaDB:
		return 3306
	case DBOracle:
		return 1521
	case DBMongoDB:
		return 27017
	default:
		return 0
	}
}

// SSLConfig stores TLS/SSL connection settings.
type SSLConfig struct {
	Enabled    bool   `json:"enabled"`
	Mode       string `json:"mode"` // disable, require, verify-ca, verify-full
	CACert     string `json:"ca_cert"`
	ClientCert string `json:"client_cert"`
	ClientKey  string `json:"client_key"`
	SkipVerify bool   `json:"skip_verify"`
}

// SSHConfig stores SSH Tunneling configuration for bastion host connections.
type SSHConfig struct {
	Enabled    bool   `json:"enabled"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	User       string `json:"user"`
	AuthMethod string `json:"auth_method"` // "password" or "key"
	Password   string `json:"password,omitempty"`
	PrivateKey string `json:"private_key,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

// ConnectionConfig represents a saved or ad-hoc database connection session.
type ConnectionConfig struct {
	ID                string       `json:"id"`
	Name              string       `json:"name"`
	GroupName         string       `json:"group_name"`
	ColorTag          string       `json:"color_tag"` // emerald, blue, amber, rose, purple, slate
	DBType            DatabaseType `json:"db_type"`
	Host              string       `json:"host"`
	Port              int          `json:"port"`
	Username          string       `json:"username"`
	Password          string       `json:"password,omitempty"`
	EncryptedPassword string       `json:"-"`
	DatabaseName      string       `json:"database_name"`
	ServiceName       string       `json:"service_name"` // Oracle Service Name or SID
	OracleConnectMode string       `json:"oracle_connect_mode"` // "service" or "sid"
	FilePath          string       `json:"file_path"`    // SQLite file path
	ConnectionURI     string       `json:"connection_uri"` // MongoDB URI or custom DSN
	SSLConfig         SSLConfig    `json:"ssl_config"`
	SSHConfig         SSHConfig    `json:"ssh_config"`
	IsReadOnly        bool         `json:"is_read_only"`
	CreatedAt         time.Time    `json:"created_at"`
	UpdatedAt         time.Time    `json:"updated_at"`
	IsConnected       bool         `json:"is_connected"`
}

// ConnectionGroup groups saved sessions by folder name (HeidiSQL-style session tree).
type ConnectionGroup struct {
	Name        string             `json:"name"`
	Connections []ConnectionConfig `json:"connections"`
}

// ServerInfo contains live server metrics, variables, and active processes.
type ServerInfo struct {
	Product        string            `json:"product"`
	Version        string            `json:"version"`
	Uptime         string            `json:"uptime"`
	HostInfo       string            `json:"host_info"`
	CurrentUser    string            `json:"current_user"`
	CurrentDB      string            `json:"current_db"`
	ActiveSessions int               `json:"active_sessions"`
	Stats          map[string]string `json:"stats"`
	Variables      []KeyValuePair    `json:"variables"`
	Processes      []ServerProcess   `json:"processes"`
}

// KeyValuePair represents a server variable or status item.
type KeyValuePair struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ServerProcess represents an active query/session on the server.
type ServerProcess struct {
	ID       string `json:"id"`
	User     string `json:"user"`
	Host     string `json:"host"`
	Database string `json:"database"`
	Command  string `json:"command"`
	Time     string `json:"time"`
	State    string `json:"state"`
	Info     string `json:"info"`
}
