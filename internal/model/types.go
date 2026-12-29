package model

import (
	"context"
	"io"
	"time"
)

// ConnectionType enumerates supported target types.
type ConnectionType string

const (
	ConnSSH        ConnectionType = "ssh"
	ConnFTP        ConnectionType = "ftp"
	ConnClickHouse ConnectionType = "clickhouse"
	ConnMySQL      ConnectionType = "mysql"
	ConnPostgres   ConnectionType = "postgres"
	ConnSQLite     ConnectionType = "sqlite"
	ConnRedis      ConnectionType = "redis"
)

// EnvType enumerates environment tags.
type EnvType string

const (
	EnvDev     EnvType = "dev"
	EnvStaging EnvType = "staging"
	EnvProd    EnvType = "prod"
)

// AccessMode enumerates connection-level read/write policy.
type AccessMode string

const (
	AccessReadOnly  AccessMode = "read-only"
	AccessReadWrite AccessMode = "read-write"
)

// Connection is the public/non-secret view of a saved connection.
// NEVER include decrypted credentials or encrypted_secret in this struct.
type Connection struct {
	ID           string         `json:"id"`
	Alias        string         `json:"alias"`
	Type         ConnectionType `json:"type"`
	Env          EnvType        `json:"env"`
	AccessMode   AccessMode     `json:"access_mode"`
	Host         string         `json:"host"`
	Port         int            `json:"port"`
	Username     string         `json:"username"`
	DatabaseName string         `json:"database_name"`
	BastionID    string         `json:"bastion_id"`
	BastionAlias string         `json:"bastion_alias,omitempty"`
	Options      map[string]any `json:"options"`
	Description  string         `json:"description"`
	HasSecret    bool           `json:"has_secret"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
}

// ConnectionSecret holds sensitive credentials encrypted with AES-256-GCM.
type ConnectionSecret struct {
	Password       string `json:"password,omitempty"`
	PrivateKey     string `json:"private_key,omitempty"`
	PrivateKeyPath string `json:"private_key_path,omitempty"`
	Passphrase     string `json:"passphrase,omitempty"`
	ExtraSecret    string `json:"extra_secret,omitempty"`
}

// ConnectionWithSecret is only used internally by connectors (never serialized to HTTP/CLI/MCP).
type ConnectionWithSecret struct {
	Connection
	Secret ConnectionSecret
}

// ConnectionUpsertRequest is the payload for creating/updating a connection.
type ConnectionUpsertRequest struct {
	Alias        string            `json:"alias"`
	Type         ConnectionType    `json:"type"`
	Env          EnvType           `json:"env"`
	AccessMode   AccessMode        `json:"access_mode"`
	Host         string            `json:"host"`
	Port         int               `json:"port"`
	Username     string            `json:"username"`
	DatabaseName string            `json:"database_name"`
	BastionID    string            `json:"bastion_id"`
	Options      map[string]any    `json:"options"`
	Description  string            `json:"description"`
	Secret       *ConnectionSecret `json:"secret,omitempty"`
}

// GuardRule defines a regex blacklist rule.
type GuardRule struct {
	ID          string    `json:"id"`
	Scope       string    `json:"scope"`       // "global" or connection_id
	TargetType  string    `json:"target_type"` // "ssh" | "sql" | "redis" | "all"
	Pattern     string    `json:"pattern"`
	Description string    `json:"description"`
	Enabled     bool      `json:"enabled"`
	IsBuiltin   bool      `json:"is_builtin"`
	CreatedAt   time.Time `json:"created_at"`
}

// AuditLog records every AI or human execution.
type AuditLog struct {
	ID              int64     `json:"id"`
	ConnectionID    string    `json:"connection_id"`
	ConnectionAlias string    `json:"connection_alias"`
	ConnectionType  string    `json:"connection_type"`
	Source          string    `json:"source"` // "cli" | "mcp" | "web"
	CallerApp       string    `json:"caller_app,omitempty"`
	CallerPath      string    `json:"caller_path,omitempty"`
	CallerCwd       string    `json:"caller_cwd,omitempty"`
	ApprovalStatus  string    `json:"approval_status,omitempty"` // "auto" | "approved" | "approved_session" | "denied" | "timeout"
	Action          string    `json:"action"`                    // "exec" | "sftp_upload" | "sftp_download" | "file_write" | "file_delete" | "file_mkdir" | "file_rename" | "file_chmod" | "sql" | "schema" | "redis"
	Command         string    `json:"command"`
	Status          string    `json:"status"` // "success" | "error" | "blocked"
	BlockReason     string    `json:"block_reason"`
	ExitCode        int       `json:"exit_code"`
	DurationMs      int64     `json:"duration_ms"`
	OutputPreview   string    `json:"output_preview"`
	OutputFull      string    `json:"output_full,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

// AuditFilter controls querying audit_logs.
type AuditFilter struct {
	ConnectionAlias string
	Status          string
	Source          string
	CallerApp       string
	Keyword         string
	Limit           int
	Offset          int
}

// ApprovalPolicy controls when AI calls require human confirmation.
type ApprovalPolicy string

const (
	ApprovalAuto     ApprovalPolicy = "auto"      // auto-allow (guard rules still apply)
	ApprovalReadOnly ApprovalPolicy = "read-only" // auto-allow read-only; prompt on write/mutating actions
	ApprovalAlways   ApprovalPolicy = "always"    // prompt on every AI action
)

// ApprovalDecision is the human response to a pending approval request.
type ApprovalDecision string

const (
	DecisionApproveOnce    ApprovalDecision = "approve_once"
	DecisionApproveSession ApprovalDecision = "approve_session"
	DecisionDeny           ApprovalDecision = "deny"
)

// PendingApproval represents an in-flight AI command awaiting human authorization.
type PendingApproval struct {
	ID              string    `json:"id"`
	ConnectionID    string    `json:"connection_id"`
	ConnectionAlias string    `json:"connection_alias"`
	ConnectionType  string    `json:"connection_type"`
	ConnectionEnv   string    `json:"connection_env"`
	AccessMode      string    `json:"access_mode"`
	Source          string    `json:"source"`
	CallerApp       string    `json:"caller_app"`
	CallerPath      string    `json:"caller_path"`
	CallerPID       int       `json:"caller_pid"`
	CallerCwd       string    `json:"caller_cwd"`
	Action          string    `json:"action"`
	Command         string    `json:"command"`
	IsWrite         bool      `json:"is_write"`
	CreatedAt       time.Time `json:"created_at"`
	ExpiresAt       time.Time `json:"expires_at"`
}

// CallerACLMode controls live per-caller access overrides.
type CallerACLMode string

const (
	CallerACLInherit   CallerACLMode = "inherit"
	CallerACLReadOnly  CallerACLMode = "read-only"
	CallerACLReadWrite CallerACLMode = "read-write"
	CallerACLDeny      CallerACLMode = "deny"
)

// ActiveCaller tracks a live CLI/MCP caller observed by the daemon.
type ActiveCaller struct {
	Key         string    `json:"key"` // caller_app + "|" + caller_cwd
	App         string    `json:"app"`
	Path        string    `json:"path"`
	Cwd         string    `json:"cwd"`
	PID         int       `json:"pid"`
	Source      string    `json:"source"` // cli | mcp
	Paused      bool      `json:"paused"` // global kill-switch for this caller
	LastSeen    time.Time `json:"last_seen"`
	LastCommand string    `json:"last_command"`
	LastAlias   string    `json:"last_alias"`
	CallCount   int       `json:"call_count"`
}

// CallerACLRule defines a live or persistent access override for a caller and connection.
type CallerACLRule struct {
	CallerKey    string        `json:"caller_key"`    // "Cursor|/path" or "Cursor|*"
	ConnectionID string        `json:"connection_id"` // specific conn ID or "*"
	Mode         CallerACLMode `json:"mode"`          // inherit | read-only | read-write | deny
	Persist      bool          `json:"persist"`
	UpdatedAt    time.Time     `json:"updated_at"`
}

// GuardSettings holds configurable truncation/timeout/proxy/approval/language settings.
type GuardSettings struct {
	SSHDefaultTimeoutSec  int             `json:"ssh_default_timeout_sec"`
	SSHMaxTimeoutSec      int             `json:"ssh_max_timeout_sec"`
	SSHMaxOutputBytes     int             `json:"ssh_max_output_bytes"`
	SQLMaxRows            int             `json:"sql_max_rows"`
	SQLMaxOutputBytes     int             `json:"sql_max_output_bytes"`
	IdleTimeoutMin        int             `json:"idle_timeout_min"`
	AuditRetentionDays    int             `json:"audit_retention_days"`    // default 7; 0 = keep forever
	DefaultProxyEnabled   bool            `json:"default_proxy_enabled"`
	DefaultProxyURL       string          `json:"default_proxy_url"`
	DefaultApprovalPolicy string          `json:"default_approval_policy"` // "auto" | "read-only" | "always"
	ApprovalTimeoutSec    int             `json:"approval_timeout_sec"`    // default 60
	ApprovalAutoFocus     bool            `json:"approval_auto_focus"`     // auto-show window when minimized to tray
	Language              string          `json:"language"`                // "auto" | "zh-CN" | "en-US"
	Theme                 string          `json:"theme,omitempty"`         // "dark" | "light"
	CustomGroups          []string        `json:"custom_groups,omitempty"` // user-created group names
	ConnOrder             []string        `json:"conn_order,omitempty"`    // drag-and-drop connection ID order
	ViewMode              string          `json:"view_mode,omitempty"`     // "grouped" | "flat"
	CallerACLRules        []CallerACLRule `json:"caller_acl_rules,omitempty"`
}

// DefaultGuardSettings returns sensible defaults per the design doc.
func DefaultGuardSettings() GuardSettings {
	return GuardSettings{
		SSHDefaultTimeoutSec:  30,
		SSHMaxTimeoutSec:      300,
		SSHMaxOutputBytes:     32 * 1024,
		SQLMaxRows:            200,
		SQLMaxOutputBytes:     64 * 1024,
		IdleTimeoutMin:        0, // 0 = persistent (never auto-exit)
		AuditRetentionDays:    7, // keep last 7 days by default; 0 = keep forever
		DefaultApprovalPolicy: string(ApprovalReadOnly),
		ApprovalTimeoutSec:    60,
		ApprovalAutoFocus:     true,
		Language:              "auto",
	}
}

// VaultStatus describes the current master key & lock state.
type VaultStatus struct {
	Mode       string `json:"mode"`        // "keyring" | "keyfile" | "master_password"
	Locked     bool   `json:"locked"`
	KeyWarning string `json:"key_warning,omitempty"`
}

// ExecResult is the result of an SSH command execution.
type ExecResult struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	ExitCode   int    `json:"exit_code"`
	DurationMs int64  `json:"duration_ms"`
	Truncated  bool   `json:"truncated"`
	Hint       string `json:"hint,omitempty"`
}

