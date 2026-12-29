import type {
  AccessMode, ApiErrorBody, ApprovalDecision, AuditFilterParams, AuditListResponse, AuditLog,
  CallerACLMode, CallersSnapshot, Connection, ConnectionSecret, ConnectionUpsertRequest,
  DaemonStatus, ExecResult, FileContentResponse, FileListResponse, FileUploadResponse,
  GenerateRuleResponse, GuardRule, GuardRuleCreateRequest, GuardRulePatchRequest, GuardSettings,
  HealthResponse, PendingApproval, PromptsResponse, RedisResult, SchemaResult, SQLResult,
  TestConnectionResponse, UIPrefsPatch, VaultStatus,
} from '../types/api'

export class ApiError extends Error {
  status: number
  code?: string
  reason?: string
  constructor(status: number, message: string, code?: string, reason?: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.reason = reason
  }
}

let inMemoryToken: string | null = null
const vaultLockedListeners = new Set<() => void>()

export function initSessionTokenFromUrl(): string | null {
  try {
    const url = new URL(window.location.href)
    const token = url.searchParams.get('token')
    if (token) {
      inMemoryToken = token
      url.searchParams.delete('token')
      const q = url.searchParams.toString()
      window.history.replaceState({}, document.title, url.pathname + (q ? `?${q}` : '') + url.hash)
      return token
    }
  } catch { /* ignore */ }
  return inMemoryToken
}

export const getSessionToken = (): string | null => inMemoryToken
export const onVaultLocked = (fn: () => void): (() => void) => {
  vaultLockedListeners.add(fn)
  return () => { vaultLockedListeners.delete(fn) }
}
const notifyVaultLocked = () => vaultLockedListeners.forEach((fn) => fn())

const buildAuthHeaders = (extra?: Record<string, string>): Record<string, string> => ({
  'X-Source': 'web',
  ...(inMemoryToken ? { Authorization: `Bearer ${inMemoryToken}` } : {}),
  ...extra,
})

async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
  const base = options.body instanceof FormData ? buildAuthHeaders() : buildAuthHeaders({ 'Content-Type': 'application/json' })
  const res = await fetch(path, {
    credentials: 'include',
    ...options,
    headers: { ...base, ...(options.headers as Record<string, string> | undefined) },
  })
  if (res.status === 204) return undefined as T

  let data: unknown = null
  if ((res.headers.get('content-type') || '').includes('application/json')) {
    try { data = await res.json() } catch { data = null }
  } else {
    const text = await res.text()
    data = text ? { error: text } : null
  }

  if (!res.ok) {
    const body = (data || {}) as Partial<ApiErrorBody>
    if (res.status === 423 || body.code === 'VAULT_LOCKED') notifyVaultLocked()
    throw new ApiError(res.status, body.error || `Request failed (${res.status})`, body.code, body.reason)
  }
  return data as T
}

const enc = encodeURIComponent
const conn = (id: string, sub = '') => `/api/connections/${enc(id)}${sub}`
const get = <T>(p: string) => request<T>(p)
const send = <T>(method: string, p: string, body?: unknown) =>
  request<T>(p, { method, ...(body !== undefined ? { body: JSON.stringify(body) } : {}) })
const post = <T>(p: string, b?: unknown) => send<T>('POST', p, b)
const put = <T>(p: string, b?: unknown) => send<T>('PUT', p, b)
const patch = <T>(p: string, b?: unknown) => send<T>('PATCH', p, b)
const del = <T>(p: string) => send<T>('DELETE', p)

function qs(params: Record<string, string | number | undefined | null>): string {
  const sp = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== '') sp.set(k, String(v))
  }
  const s = sp.toString()
  return s ? `?${s}` : ''
}

export function buildTerminalWebSocketUrl(connId: string, cols?: number, rows?: number, termId?: string): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  const query = qs({
    token: inMemoryToken || undefined,
    cols: cols && cols > 0 ? cols : undefined,
    rows: rows && rows > 0 ? rows : undefined,
    term_id: termId || undefined,
  })
  return `${proto}//${window.location.host}${conn(connId, '/terminal')}${query}`
}

