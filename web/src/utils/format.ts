import type { Connection, ConnectionType } from '../types/api'

export const CONNECTION_TYPE_META: Record<
  ConnectionType,
  { label: string; shortLabel: string; defaultPort: number; badgeClass: string; dotClass: string }
> = {
  ssh: { label: 'SSH / SFTP', shortLabel: 'SSH', defaultPort: 22, badgeClass: 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-400 border-emerald-500/30', dotClass: 'bg-emerald-500' },
  ftp: { label: 'FTP / FTPS', shortLabel: 'FTP', defaultPort: 21, badgeClass: 'bg-amber-500/15 text-amber-600 dark:text-amber-400 border-amber-500/30', dotClass: 'bg-amber-500' },
  clickhouse: { label: 'ClickHouse', shortLabel: 'ClickHouse', defaultPort: 9000, badgeClass: 'bg-yellow-500/15 text-yellow-700 dark:text-yellow-400 border-yellow-500/30', dotClass: 'bg-yellow-500' },
  mysql: { label: 'MySQL', shortLabel: 'MySQL', defaultPort: 3306, badgeClass: 'bg-sky-500/15 text-sky-600 dark:text-sky-400 border-sky-500/30', dotClass: 'bg-sky-500' },
  postgres: { label: 'PostgreSQL', shortLabel: 'PostgreSQL', defaultPort: 5432, badgeClass: 'bg-indigo-500/15 text-indigo-600 dark:text-indigo-400 border-indigo-500/30', dotClass: 'bg-indigo-500' },
  sqlite: { label: 'SQLite', shortLabel: 'SQLite', defaultPort: 0, badgeClass: 'bg-sky-400/15 text-sky-600 dark:text-sky-300 border-sky-400/30', dotClass: 'bg-sky-400' },
  redis: { label: 'Redis', shortLabel: 'Redis', defaultPort: 6379, badgeClass: 'bg-rose-500/15 text-rose-600 dark:text-rose-400 border-rose-500/30', dotClass: 'bg-rose-500' },
}

export interface DataSourcePreset {
  id: string; label: string; baseType: ConnectionType; defaultPort: number; dialect?: string; category: 'server' | 'sql' | 'kv'
}

const PINNED_PRESETS: DataSourcePreset[] = [
  { id: 'ssh', label: 'SSH / SFTP', baseType: 'ssh', defaultPort: 22, category: 'server' },
  { id: 'ftp', label: 'FTP / FTPS', baseType: 'ftp', defaultPort: 21, category: 'server' },
  { id: 'mysql', label: 'MySQL', baseType: 'mysql', defaultPort: 3306, category: 'sql' },
  { id: 'redis', label: 'Redis', baseType: 'redis', defaultPort: 6379, category: 'kv' },
]

const OTHER_PRESETS: DataSourcePreset[] = [
  { id: 'redshift', label: 'Amazon Redshift', baseType: 'postgres', defaultPort: 5439, dialect: 'redshift', category: 'sql' },
  { id: 'doris', label: 'Apache Doris', baseType: 'mysql', defaultPort: 9030, dialect: 'doris', category: 'sql' },
  { id: 'aurora_mysql', label: 'Aurora MySQL', baseType: 'mysql', defaultPort: 3306, dialect: 'aurora_mysql', category: 'sql' },
  { id: 'clickhouse', label: 'ClickHouse', baseType: 'clickhouse', defaultPort: 9000, category: 'sql' },
  { id: 'cockroachdb', label: 'CockroachDB', baseType: 'postgres', defaultPort: 26257, dialect: 'cockroachdb', category: 'sql' },
  { id: 'greenplum', label: 'Greenplum', baseType: 'postgres', defaultPort: 5432, dialect: 'greenplum', category: 'sql' },
  { id: 'mariadb', label: 'MariaDB', baseType: 'mysql', defaultPort: 3306, dialect: 'mariadb', category: 'sql' },
  { id: 'neon', label: 'Neon', baseType: 'postgres', defaultPort: 5432, dialect: 'neon', category: 'sql' },
  { id: 'oceanbase', label: 'OceanBase', baseType: 'mysql', defaultPort: 2881, dialect: 'oceanbase', category: 'sql' },
  { id: 'postgres', label: 'PostgreSQL', baseType: 'postgres', defaultPort: 5432, category: 'sql' },
  { id: 'sqlite', label: 'SQLite', baseType: 'sqlite', defaultPort: 0, category: 'sql' },
  { id: 'starrocks', label: 'StarRocks', baseType: 'mysql', defaultPort: 9030, dialect: 'starrocks', category: 'sql' },
  { id: 'supabase', label: 'Supabase', baseType: 'postgres', defaultPort: 5432, dialect: 'supabase', category: 'sql' },
  { id: 'tidb', label: 'TiDB', baseType: 'mysql', defaultPort: 4000, dialect: 'tidb', category: 'sql' },
  { id: 'timescaledb', label: 'TimescaleDB', baseType: 'postgres', defaultPort: 5432, dialect: 'timescaledb', category: 'sql' },
  { id: 'yugabytedb', label: 'YugabyteDB', baseType: 'postgres', defaultPort: 5433, dialect: 'yugabytedb', category: 'sql' },
]

export const DATA_SOURCE_PRESETS: DataSourcePreset[] = [
  ...PINNED_PRESETS,
  ...[...OTHER_PRESETS].sort((a, b) => a.label.localeCompare(b.label, 'en', { sensitivity: 'base' })),
]

export interface PresetMeta extends DataSourcePreset { shortLabel: string; badgeClass: string; dotClass: string }

export function getPresetMeta(connOrType: Pick<Connection, 'type' | 'options'> | ConnectionType | string, dialect?: string): PresetMeta {
  const baseTypeStr = typeof connOrType === 'string' ? connOrType : connOrType.type
  const d = (dialect ?? (typeof connOrType === 'object' && typeof connOrType?.options?.dialect === 'string' ? connOrType.options.dialect : undefined))?.trim().toLowerCase()
  const preset = (d && DATA_SOURCE_PRESETS.find((p) => p.dialect === d || p.id === d)) || DATA_SOURCE_PRESETS.find((p) => p.id === baseTypeStr)
  const baseType = (preset?.baseType || baseTypeStr || 'mysql') as ConnectionType
  const meta = CONNECTION_TYPE_META[baseType] || CONNECTION_TYPE_META.mysql
  if (preset) return { ...preset, shortLabel: preset.dialect ? preset.label : meta.shortLabel, badgeClass: meta.badgeClass, dotClass: meta.dotClass }
  return {
    id: baseType, label: meta.label, shortLabel: meta.shortLabel, baseType, defaultPort: meta.defaultPort,
    category: baseType === 'ssh' || baseType === 'ftp' ? 'server' : baseType === 'redis' ? 'kv' : 'sql',
    badgeClass: meta.badgeClass, dotClass: meta.dotClass,
  }
}

const CUSTOM_GROUP_PALETTE = [
  'bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 border-indigo-500/30',
  'bg-cyan-500/15 text-cyan-600 dark:text-cyan-300 border-cyan-500/30',
  'bg-emerald-500/15 text-emerald-600 dark:text-emerald-300 border-emerald-500/30',
  'bg-violet-500/15 text-violet-600 dark:text-violet-300 border-violet-500/30',
  'bg-sky-500/15 text-sky-600 dark:text-sky-300 border-sky-500/30',
  'bg-teal-500/15 text-teal-600 dark:text-teal-300 border-teal-500/30',
]

export const PRESET_GROUPS = ['默认', '开发', '测试', '生产']
const CUSTOM_GROUPS_KEY = 'tunno_custom_groups'

export function loadCustomGroups(): string[] {
  try {
    const parsed = JSON.parse(localStorage.getItem(CUSTOM_GROUPS_KEY) || '[]')
    if (Array.isArray(parsed)) return parsed.filter((x): x is string => typeof x === 'string' && x.trim() !== '').map((x) => x.trim())
  } catch { /* ignore */ }
  return []
}

export function saveCustomGroups(groups: string[]): void {
  try { localStorage.setItem(CUSTOM_GROUPS_KEY, JSON.stringify([...new Set(groups.map((g) => g.trim()).filter(Boolean))])) } catch { /* ignore */ }
}

export function getGroupMeta(group: string): { label: string; badgeClass: string } {
  const g = (group || '').trim() || '默认'
  const lower = g.toLowerCase()
  if (lower === 'prod' || lower === 'production' || g === '生产')
    return { label: g === 'prod' ? 'PROD' : g, badgeClass: 'bg-rose-500/15 text-rose-600 dark:text-rose-300 border-rose-500/30' }
  if (lower === 'staging' || lower === 'pre' || g === '预发' || g === '测试')
    return { label: g === 'staging' ? 'STAGING' : g, badgeClass: 'bg-amber-500/15 text-amber-600 dark:text-amber-300 border-amber-500/30' }
  if (lower === 'dev' || lower === 'default' || g === '开发' || g === '默认')
    return { label: g === 'dev' ? 'DEV' : g, badgeClass: 'bg-slate-500/15 text-slate-600 dark:text-slate-300 border-slate-500/30' }
  let hash = 0
  for (let i = 0; i < g.length; i++) hash = (hash * 31 + g.charCodeAt(i)) >>> 0
  return { label: g, badgeClass: CUSTOM_GROUP_PALETTE[hash % CUSTOM_GROUP_PALETTE.length] }
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '-'
  if (bytes === 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / Math.pow(1024, idx)
  return `${val >= 10 || idx === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[idx]}`
}

export function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return '-'
  if (ms < 1000) return `${ms}ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(2)}s`
  return `${Math.floor(ms / 60_000)}m ${Math.floor((ms % 60_000) / 1000)}s`
}

export function formatUptime(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) return '-'
  const d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600)
  const m = Math.floor((sec % 3600) / 60), s = Math.floor(sec % 60)
  if (d > 0) return `${d}d ${h}h ${m}m`
  if (h > 0) return `${h}h ${m}m ${s}s`
  if (m > 0) return `${m}m ${s}s`
  return `${s}s`
}

export function formatDateTime(iso: string): string {
  if (!iso) return '-'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })
}

export async function copyToClipboard(text: string): Promise<boolean> {
  try { await navigator.clipboard.writeText(text); return true } catch {
    try {
      const ta = document.createElement('textarea')
      ta.value = text; ta.style.position = 'fixed'; ta.style.opacity = '0'
      document.body.appendChild(ta); ta.select(); document.execCommand('copy'); document.body.removeChild(ta)
      return true
    } catch { return false }
  }
}

export const joinRemotePath = (dir: string, name: string): string =>
  `${dir.endsWith('/') ? dir.slice(0, -1) : dir}/${name.startsWith('/') ? name.slice(1) : name}`
