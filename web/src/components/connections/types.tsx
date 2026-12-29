import React from 'react'
import { Database, FolderOpen, Terminal, Zap } from 'lucide-react'
import type { AccessMode, ApprovalPolicy, Connection, ConnectionSecret, ConnectionType, ConnectionUpsertRequest } from '../../types/api'
import { CONNECTION_TYPE_META } from '../../utils/format'
import type { I18nContextValue } from '../../i18n'

export type ProxyMode = 'inherit' | 'direct' | 'custom'
export const DIRECT_BASTION_SENTINEL = '__direct__'
export const FOLLOW_GLOBAL_APPROVAL_SENTINEL = '__global__'
export const ORDER_STORAGE_KEY = 'tunno_conn_order'
export const VIEW_MODE_KEY = 'tunno_conn_view_mode'
export const FORM_LABEL_CLS = 'block text-[11px] font-medium text-muted-foreground mb-1'

export interface ConnectionFormState {
  alias: string; type: ConnectionType; dialect: string; group: string; access_mode: AccessMode
  approval_policy: '' | ApprovalPolicy; host: string; port: number; username: string
  database_name: string; bastion_id: string; description: string; proxy_mode: ProxyMode
  proxy_url: string; ssh_auth_type: 'password' | 'private_key' | 'private_key_path' | 'ssh_agent'
  ftp_tls_mode: 'none' | 'explicit' | 'implicit'; ftp_passive: boolean; ch_protocol: 'native' | 'http'
  tls: boolean; pg_sslmode: 'disable' | 'require' | 'verify-ca' | 'verify-full'
  password: string; private_key: string; private_key_path: string; passphrase: string
}

export function loadConnOrder(): string[] {
  try {
    const parsed = JSON.parse(localStorage.getItem(ORDER_STORAGE_KEY) || '[]')
    if (Array.isArray(parsed)) return parsed.filter((x): x is string => typeof x === 'string')
  } catch { /* ignore */ }
  return []
}

export function saveConnOrder(order: string[]): void {
  try { localStorage.setItem(ORDER_STORAGE_KEY, JSON.stringify(order)) } catch { /* ignore */ }
}

export function loadViewMode(): 'grouped' | 'flat' {
  try {
    const v = localStorage.getItem(VIEW_MODE_KEY)
    if (v === 'flat' || v === 'grouped') return v
  } catch { /* ignore */ }
  return 'grouped'
}

export function getEnterActionMeta(type: ConnectionType, t: I18nContextValue['t']): { label: string; icon: React.ReactNode } {
  if (type === 'ssh') return { label: t('connections.enterTerminal'), icon: <Terminal className="w-3 h-3" /> }
  if (type === 'ftp') return { label: t('connections.enterFiles'), icon: <FolderOpen className="w-3 h-3" /> }
  if (type === 'redis') return { label: t('connections.enterRedis'), icon: <Zap className="w-3 h-3" /> }
  return { label: t('connections.enterSQL'), icon: <Database className="w-3 h-3" /> }
}

export const toUpsert = (c: Connection, overrides?: Partial<ConnectionUpsertRequest>): ConnectionUpsertRequest => ({
  alias: c.alias, type: c.type, env: c.env, access_mode: c.access_mode, host: c.host, port: c.port,
  username: c.username, database_name: c.database_name, bastion_id: c.bastion_id,
  options: c.options || {}, description: c.description, ...overrides,
})

export function defaultFormState(defaultGroup = '默认'): ConnectionFormState {
  return {
    alias: '', type: 'ssh', dialect: '', group: defaultGroup, access_mode: 'read-only', approval_policy: '',
    host: '', port: 22, username: 'root', database_name: '', bastion_id: '', description: '',
    proxy_mode: 'inherit', proxy_url: '', ssh_auth_type: 'password', ftp_tls_mode: 'none', ftp_passive: true,
    ch_protocol: 'native', tls: false, pg_sslmode: 'disable',
    password: '', private_key: '', private_key_path: '~/.ssh/id_rsa', passphrase: '',
  }
}

