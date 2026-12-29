import type { Connection, SQLResult } from '../../types/api'

export function readNumPref(key: string, fallback: number, min: number, max: number): number {
  try {
    const raw = localStorage.getItem(key)
    const n = raw ? Number(raw) : NaN
    if (Number.isFinite(n)) return Math.min(max, Math.max(min, n))
  } catch { /* ignore */ }
  return fallback
}

export function quoteSQLIdent(connType: Connection['type'], ident: string): string {
  return connType === 'postgres' || connType === 'sqlite'
    ? `"${ident.replace(/"/g, '""')}"`
    : `\`${ident.replace(/`/g, '``')}\``
}

export function quoteSQLTable(connType: Connection['type'], db: string, table: string): string {
  return db ? `${quoteSQLIdent(connType, db)}.${quoteSQLIdent(connType, table)}` : quoteSQLIdent(connType, table)
}

export function formatSQLValue(val: unknown): string {
  if (val === null || val === undefined) return 'NULL'
  if (typeof val === 'boolean') return val ? 'TRUE' : 'FALSE'
  if (typeof val === 'number') return Number.isFinite(val) ? String(val) : 'NULL'
  const str = typeof val === 'object' ? JSON.stringify(val) : String(val)
  return `'${str.replace(/'/g, "''")}'`
}

const buildWherePK = (connType: Connection['type'], pkCols: string[], origRow: Record<string, unknown>) =>
  pkCols.map((pk) => {
    const val = origRow[pk], col = quoteSQLIdent(connType, pk)
    return val === null || val === undefined ? `${col} IS NULL` : `${col} = ${formatSQLValue(val)}`
  }).join(' AND ')

export function buildUpdateSQL(
  connType: Connection['type'], db: string, table: string, pkCols: string[],
  origRow: Record<string, unknown>, changes: Record<string, unknown>,
): string {
  const setClause = Object.entries(changes).map(([col, val]) => `${quoteSQLIdent(connType, col)} = ${formatSQLValue(val)}`).join(', ')
  return `UPDATE ${quoteSQLTable(connType, db, table)} SET ${setClause} WHERE ${buildWherePK(connType, pkCols, origRow)};`
}

export function buildInsertSQL(
  connType: Connection['type'], db: string, table: string, columns: string[], newRow: Record<string, unknown>,
): string {
  const tbl = quoteSQLTable(connType, db, table)
  const cols = columns.filter((col) => Object.prototype.hasOwnProperty.call(newRow, col) && newRow[col] !== undefined)
  if (!cols.length) return `INSERT INTO ${tbl} DEFAULT VALUES;`
  return `INSERT INTO ${tbl} (${cols.map((c) => quoteSQLIdent(connType, c)).join(', ')}) VALUES (${cols.map((c) => formatSQLValue(newRow[c])).join(', ')});`
}

export function buildDeleteSQL(
  connType: Connection['type'], db: string, table: string, pkCols: string[], origRow: Record<string, unknown>,
): string {
  return `DELETE FROM ${quoteSQLTable(connType, db, table)} WHERE ${buildWherePK(connType, pkCols, origRow)};`
}

export function buildSelectDataSQL(
  connType: Connection['type'], db: string, table: string,
  opts: { where?: string; orderBy?: string; limit: number; offset: number },
): string {
  const parts = [`SELECT * FROM ${quoteSQLTable(connType, db, table)}`]
  if (opts.where?.trim()) parts.push(`WHERE ${opts.where.trim()}`)
  if (opts.orderBy?.trim()) parts.push(`ORDER BY ${opts.orderBy.trim()}`)
  parts.push(`LIMIT ${opts.limit} OFFSET ${opts.offset}`)
  return `${parts.join(' ')};`
}

export function sqlResultToCSV(res: SQLResult): string {
  const esc = (v: unknown) => {
    const s = v === null || v === undefined ? '' : String(v)
    return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  return [res.columns.map(esc).join(','), ...res.rows.map((row) => row.map(esc).join(','))].join('\n')
}

export function sqlResultToJSON(res: SQLResult): string {
  return JSON.stringify(res.rows.map((row) => Object.fromEntries(res.columns.map((col, i) => [col, row[i]]))), null, 2)
}
