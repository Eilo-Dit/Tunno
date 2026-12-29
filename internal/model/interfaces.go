package model

import (
	"context"
	"io"
)

// Store defines the persistence & encrypted vault interface implemented by internal/vault.
type Store interface {
	Close() error

	// Vault lock / unlock / master password
	VaultStatus() VaultStatus
	Unlock(password string) error
	Lock() error
	EnableMasterPassword(password string) error
	DisableMasterPassword(password string) error

	// Connections
	ListConnections(typeFilter, envFilter string) ([]Connection, error)
	GetConnection(idOrAlias string) (*Connection, error)
	GetConnectionWithSecret(idOrAlias string) (*ConnectionWithSecret, error)
	CreateConnection(req ConnectionUpsertRequest) (*Connection, error)
	UpdateConnection(idOrAlias string, req ConnectionUpsertRequest) (*Connection, error)
	UpdateAccessMode(idOrAlias string, mode AccessMode) (*Connection, error)
	DeleteConnection(idOrAlias string) error

	// Guard rules
	ListGuardRules() ([]GuardRule, error)
	CreateGuardRule(rule GuardRule) (*GuardRule, error)
	UpdateGuardRule(id string, enabled *bool, pattern *string, description *string) (*GuardRule, error)
	DeleteGuardRule(id string) error

	// Audit logs
	InsertAuditLog(log AuditLog) (int64, error)
	ListAuditLogs(filter AuditFilter) ([]AuditLog, int, error)
	GetAuditLog(id int64) (*AuditLog, error)

	// Settings
	GetSettings() (GuardSettings, error)
	SaveSettings(s GuardSettings) error
}

// Guard defines the safety engine interface implemented by internal/guard.
type Guard interface {
	CheckSSH(conn Connection, command string, rules []GuardRule) CheckDecision
	CheckSQL(conn Connection, query string, rules []GuardRule) CheckDecision
	CheckRedis(conn Connection, args []string, rules []GuardRule) CheckDecision
	CheckFileWrite(conn Connection, action, path string) CheckDecision
	TruncateSSH(stdout, stderr string, maxBytes int) (out string, errOut string, truncated bool, hint string)
	TruncateSQL(res *SQLResult, maxRows, maxBytes int)
}

// ConnectorManager defines the connection pool & execution interface implemented by internal/connector.
type ConnectorManager interface {
	Close() error
	ActiveTunnels() int
	InvalidateConnection(connID string)

	TestConnection(ctx context.Context, conn ConnectionWithSecret, resolver func(id string) (*ConnectionWithSecret, error)) (int64, error)

	// SSH
	SSHExec(ctx context.Context, conn ConnectionWithSecret, command string, timeoutSec int, resolver func(id string) (*ConnectionWithSecret, error)) (*ExecResult, error)
	SSHOpenPTY(ctx context.Context, conn ConnectionWithSecret, cols, rows int, resolver func(id string) (*ConnectionWithSecret, error)) (PTYSession, error)

	// SFTP / FTP File Manager
	OpenFileOperator(ctx context.Context, conn ConnectionWithSecret, resolver func(id string) (*ConnectionWithSecret, error)) (FileOperator, error)
	SFTPUpload(ctx context.Context, conn ConnectionWithSecret, localReader io.Reader, remotePath string, resolver func(id string) (*ConnectionWithSecret, error)) (int64, error)
	SFTPDownload(ctx context.Context, conn ConnectionWithSecret, remotePath string, localWriter io.Writer, resolver func(id string) (*ConnectionWithSecret, error)) (int64, error)

	// SQL (ClickHouse, MySQL, PostgreSQL)
	SQLQuery(ctx context.Context, conn ConnectionWithSecret, query string, maxRows, maxBytes int, resolver func(id string) (*ConnectionWithSecret, error)) (*SQLResult, error)
	SQLSchema(ctx context.Context, conn ConnectionWithSecret, database, table string, resolver func(id string) (*ConnectionWithSecret, error)) (*SchemaResult, error)

	// Redis
	RedisExec(ctx context.Context, conn ConnectionWithSecret, args []string, resolver func(id string) (*ConnectionWithSecret, error)) (*RedisResult, error)
}