export function connectionToForm(conn: Connection): ConnectionFormState {
  const o = conn.options || {}
  const proxy_mode: ProxyMode =
    o.proxy_mode === 'inherit' || o.proxy_mode === 'direct' || o.proxy_mode === 'custom'
      ? o.proxy_mode : typeof o.use_proxy === 'boolean' ? (o.use_proxy ? 'custom' : 'direct') : 'inherit'
  const approval_policy: '' | ApprovalPolicy =
    o.approval_policy === 'auto' || o.approval_policy === 'read-only' || o.approval_policy === 'always' ? o.approval_policy : ''
  return {
    alias: conn.alias, type: conn.type, dialect: typeof o.dialect === 'string' ? o.dialect : '',
    group: conn.env || '默认', access_mode: conn.access_mode, approval_policy,
    host: conn.host, port: conn.port, username: conn.username || '', database_name: conn.database_name || '',
    bastion_id: conn.bastion_id || '', description: conn.description || '',
    proxy_mode, proxy_url: typeof o.proxy_url === 'string' ? o.proxy_url : '',
    ssh_auth_type: (o.ssh_auth_type as ConnectionFormState['ssh_auth_type']) || 'password',
    ftp_tls_mode: (o.tls_mode as ConnectionFormState['ftp_tls_mode']) || 'none',
    ftp_passive: o.passive !== false,
    ch_protocol: (o.protocol as ConnectionFormState['ch_protocol']) || 'native',
    tls: Boolean(o.tls),
    pg_sslmode: (o.sslmode as ConnectionFormState['pg_sslmode']) || 'disable',
    password: '', private_key: '', private_key_path: '', passphrase: '',
  }
}

export function formToPayload(form: ConnectionFormState, isEdit: boolean): ConnectionUpsertRequest {
  const isSQLite = form.type === 'sqlite'
  const options: Record<string, unknown> = isSQLite ? {} : { proxy_mode: form.proxy_mode }
  if (form.approval_policy) options.approval_policy = form.approval_policy
  if (!isSQLite && form.proxy_mode === 'custom' && form.proxy_url.trim()) options.proxy_url = form.proxy_url.trim()
  if (form.type === 'ssh') options.ssh_auth_type = form.ssh_auth_type
  else if (form.type === 'ftp') { options.tls_mode = form.ftp_tls_mode; options.passive = form.ftp_passive }
  else if (form.type === 'clickhouse') { options.protocol = form.ch_protocol; options.tls = form.tls }
  else if (form.type === 'mysql' || form.type === 'redis') options.tls = form.tls
  else if (form.type === 'postgres') options.sslmode = form.pg_sslmode
  if (form.dialect.trim()) options.dialect = form.dialect.trim()

  const secret: ConnectionSecret = {}
  if (!isSQLite) {
    if (form.password) secret.password = form.password
    if (form.type === 'ssh' && form.ssh_auth_type === 'private_key' && form.private_key) secret.private_key = form.private_key
    if (form.type === 'ssh' && form.ssh_auth_type === 'private_key_path' && form.private_key_path) secret.private_key_path = form.private_key_path
    if (form.type === 'ssh' && form.passphrase) secret.passphrase = form.passphrase
  }
  const hasNewSecret = Object.keys(secret).length > 0

  return {
    alias: form.alias.trim(), type: form.type, env: form.group.trim() || '默认', access_mode: form.access_mode,
    host: isSQLite ? form.host.trim() || 'local' : form.host.trim(),
    port: isSQLite ? 0 : Number(form.port) || CONNECTION_TYPE_META[form.type].defaultPort,
    username: isSQLite ? '' : form.username.trim(), database_name: form.database_name.trim(),
    bastion_id: isSQLite ? '' : form.bastion_id, options, description: form.description.trim(),
    ...(hasNewSecret ? { secret } : isEdit ? {} : { secret: {} }),
  }
}