export function buildFileDownloadUrl(connId: string, remotePath: string): string {
  const sp = new URLSearchParams({ path: remotePath })
  if (inMemoryToken) sp.set('token', inMemoryToken)
  return `${conn(connId, '/files/download')}?${sp.toString()}`
}

export const api = {
  health: () => get<HealthResponse>('/health'),

  listConnections: (params?: { type?: string; env?: string }) =>
    get<Connection[]>(`/api/connections${qs({ type: params?.type, env: params?.env })}`),
  getConnection: (id: string) => get<Connection>(conn(id)),
  getConnectionSecret: (id: string) => get<ConnectionSecret>(conn(id, '/secret')),
  createConnection: (payload: ConnectionUpsertRequest) => post<Connection>('/api/connections', payload),
  updateConnection: (id: string, payload: ConnectionUpsertRequest) => put<Connection>(conn(id), payload),
  patchAccessMode: (id: string, accessMode: AccessMode) => patch<Connection>(conn(id, '/access-mode'), { access_mode: accessMode }),
  deleteConnection: (id: string) => del<void>(conn(id)),
  testConnection: (id: string) => post<TestConnectionResponse>(conn(id, '/test')),
  testConnectionDraft: (payload: ConnectionUpsertRequest) => post<TestConnectionResponse>('/api/connections/test-draft', payload),

  execSSH: (id: string, command: string, timeout?: number) =>
    post<ExecResult>(conn(id, '/exec'), { command, ...(timeout ? { timeout } : {}) }),
  execSQL: (id: string, query: string, limit?: number) =>
    post<SQLResult>(conn(id, '/sql'), { query, ...(limit ? { limit } : {}) }),
  getSchema: (id: string, params?: { database?: string; table?: string }) =>
    get<SchemaResult>(`${conn(id, '/schema')}${qs({ database: params?.database, table: params?.table })}`),
  execRedis: (id: string, args: string[]) => post<RedisResult>(conn(id, '/redis'), { args }),

  listFiles: (id: string, path: string) => get<FileListResponse>(`${conn(id, '/files')}${qs({ path })}`),
  uploadFiles(id: string, remoteDir: string, files: File[], onProgress?: (percent: number) => void): Promise<FileUploadResponse> {
    return new Promise((resolve, reject) => {
      const formData = new FormData()
      files.forEach((f) => formData.append('file', f))
      const xhr = new XMLHttpRequest()
      xhr.open('POST', `${conn(id, '/files/upload')}${qs({ path: remoteDir })}`)
      xhr.withCredentials = true
      xhr.setRequestHeader('X-Source', 'web')
      if (inMemoryToken) xhr.setRequestHeader('Authorization', `Bearer ${inMemoryToken}`)
      xhr.upload.onprogress = (ev) => {
        if (ev.lengthComputable && onProgress) onProgress(Math.round((ev.loaded / ev.total) * 100))
      }
      xhr.onload = () => {
        let body: unknown = null
        try { body = JSON.parse(xhr.responseText) } catch { body = { error: xhr.responseText } }
        if (xhr.status >= 200 && xhr.status < 300) return resolve(body as FileUploadResponse)
        const err = (body || {}) as Partial<ApiErrorBody>
        if (xhr.status === 423 || err.code === 'VAULT_LOCKED') notifyVaultLocked()
        reject(new ApiError(xhr.status, err.error || `Upload failed (${xhr.status})`, err.code, err.reason))
      }
      xhr.onerror = () => reject(new ApiError(0, 'Network error during file upload'))
      xhr.send(formData)
    })
  },
  readFileContent: (id: string, path: string) => get<FileContentResponse>(`${conn(id, '/files/content')}${qs({ path })}`),
  writeFileContent: (id: string, path: string, content: string) => put<{ ok: boolean }>(conn(id, '/files/content'), { path, content }),
  mkdir: (id: string, path: string) => post<{ ok: boolean }>(conn(id, '/files/mkdir'), { path }),
  renameFile: (id: string, oldPath: string, newPath: string) =>
    post<{ ok: boolean }>(conn(id, '/files/rename'), { old_path: oldPath, new_path: newPath }),
  deleteFile: (id: string, path: string) => post<{ ok: boolean }>(conn(id, '/files/delete'), { path }),
  chmodFile: (id: string, path: string, mode: string) => post<{ ok: boolean }>(conn(id, '/files/chmod'), { path, mode }),

  listAuditLogs: (p?: AuditFilterParams) =>
    get<AuditListResponse>(`/api/audit${qs({ alias: p?.alias, status: p?.status, source: p?.source, caller_app: p?.caller_app, keyword: p?.keyword, limit: p?.limit, offset: p?.offset })}`),
  getAuditLog: (id: number) => get<AuditLog>(`/api/audit/${id}`),

  listGuardRules: () => get<GuardRule[]>('/api/guard-rules'),
  createGuardRule: (payload: GuardRuleCreateRequest) => post<GuardRule>('/api/guard-rules', payload),
  patchGuardRule: (id: string, payload: GuardRulePatchRequest) => patch<GuardRule>(`/api/guard-rules/${enc(id)}`, payload),
  deleteGuardRule: (id: string) => del<void>(`/api/guard-rules/${enc(id)}`),

  getSettings: () => get<GuardSettings>('/api/settings'),
  updateSettings: (payload: GuardSettings) => put<GuardSettings>('/api/settings', payload),
  patchUIPrefs: (payload: UIPrefsPatch) => patch<GuardSettings>('/api/settings/ui', payload),

  getVaultStatus: () => get<VaultStatus>('/api/vault/status'),
  enableMasterPassword: (password: string) => post<VaultStatus>('/api/vault/master-password/enable', { password }),
  disableMasterPassword: (password: string) => post<VaultStatus>('/api/vault/master-password/disable', { password }),
  lockVault: () => post<VaultStatus>('/api/vault/lock'),
  unlockVault: (password: string) => post<VaultStatus>('/api/vault/unlock', { password }),

  getDaemonStatus: () => get<DaemonStatus>('/api/daemon/status'),
  stopDaemon: () => post<{ ok: boolean }>('/api/daemon/stop'),
  setDaemonLanguage: (language: string) => post<{ ok: boolean }>('/api/daemon/language', { language }),

  listApprovals: () => get<PendingApproval[]>('/api/approvals'),
  resolveApproval: (id: string, decision: ApprovalDecision) => post<{ ok: boolean }>(`/api/approvals/${enc(id)}/resolve`, { decision }),

  getPrompts: () => get<PromptsResponse>('/api/prompts'),
  generateRule: (target: string, dir: string) => post<GenerateRuleResponse>('/api/prompts/generate-rule', { target, dir }),

  listCallers: () => get<CallersSnapshot>('/api/callers'),
  setCallerACL: (payload: { caller_key: string; connection_id: string; mode: CallerACLMode; persist: boolean }) =>
    put<{ ok: boolean }>('/api/callers/acl', payload),
  setCallerPaused: (caller_key: string, paused: boolean) => post<{ ok: boolean }>('/api/callers/pause', { caller_key, paused }),
  deleteCallerACL: (caller_key: string, connection_id: string) =>
    del<{ ok: boolean }>(`/api/callers/acl${qs({ caller_key, connection_id })}`),

  exportTransfer: (payload: { include_secrets?: boolean; include_rules?: boolean; include_settings?: boolean; passphrase?: string }) =>
    post<{ text: string; encrypted: boolean; connection_count: number; rule_count: number; group_count: number; includes_secrets: boolean }>('/api/transfer/export', payload),
  importTransfer: (payload: { text: string; passphrase?: string; conflict?: 'skip' | 'overwrite' }) =>
    post<{ created_connections: number; updated_connections: number; skipped_connections: number; imported_rules: number; settings_updated: boolean }>('/api/transfer/import', payload),
}