// SQLResult is the result of a SQL query against ClickHouse/MySQL/Postgres.
type SQLResult struct {
	Columns    []string `json:"columns"`
	Rows       [][]any  `json:"rows"`
	RowCount   int      `json:"row_count"`
	DurationMs int64    `json:"duration_ms"`
	Truncated  bool     `json:"truncated"`
	Hint       string   `json:"hint,omitempty"`
}

// SchemaResult holds database/table metadata.
type SchemaResult struct {
	Databases   []string       `json:"databases,omitempty"`
	Tables      []TableInfo    `json:"tables,omitempty"`
	CreateTable string         `json:"create_table,omitempty"`
	Columns     []ColumnInfo   `json:"columns,omitempty"`
	Indexes     []IndexInfo    `json:"indexes,omitempty"`
}

type TableInfo struct {
	Name   string `json:"name"`
	Engine string `json:"engine,omitempty"`
	Rows   int64  `json:"rows,omitempty"`
	Comment string `json:"comment,omitempty"`
}

type ColumnInfo struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Nullable   bool   `json:"nullable"`
	PrimaryKey bool   `json:"primary_key,omitempty"`
	Default    string `json:"default,omitempty"`
	Comment    string `json:"comment,omitempty"`
}

type IndexInfo struct {
	Name       string `json:"name"`
	Definition string `json:"definition"`
}

