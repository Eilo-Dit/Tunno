export type ConnectionType = 'ssh' | 'ftp' | 'clickhouse' | 'mysql' | 'postgres' | 'sqlite' | 'redis'
export type EnvType = string
export type AccessMode = 'read-only' | 'read-write'
export type ApprovalPolicy = 'auto' | 'read-only' | 'always'
export type ApprovalDecision = 'approve_once' | 'approve_session' | 'deny'
export type AuditSource = 'cli' | 'mcp' | 'web'
export type AuditStatus = 'success' | 'error' | 'blocked'
export type VaultMode = 'keyring' | 'keyfile' | 'master_password'
export type CallerACLMode = 'inherit' | 'read-only' | 'read-write' | 'deny'

export interface PendingApproval {
  id: string; connection_id: string; connection_alias: string; connection_type: string
  connection_env?: string; env?: string; access_mode?: string; source: string; action: string
  command: string; is_write: boolean; caller_app: string; caller_path: string; caller_pid: number
  caller_cwd: string; created_at: string; expires_at: string
}

export interface Connection {
  id: string; alias: string; type: ConnectionType; env: EnvType; access_mode: AccessMode
  host: string; port: number; username: string; database_name: string; bastion_id: string
  bastion_alias?: string; options: Record<string, unknown>; description: string
  has_secret: boolean; created_at: string; updated_at: string
}

export interface ConnectionSecret {
  password?: string; private_key?: string; private_key_path?: string; passphrase?: string; extra_secret?: string
}

export interface ConnectionUpsertRequest {
  alias: string; type: ConnectionType; env: EnvType; access_mode: AccessMode
  host: string; port: number; username: string; database_name: string; bastion_id: string
  options: Record<string, unknown>; description: string; secret?: ConnectionSecret
}

export interface TestConnectionResponse { ok: boolean; latency_ms?: number; message?: string; error?: string }
export interface ExecResult { stdout: string; stderr: string; exit_code: number; duration_ms: number; truncated: boolean; hint?: string }
export interface SQLResult { columns: string[]; rows: unknown[][]; row_count: number; duration_ms: number; truncated: boolean; hint?: string }
export interface TableInfo { name: string; engine?: string; rows?: number; comment?: string }
export interface ColumnInfo { name: string; type: string; nullable: boolean; primary_key?: boolean; default?: string; comment?: string }
export interface IndexInfo { name: string; definition: string }
export interface SchemaResult { databases?: string[]; tables?: TableInfo[]; create_table?: string; columns?: ColumnInfo[]; indexes?: IndexInfo[] }
export interface RedisResult { value: unknown; formatted: string; duration_ms: number }
export interface FileEntry { name: string; path: string; is_dir: boolean; is_symlink: boolean; size: number; mode: string; mod_time: string }
export interface FileListResponse { path: string; entries: FileEntry[] }
export interface FileUploadItem { name: string; path: string; bytes: number }
export interface FileUploadResponse { uploaded: FileUploadItem[] }
export interface FileContentResponse { path: string; content: string; size: number }

export interface AuditLog {
  id: number; connection_id: string; connection_alias: string; connection_type: string
  source: AuditSource | string; action: string; command: string; status: AuditStatus | string
  block_reason: string; exit_code: number; duration_ms: number; output_preview: string
  output_full?: string; caller_app?: string; caller_path?: string; caller_cwd?: string
  approval_status?: string; created_at: string
}

export interface AuditListResponse { items: AuditLog[]; total: number }
export interface AuditFilterParams { alias?: string; status?: string; source?: string; caller_app?: string; keyword?: string; limit?: number; offset?: number }

export interface GuardRule {
  id: string; scope: string; target_type: 'ssh' | 'sql' | 'redis' | 'all' | string
  pattern: string; description: string; enabled: boolean; is_builtin: boolean; created_at: string
}
export interface GuardRuleCreateRequest { scope: string; target_type: string; pattern: string; description: string }
export interface GuardRulePatchRequest { enabled?: boolean; pattern?: string; description?: string }

export interface UIPrefsPatch {
  language?: string; theme?: 'dark' | 'light'; custom_groups?: string[]; conn_order?: string[]; view_mode?: 'grouped' | 'flat'
}

export interface GuardSettings extends UIPrefsPatch {
  ssh_default_timeout_sec: number; ssh_max_timeout_sec: number; ssh_max_output_bytes: number
  sql_max_rows: number; sql_max_output_bytes: number; idle_timeout_min: number; audit_retention_days: number
  default_proxy_enabled: boolean; default_proxy_url: string
  default_approval_policy?: ApprovalPolicy; approval_timeout_sec?: number; approval_auto_focus?: boolean
}

export interface VaultStatus { mode: VaultMode | string; locked: boolean; key_warning?: string }
export interface DaemonStatus { pid: number; port: number; uptime_sec: number; active_tunnels: number; version: string; data_dir: string }
export interface HealthResponse { status: string; pid: number; uptime_sec: number; active_tunnels: number; port: number }
export interface PromptsResponse { cli_prompt: string; mcp_prompt: string; mcp_config_stdio: Record<string, unknown>; mcp_config_http: Record<string, unknown>; rule_targets: string[] }
export interface GenerateRuleResponse { path: string; content: string }
export interface ApiErrorBody { error: string; code?: string; reason?: string }

export interface ActiveCaller {
  key: string; app: string; path: string; cwd: string; pid: number; source: string
  paused: boolean; last_seen: string; last_command: string; last_alias: string; call_count: number
}
export interface CallerACLRule { caller_key: string; connection_id: string; mode: CallerACLMode; persist: boolean; updated_at: string }
export interface CallersSnapshot { callers: ActiveCaller[]; rules: CallerACLRule[] }