// RedisResult is the result of a Redis command execution.
type RedisResult struct {
	Value      any    `json:"value"`
	Formatted  string `json:"formatted"`
	DurationMs int64  `json:"duration_ms"`
}

// FileEntry represents a remote file or directory in SFTP/FTP.
type FileEntry struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	IsDir     bool      `json:"is_dir"`
	IsSymlink bool      `json:"is_symlink"`
	Size      int64     `json:"size"`
	Mode      string    `json:"mode"` // e.g. "-rw-r--r--" or "drwxr-xr-x"
	ModTime   time.Time `json:"mod_time"`
}

// PTYSession represents an interactive SSH PTY session.
type PTYSession interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
	Wait() error
}

// FileOperator abstracts SFTP and FTP/FTPS file management operations.
type FileOperator interface {
	List(ctx context.Context, path string) ([]FileEntry, error)
	Upload(ctx context.Context, remotePath string, r io.Reader) (int64, error)
	Download(ctx context.Context, remotePath string, w io.Writer) (int64, error)
	ReadContent(ctx context.Context, remotePath string, maxBytes int64) ([]byte, error)
	WriteContent(ctx context.Context, remotePath string, data []byte) error
	Mkdir(ctx context.Context, remotePath string) error
	Rename(ctx context.Context, oldPath, newPath string) error
	Delete(ctx context.Context, remotePath string) error
	Chmod(ctx context.Context, remotePath string, mode uint32) error
	Close() error
}

// CheckDecision is the output of GuardChecker.
type CheckDecision struct {
	Allowed bool
	Reason  string
	RuleID  string
}
