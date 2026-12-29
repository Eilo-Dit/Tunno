import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Play, RefreshCw, Plus, CopyPlus, Minus, Check, RotateCcw, ChevronLeft, ChevronRight,
  KeyRound, Lock, Info, ArrowUp, ArrowDown, ArrowUpDown, Filter, Copy, Code2, Pencil,
  Ban, Loader2, ShieldAlert, Sparkles,
} from 'lucide-react'
import { api, ApiError } from '../../api/client'
import type { ColumnInfo, Connection, SQLResult } from '../../types/api'
import { copyToClipboard, formatDuration } from '../../utils/format'
import { useI18n } from '../../i18n'
import { useToast } from '../Toast'
import { ContextMenu, type ContextMenuItem } from '../ContextMenu'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '../ui/dialog'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select'
import { Button } from '../ui/button'
import { buildDeleteSQL, buildInsertSQL, buildSelectDataSQL, buildUpdateSQL, formatSQLValue, quoteSQLIdent } from './sqlUtils'

interface SQLDataGridProps {
  connection: Connection
  database: string
  table: string
  columnsMeta: ColumnInfo[]
}

type RowKind = 'orig' | 'new'
interface AddedRow { id: string; values: Record<string, unknown> }
interface SelectedCell { kind: RowKind; rowIdx: number; colIdx: number }
interface EditingCell extends SelectedCell { colName: string; draft: string }
interface ModalEditState { kind: RowKind; rowIdx: number; colName: string; draft: string; isNull: boolean }

const hasOwn = (obj: Record<string, unknown> | undefined, k: string) => Boolean(obj && Object.prototype.hasOwnProperty.call(obj, k))
const cellToString = (val: unknown) => (val === null || val === undefined ? '' : typeof val === 'object' ? JSON.stringify(val) : String(val))
const escapeRe = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

function parseOrderBySingle(orderBy: string, colName: string, connType: Connection['type']): 'ASC' | 'DESC' | null {
  const trimmed = orderBy.trim()
  if (!trimmed) return null
  const m = trimmed.match(new RegExp(`^(?:${escapeRe(quoteSQLIdent(connType, colName))}|${escapeRe(colName)})(?:\\s+(ASC|DESC))?$`, 'i'))
  return m ? ((m[1]?.toUpperCase() as 'ASC' | 'DESC' | undefined) ?? 'ASC') : null
}

function coerceEditedValue(draft: string, colMeta?: ColumnInfo): unknown {
  if (!colMeta) return draft
  const t = colMeta.type.toLowerCase()
  if (draft !== '' && /(int|float|double|decimal|numeric|real)/.test(t)) {
    const n = Number(draft)
    if (Number.isFinite(n) && String(n) === draft.trim()) return n
  }
  if (t.includes('bool')) {
    const low = draft.trim().toLowerCase()
    if (low === 'true') return true
    if (low === 'false') return false
  }
  return draft
}

const FILTER_INPUT_CLS = 'w-full h-7 rounded border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#161618] pl-2 pr-6 text-xs font-mono text-[#1d1d1f] dark:text-[#ececef] placeholder:text-[#94928c] focus:outline-none focus:ring-1 focus:ring-indigo-500'
const TOOL_BTN_CLS = 'inline-flex items-center gap-1 h-7 px-2 rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#161618] text-[11px] text-[#3f3e3b] dark:text-[#dcdce1] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30] disabled:opacity-40'

let nextAddedRowSeq = 1

export const SQLDataGrid: React.FC<SQLDataGridProps> = ({ connection, database, table, columnsMeta }) => {
  const toast = useToast()
  const { t, locale } = useI18n()

  const [whereInput, setWhereInput] = useState('')
  const [appliedWhere, setAppliedWhere] = useState('')
  const [orderByInput, setOrderByInput] = useState('')
  const [appliedOrderBy, setAppliedOrderBy] = useState('')
  const [pageSize, setPageSize] = useState(50)
  const [page, setPage] = useState(1)
  const [queryNonce, setQueryNonce] = useState(0)

  const [loading, setLoading] = useState(false)
  const [result, setResult] = useState<SQLResult | null>(null)
  const [gridError, setGridError] = useState<{ message: string; blocked?: boolean; reason?: string } | null>(null)

  const [selectedCell, setSelectedCell] = useState<SelectedCell | null>(null)
  const [selectedRows, setSelectedRows] = useState<Set<string>>(new Set())
  const [lastSelectedOrigRow, setLastSelectedOrigRow] = useState<number | null>(null)
  const [editingCell, setEditingCell] = useState<EditingCell | null>(null)
  const [modalEdit, setModalEdit] = useState<ModalEditState | null>(null)

  const [editedCells, setEditedCells] = useState<Record<number, Record<string, unknown>>>({})
  const [addedRows, setAddedRows] = useState<AddedRow[]>([])
  const [deletedRows, setDeletedRows] = useState<Set<number>>(new Set())
  const [commitDialogOpen, setCommitDialogOpen] = useState(false)
  const [committing, setCommitting] = useState(false)
  const [ctxMenu, setCtxMenu] = useState<{ x: number; y: number; items: ContextMenuItem[] } | null>(null)
  const inlineInputRef = useRef<HTMLInputElement | null>(null)

  const colMetaMap = useMemo(() => new Map(columnsMeta.map((c) => [c.name, c])), [columnsMeta])
  const pkColumns = useMemo(() => columnsMeta.filter((c) => c.primary_key).map((c) => c.name), [columnsMeta])
  const isReadOnly = connection.access_mode === 'read-only'
  const canEdit = !isReadOnly && pkColumns.length > 0
  const columns = useMemo(() => (result?.columns.length ? result.columns : columnsMeta.map((c) => c.name)), [result, columnsMeta])

  const clearPending = useCallback(() => {
    setEditedCells({}); setAddedRows([]); setDeletedRows(new Set()); setEditingCell(null)
  }, [])

  useEffect(() => {
    setWhereInput(''); setAppliedWhere(''); setOrderByInput(''); setAppliedOrderBy('')
    setPage(1); setSelectedCell(null); clearPending()
  }, [connection.id, database, table, clearPending])

  const fetchData = useCallback(async (opts?: { where?: string; orderBy?: string; page?: number; pageSize?: number }) => {
    const p = opts?.page ?? page, ps = opts?.pageSize ?? pageSize
    const sql = buildSelectDataSQL(connection.type, database, table, {
      where: opts?.where ?? appliedWhere, orderBy: opts?.orderBy ?? appliedOrderBy, limit: ps, offset: (p - 1) * ps,
    })
    setLoading(true); setGridError(null)
    try {
      setResult(await api.execSQL(connection.id, sql, ps))
      clearPending()
    } catch (err) {
      setResult(null)
      setGridError(err instanceof ApiError
        ? { message: err.message, blocked: err.status === 403 || err.code === 'GUARD_BLOCKED', reason: err.reason }
        : { message: t('workbench.sqlExecFailed') })
    } finally { setLoading(false) }
  }, [connection.id, connection.type, database, table, appliedWhere, appliedOrderBy, page, pageSize, clearPending, t])

  useEffect(() => { void fetchData() }, [fetchData, queryNonce])
  useEffect(() => { if (editingCell && inlineInputRef.current) { inlineInputRef.current.focus(); inlineInputRef.current.select() } }, [editingCell])

  const rowToRecord = useCallback((row: unknown[]) => Object.fromEntries(columns.map((col, i) => [col, row[i]])), [columns])

  const pendingSQLs = useMemo(() => {
    if (!canEdit) return []
    const stmts: string[] = []
    const rows = result?.rows ?? []
    for (const rIdx of Array.from(deletedRows).sort((a, b) => a - b)) {
      if (rows[rIdx]) stmts.push(buildDeleteSQL(connection.type, database, table, pkColumns, rowToRecord(rows[rIdx])))
    }
    for (const rIdx of Object.keys(editedCells).map(Number).sort((a, b) => a - b)) {
      if (deletedRows.has(rIdx)) continue
      const row = rows[rIdx], changes = editedCells[rIdx]
      if (row && changes && Object.keys(changes).length) stmts.push(buildUpdateSQL(connection.type, database, table, pkColumns, rowToRecord(row), changes))
    }
    for (const added of addedRows) stmts.push(buildInsertSQL(connection.type, database, table, columns, added.values))
    return stmts
  }, [canEdit, result?.rows, deletedRows, editedCells, addedRows, connection.type, database, table, pkColumns, columns, rowToRecord])

  const applyFilterSort = () => { setAppliedWhere(whereInput); setAppliedOrderBy(orderByInput); setPage(1); setQueryNonce((n) => n + 1) }

  const handleHeaderSort = (colName: string) => {
    const cur = parseOrderBySingle(orderByInput, colName, connection.type)
    const quoted = quoteSQLIdent(connection.type, colName)
    const nextOrder = cur === null ? `${quoted} ASC` : cur === 'ASC' ? `${quoted} DESC` : ''
    setOrderByInput(nextOrder); setAppliedOrderBy(nextOrder); setPage(1)
  }

  const setCellValue = (kind: RowKind, rowIdx: number, colName: string, newVal: unknown) => {
    if (kind === 'orig') {
      const colIdx = columns.indexOf(colName)
      const origVal = colIdx >= 0 ? result?.rows[rowIdx]?.[colIdx] : undefined
      setEditedCells((prev) => {
        const nextRow = { ...(prev[rowIdx] || {}) }
        const same = (origVal === null && newVal === null) ||
          (origVal !== null && origVal !== undefined && newVal !== null && newVal !== undefined && String(origVal) === String(newVal))
        if (same) delete nextRow[colName]; else nextRow[colName] = newVal
        const next = { ...prev }
        if (Object.keys(nextRow).length === 0) delete next[rowIdx]; else next[rowIdx] = nextRow
        return next
      })
    } else {
      setAddedRows((prev) => prev.map((r, idx) => (idx === rowIdx ? { ...r, values: { ...r.values, [colName]: newVal } } : r)))
    }
  }

  const startInlineEdit = (kind: RowKind, rowIdx: number, colIdx: number) => {
    if (!canEdit || (kind === 'orig' && deletedRows.has(rowIdx))) return
    const colName = columns[colIdx]
    if (!colName) return
    const currentVal = kind === 'orig'
      ? (hasOwn(editedCells[rowIdx], colName) ? editedCells[rowIdx][colName] : result?.rows[rowIdx]?.[colIdx])
      : addedRows[rowIdx]?.values[colName]
    setEditingCell({ kind, rowIdx, colIdx, colName, draft: cellToString(currentVal) })
  }

  const commitInlineEdit = (moveNextCol = false) => {
    if (!editingCell) return
    const { kind, rowIdx, colIdx, colName, draft } = editingCell
    setCellValue(kind, rowIdx, colName, coerceEditedValue(draft, colMetaMap.get(colName)))
    setEditingCell(null)
    if (moveNextCol && colIdx + 1 < columns.length) {
      setSelectedCell({ kind, rowIdx, colIdx: colIdx + 1 })
      startInlineEdit(kind, rowIdx, colIdx + 1)
    }
  }

  const handleAddRow = () => {
    if (!canEdit) return
    const nextIdx = addedRows.length
    setAddedRows((prev) => [...prev, { id: `new-${nextAddedRowSeq++}`, values: {} }])
    setSelectedCell({ kind: 'new', rowIdx: nextIdx, colIdx: 0 })
  }

  const handleCloneRow = () => {
    if (!canEdit || !selectedCell) return
    const cloned: Record<string, unknown> = {}
    if (selectedCell.kind === 'orig') {
      const row = result?.rows[selectedCell.rowIdx]
      if (!row) return
      columns.forEach((col, i) => {
        if (!pkColumns.includes(col)) cloned[col] = hasOwn(editedCells[selectedCell.rowIdx], col) ? editedCells[selectedCell.rowIdx][col] : row[i]
      })
    } else {
      const src = addedRows[selectedCell.rowIdx]
      if (!src) return
      Object.assign(cloned, src.values)
    }
    const nextIdx = addedRows.length
    setAddedRows((prev) => [...prev, { id: `new-${nextAddedRowSeq++}`, values: cloned }])
    setSelectedCell({ kind: 'new', rowIdx: nextIdx, colIdx: 0 })
  }

  const handleRowNumberClick = (e: React.MouseEvent, kind: RowKind, rowIdx: number) => {
    const key = `${kind}-${rowIdx}`
    setSelectedCell({ kind, rowIdx, colIdx: 0 })
    if (kind === 'orig' && e.shiftKey && lastSelectedOrigRow !== null) {
      const [start, end] = [Math.min(lastSelectedOrigRow, rowIdx), Math.max(lastSelectedOrigRow, rowIdx)]
      setSelectedRows((prev) => {
        const next = e.metaKey || e.ctrlKey ? new Set(prev) : new Set<string>()
        for (let i = start; i <= end; i++) next.add(`orig-${i}`)
        return next
      })
      return
    }
    if (e.metaKey || e.ctrlKey) {
      setSelectedRows((prev) => { const next = new Set(prev); if (next.has(key)) next.delete(key); else next.add(key); return next })
    } else {
      setSelectedRows(new Set([key]))
    }
    if (kind === 'orig') setLastSelectedOrigRow(rowIdx)
  }

  const handleToggleSelectAllRows = () => {
    const total = (result?.rows.length ?? 0) + addedRows.length
    if (!total) return
    if (selectedRows.size >= total) { setSelectedRows(new Set()); return }
    const all = new Set<string>()
    for (let i = 0; i < (result?.rows.length ?? 0); i++) all.add(`orig-${i}`)
    for (let i = 0; i < addedRows.length; i++) all.add(`new-${i}`)
    setSelectedRows(all)
  }

  const handleDeleteSelectedRow = () => {
    if (!canEdit) return
    if (selectedRows.size > 0) {
      const origTargets: number[] = [], newTargets = new Set<number>()
      selectedRows.forEach((k) => { if (k.startsWith('orig-')) origTargets.push(Number(k.slice(5))); else if (k.startsWith('new-')) newTargets.add(Number(k.slice(4))) })
      if (newTargets.size > 0) { setAddedRows((prev) => prev.filter((_, i) => !newTargets.has(i))); setSelectedRows(new Set()); setSelectedCell(null) }
      if (origTargets.length > 0) {
        setDeletedRows((prev) => {
          const next = new Set(prev), allDel = origTargets.every((i) => next.has(i))
          for (const i of origTargets) { if (allDel) next.delete(i); else next.add(i) }
          return next
        })
      }
      return
    }
    if (!selectedCell) return
    if (selectedCell.kind === 'new') { setAddedRows((prev) => prev.filter((_, i) => i !== selectedCell.rowIdx)); setSelectedCell(null); return }
    setDeletedRows((prev) => { const next = new Set(prev); if (next.has(selectedCell.rowIdx)) next.delete(selectedCell.rowIdx); else next.add(selectedCell.rowIdx); return next })
  }

  const handleExecuteCommit = async () => {
    if (!pendingSQLs.length || committing) return
    setCommitting(true)
    let executed = 0
    try {
      for (const stmt of pendingSQLs) { await api.execSQL(connection.id, stmt); executed++ }
      toast.success(t('dataGrid.rowsAffected', { count: executed }))
      setCommitDialogOpen(false); clearPending(); await fetchData()
    } catch (err) {
      toast.error(err instanceof ApiError ? (err.reason ? `${err.message} (${err.reason})` : err.message) : t('workbench.sqlExecFailed'))
    } finally { setCommitting(false) }
  }

  const openCellContextMenu = (e: React.MouseEvent, kind: RowKind, rowIdx: number, colIdx: number, colName: string, cellVal: unknown) => {
    e.preventDefault()
    setSelectedCell({ kind, rowIdx, colIdx })
    const cellText = cellVal === null || cellVal === undefined ? 'NULL' : cellToString(cellVal)
    const items: ContextMenuItem[] = [
      {
        label: t('dataGrid.filterByValue'), icon: <Filter className="w-3.5 h-3.5" />,
        onClick: () => {
          const qCol = quoteSQLIdent(connection.type, colName)
          const cond = cellVal === null || cellVal === undefined ? `${qCol} IS NULL` : `${qCol} = ${formatSQLValue(cellVal)}`
          setWhereInput(cond); setAppliedWhere(cond); setPage(1)
        },
      },
      { label: t('workbench.copyCellValue'), icon: <Copy className="w-3.5 h-3.5" />, onClick: async () => { await copyToClipboard(cellText); toast.success(t('workbench.copiedCellValue')) } },
      {
        label: t('workbench.copyRowJson'), icon: <Code2 className="w-3.5 h-3.5" />,
        onClick: async () => {
          const obj: Record<string, unknown> = {}
          if (kind === 'orig' && result?.rows[rowIdx]) columns.forEach((c, i) => { obj[c] = hasOwn(editedCells[rowIdx], c) ? editedCells[rowIdx][c] : result.rows[rowIdx][i] })
          else if (kind === 'new' && addedRows[rowIdx]) columns.forEach((c) => { obj[c] = addedRows[rowIdx].values[c] ?? null })
          await copyToClipboard(JSON.stringify(obj, null, 2)); toast.success(t('workbench.copiedRowJson'))
        },
      },
    ]
    if (canEdit && !(kind === 'orig' && deletedRows.has(rowIdx))) {
      items.push(
        { divider: true },
        { label: t('dataGrid.editCellTitle', { col: colName }), icon: <Pencil className="w-3.5 h-3.5" />, onClick: () => setModalEdit({ kind, rowIdx, colName, draft: cellToString(cellVal), isNull: cellVal === null || cellVal === undefined }) },
        { label: t('dataGrid.setNull'), icon: <Ban className="w-3.5 h-3.5" />, onClick: () => setCellValue(kind, rowIdx, colName, null) },
      )
    }
    setCtxMenu({ x: e.clientX, y: e.clientY, items })
  }

  const renderDataCell = (kind: RowKind, rowIdx: number, colIdx: number, col: string, val: unknown, hasEdit: boolean) => {
    const isSel = selectedCell?.kind === kind && selectedCell.rowIdx === rowIdx && selectedCell.colIdx === colIdx
    const isEditing = editingCell?.kind === kind && editingCell.rowIdx === rowIdx && editingCell.colIdx === colIdx
    const toneCls = isEditing ? '' : isSel ? 'bg-blue-500/15 dark:bg-blue-500/25 ring-1 ring-inset ring-blue-500/70'
      : kind === 'new' ? 'text-emerald-800 dark:text-emerald-200'
      : hasEdit ? 'bg-amber-500/15 dark:bg-amber-500/20 text-amber-800 dark:text-amber-200'
      : 'text-[#1d1d1f] dark:text-[#dcdce1]'

    return (
      <td
        key={colIdx}
        onClick={(e) => { if (!e.metaKey && !e.ctrlKey && !e.shiftKey) setSelectedRows(new Set()); setSelectedCell({ kind, rowIdx, colIdx }) }}
        onDoubleClick={() => startInlineEdit(kind, rowIdx, colIdx)}
        onContextMenu={(e) => openCellContextMenu(e, kind, rowIdx, colIdx, col, val)}
        className={`relative h-[28px] px-2.5 py-0 leading-[28px] border-r border-[#eceae4] dark:border-[#26262c] max-w-[320px] truncate whitespace-nowrap cursor-default ${toneCls}`}
        title={kind === 'orig' ? (val === null || val === undefined ? 'NULL' : cellToString(val)) : undefined}
      >
        {isEditing ? (
          <input
            ref={inlineInputRef} type="text" value={editingCell.draft}
            onChange={(e) => setEditingCell((prev) => (prev ? { ...prev, draft: e.target.value } : null))}
            onBlur={() => commitInlineEdit(false)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') { e.preventDefault(); commitInlineEdit(false) }
              else if (e.key === 'Escape') { e.preventDefault(); setEditingCell(null) }
              else if (e.key === 'Tab') { e.preventDefault(); commitInlineEdit(true) }
            }}
            className="absolute inset-0 w-full h-full px-2.5 py-0 leading-[28px] bg-[#faf9f6] dark:bg-[#101014] text-xs font-mono text-[#1d1d1f] dark:text-white outline-none ring-2 ring-inset ring-blue-500"
          />
        ) : kind === 'new' && val === undefined ? (
          <span className="text-emerald-600/50 dark:text-emerald-400/50 italic select-none">DEFAULT</span>
        ) : val === null || val === undefined ? (
          <span className="text-[#94928c] italic select-none">NULL</span>
        ) : typeof val === 'object' ? JSON.stringify(val) : String(val)}
      </td>
    )
  }

  const origRowCount = result?.rows.length ?? 0
  const hasNextPage = origRowCount >= pageSize

  return (
    <div className="flex flex-col h-full min-h-0 overflow-hidden bg-[#faf9f6] dark:bg-[#161618]">
      {/* Row 1: WHERE / ORDER BY Filter Bar */}
      <div className="flex items-center gap-2 px-2.5 py-1.5 border-b border-[#e0ddd6] dark:border-[#2e2e34] bg-[#ebe9e4]/70 dark:bg-[#1e1e22] shrink-0">
        {[
          { label: 'WHERE', flex: 'flex-[1.4]', val: whereInput, set: setWhereInput, ph: t('dataGrid.wherePlaceholder') },
          { label: 'ORDER BY', flex: 'flex-1', val: orderByInput, set: setOrderByInput, ph: t('dataGrid.orderByPlaceholder') },
        ].map(({ label, flex, val, set, ph }) => (
          <div key={label} className={`flex items-center gap-1.5 ${flex} min-w-0`}>
            <span className="text-[10px] font-mono font-semibold uppercase tracking-wider text-indigo-600 dark:text-indigo-400 shrink-0">{label}</span>
            <div className="relative flex-1 min-w-0">
              <input
                type="text" value={val} onChange={(e) => set(e.target.value)} placeholder={ph} spellCheck={false}
                onKeyDown={(e) => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) { e.preventDefault(); applyFilterSort() } }}
                className={FILTER_INPUT_CLS}
              />
              <span aria-hidden="true" className="pointer-events-none absolute right-1.5 top-1/2 -translate-y-1/2 text-[10px] font-mono text-[#94928c]/70 dark:text-[#7e7e88]/80 select-none">↵</span>
            </div>
          </div>
        ))}
        <Button size="xs" onClick={applyFilterSort} disabled={loading} className="h-7 px-2.5 bg-indigo-600 hover:bg-indigo-500 text-white shrink-0">
          {loading ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Play className="w-3.5 h-3.5" />}
        </Button>
      </div>

      {/* Row 2: Action & Pagination Strip */}
      <div className="flex items-center justify-between gap-2 px-2.5 py-1 border-b border-[#e0ddd6] dark:border-[#2e2e34] bg-[#ebe9e4]/40 dark:bg-[#1b1b1f] text-xs shrink-0 flex-wrap">
        <div className="flex items-center gap-1.5">
          <div className="inline-flex items-center gap-0.5 rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#161618] p-0.5">
            <button type="button" onClick={() => setPage((p) => Math.max(1, p - 1))} disabled={page <= 1 || loading} title={t('dataGrid.prevPage')} className="p-1 rounded hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30] disabled:opacity-35 text-[#5c5b57] dark:text-[#c8c8cf]"><ChevronLeft className="w-3.5 h-3.5" /></button>
            <span className="px-2 text-[11px] font-mono text-[#5c5b57] dark:text-[#c8c8cf] whitespace-nowrap">{t('dataGrid.pageInfo', { page, count: origRowCount })}</span>
            <button type="button" onClick={() => setPage((p) => p + 1)} disabled={!hasNextPage || loading} title={t('dataGrid.nextPage')} className="p-1 rounded hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30] disabled:opacity-35 text-[#5c5b57] dark:text-[#c8c8cf]"><ChevronRight className="w-3.5 h-3.5" /></button>
          </div>

          <Select value={String(pageSize)} onValueChange={(v) => { setPageSize(Number(v)); setPage(1) }}>
            <SelectTrigger className="h-7 w-[74px] text-[11px] font-mono px-2"><SelectValue /></SelectTrigger>
            <SelectContent>{['50', '100', '200'].map((n) => <SelectItem key={n} value={n}>{n}</SelectItem>)}</SelectContent>
          </Select>

          <button type="button" onClick={() => void fetchData()} disabled={loading} title={t('common.refresh')} className="p-1.5 rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#161618] text-[#5c5b57] dark:text-[#c8c8cf] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]">
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          </button>
          {result && <span className="text-[11px] font-mono text-[#94928c] hidden md:inline ml-1">{formatDuration(result.duration_ms)}</span>}
        </div>

        <div className="flex items-center gap-1.5">
          {isReadOnly ? (
            <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-amber-500/10 border border-amber-500/30 text-[11px] text-amber-700 dark:text-amber-300"><Lock className="w-3 h-3" />{t('dataGrid.readOnlyLocked')}</span>
          ) : pkColumns.length === 0 ? (
            <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-slate-500/10 border border-slate-500/25 text-[11px] text-[#787671] dark:text-[#96969f]"><Info className="w-3 h-3" />{t('dataGrid.noPrimaryKey')}</span>
          ) : (
            <>
              <button type="button" onClick={handleAddRow} title={t('dataGrid.addRow')} className={TOOL_BTN_CLS}><Plus className="w-3.5 h-3.5 text-emerald-500" /><span className="hidden sm:inline">{t('dataGrid.addRow')}</span></button>
              <button type="button" onClick={handleCloneRow} disabled={!selectedCell} title={t('dataGrid.cloneRow')} className={TOOL_BTN_CLS}><CopyPlus className="w-3.5 h-3.5 text-indigo-500" /><span className="hidden sm:inline">{t('dataGrid.cloneRow')}</span></button>
              <button type="button" onClick={handleDeleteSelectedRow} disabled={selectedRows.size === 0 && !selectedCell} title={t('dataGrid.deleteRow')} className="inline-flex items-center gap-1 h-7 px-2 rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#161618] text-[11px] text-[#3f3e3b] dark:text-[#dcdce1] hover:bg-rose-500/10 hover:text-rose-600 dark:hover:text-rose-400 disabled:opacity-40">
                <Minus className="w-3.5 h-3.5 text-rose-500" /><span className="hidden sm:inline">{t('dataGrid.deleteRow')}{selectedRows.size > 1 ? ` (${selectedRows.size})` : ''}</span>
              </button>
              <div className="w-px h-4 bg-[#d8d5cd] dark:bg-[#34343b] mx-0.5" />
              {pendingSQLs.length > 0 && (
                <button type="button" onClick={clearPending} title={t('dataGrid.discardChanges')} className="inline-flex items-center gap-1 h-7 px-2 rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#161618] text-[11px] text-[#787671] hover:text-rose-500">
                  <RotateCcw className="w-3 h-3" /><span className="hidden sm:inline">{t('dataGrid.discardChanges')}</span>
                </button>
              )}
              <button
                type="button" disabled={pendingSQLs.length === 0} onClick={() => setCommitDialogOpen(true)}
                title={pendingSQLs.length > 0 ? t('dataGrid.commitChanges', { count: pendingSQLs.length }) : locale === 'zh-CN' ? '暂无待应用变更' : 'No pending changes to apply'}
                className={pendingSQLs.length > 0
                  ? 'inline-flex items-center gap-1 h-7 px-2.5 rounded-md bg-emerald-600 hover:bg-emerald-500 text-[11px] font-medium text-white shadow-sm transition-colors'
                  : 'inline-flex items-center gap-1 h-7 px-2.5 rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#161618] text-[11px] font-medium text-[#94928c] dark:text-[#6f6f78] opacity-60 cursor-not-allowed transition-colors'}
              >
                <Check className="w-3.5 h-3.5" />
                <span>{pendingSQLs.length > 0 ? t('dataGrid.commitChanges', { count: pendingSQLs.length }) : locale === 'zh-CN' ? '应用变更' : 'Apply'}</span>
              </button>
            </>
          )}
        </div>
      </div>

      {/* Main Data Grid Body */}
      <div className="flex-1 overflow-auto relative">
        {gridError ? (
          <div className="p-5">
            <div className={`rounded-xl border p-4 text-xs space-y-1.5 ${gridError.blocked ? 'border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-300' : 'border-rose-500/40 bg-rose-500/10 text-rose-700 dark:text-rose-300'}`}>
              <div className="font-semibold flex items-center gap-1.5"><ShieldAlert className="w-4 h-4" />{gridError.blocked ? t('workbench.guardBlockedSql') : t('workbench.sqlExecError')}</div>
              <div className="font-mono whitespace-pre-wrap">{gridError.message}</div>
              {gridError.reason && <div className="opacity-80">{t('workbench.blockReason', { reason: gridError.reason })}</div>}
            </div>
          </div>
        ) : loading && !result ? (
          <div className="h-full flex items-center justify-center text-xs text-[#94928c]"><Loader2 className="w-4 h-4 animate-spin mr-1.5" />{t('common.loading')}</div>
        ) : columns.length === 0 ? (
          <div className="h-full flex items-center justify-center text-xs text-[#94928c]">{t('common.empty')}</div>
        ) : (
          <table className="w-full text-left border-collapse text-xs font-mono">
            <thead className="sticky top-0 z-10 bg-[#eae8e2] dark:bg-[#202024] border-b border-[#d8d5cd] dark:border-[#2e2e34] text-[#3f3e3b] dark:text-[#dcdce1]">
              <tr>
                <th onClick={handleToggleSelectAllRows} title={locale === 'zh-CN' ? '点击全选 / 取消全选行' : 'Click to select / deselect all rows'} className="px-2.5 py-1.5 text-[11px] text-[#94928c] font-normal w-10 border-r border-[#e0ddd6] dark:border-[#2e2e34] select-none text-right cursor-pointer hover:bg-[#e0ddd6]/70 dark:hover:bg-[#2a2a30]">#</th>
                {columns.map((col, cIdx) => {
                  const meta = colMetaMap.get(col)
                  const sortDir = parseOrderBySingle(orderByInput, col, connection.type)
                  return (
                    <th key={`${col}-${cIdx}`} onClick={() => handleHeaderSort(col)} title={sortDir === 'ASC' ? t('dataGrid.sortDesc') : sortDir === 'DESC' ? t('dataGrid.clearSort') : t('dataGrid.sortAsc')} className="group px-2.5 py-1.5 border-r border-[#e0ddd6] dark:border-[#2e2e34] whitespace-nowrap cursor-pointer select-none hover:bg-[#e0ddd6]/70 dark:hover:bg-[#2a2a30] transition-colors">
                      <div className="flex items-center gap-1.5">
                        {meta?.primary_key && <KeyRound className="w-3 h-3 text-amber-500 shrink-0" />}
                        <span className="font-semibold">{col}</span>
                        {meta?.type && <span className="text-[10px] font-normal text-[#94928c] dark:text-[#7e7e88]">{meta.type}</span>}
                        <span className="ml-auto pl-1 shrink-0">
                          {sortDir === 'ASC' ? <ArrowUp className="w-3 h-3 text-indigo-500" /> : sortDir === 'DESC' ? <ArrowDown className="w-3 h-3 text-indigo-500" /> : <ArrowUpDown className="w-3 h-3 opacity-0 group-hover:opacity-45" />}
                        </span>
                      </div>
                    </th>
                  )
                })}
              </tr>
            </thead>
            <tbody className="divide-y divide-[#eceae4] dark:divide-[#26262c]">
              {(result?.rows ?? []).map((row, rIdx) => {
                const isDeleted = deletedRows.has(rIdx), isRowSelected = selectedRows.has(`orig-${rIdx}`)
                return (
                  <tr key={`orig-${rIdx}`} className={`h-[28px] ${isDeleted ? 'bg-rose-500/12 text-rose-700 dark:text-rose-300 line-through opacity-75' : isRowSelected ? 'bg-blue-500/12 dark:bg-blue-500/20' : 'hover:bg-indigo-500/[0.04] dark:hover:bg-indigo-500/[0.08]'}`}>
                    <td
                      onClick={(e) => handleRowNumberClick(e, 'orig', rIdx)}
                      title={locale === 'zh-CN' ? '点击选整行 · Cmd/Ctrl 多选 · Shift 连选' : 'Click to select row · Cmd/Ctrl multi-select · Shift range'}
                      className={`h-[28px] px-2.5 py-0 leading-[28px] text-[11px] border-r border-[#eceae4] dark:border-[#26262c] select-none text-right cursor-pointer ${isRowSelected ? 'bg-blue-500/25 text-blue-700 dark:text-blue-200 font-semibold' : 'text-[#94928c] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]'}`}
                    >
                      {(page - 1) * pageSize + rIdx + 1}
                    </td>
                    {columns.map((col, cIdx) => {
                      const hasEdit = hasOwn(editedCells[rIdx], col)
                      return renderDataCell('orig', rIdx, cIdx, col, hasEdit ? editedCells[rIdx][col] : row[cIdx], hasEdit)
                    })}
                  </tr>
                )
              })}

              {addedRows.map((added, aIdx) => {
                const isRowSelected = selectedRows.has(`new-${aIdx}`)
                return (
                  <tr key={added.id} className={`h-[28px] ${isRowSelected ? 'bg-blue-500/15 dark:bg-blue-500/20' : 'bg-emerald-500/10 dark:bg-emerald-500/15'}`}>
                    <td onClick={(e) => handleRowNumberClick(e, 'new', aIdx)} className={`h-[28px] px-2.5 py-0 leading-[28px] text-[11px] font-semibold border-r border-[#eceae4] dark:border-[#26262c] select-none text-right cursor-pointer ${isRowSelected ? 'bg-blue-500/25 text-blue-700 dark:text-blue-200' : 'text-emerald-600 dark:text-emerald-400'}`}>+</td>
                    {columns.map((col, cIdx) => renderDataCell('new', aIdx, cIdx, col, hasOwn(added.values, col) ? added.values[col] : undefined, false))}
                  </tr>
                )
              })}
            </tbody>
          </table>
        )}
      </div>

      {ctxMenu && <ContextMenu x={ctxMenu.x} y={ctxMenu.y} items={ctxMenu.items} onClose={() => setCtxMenu(null)} />}

      {/* Long text / JSON Cell Editor Dialog */}
      <Dialog open={Boolean(modalEdit)} onOpenChange={(open) => { if (!open) setModalEdit(null) }}>
        <DialogContent className="max-w-xl">
          <DialogHeader><DialogTitle>{modalEdit ? t('dataGrid.editCellTitle', { col: modalEdit.colName }) : ''}</DialogTitle></DialogHeader>
          {modalEdit && (
            <div className="p-4 space-y-2.5">
              <div className="flex items-center justify-between">
                <button
                  type="button"
                  onClick={() => {
                    try { setModalEdit({ ...modalEdit, draft: JSON.stringify(JSON.parse(modalEdit.draft), null, 2), isNull: false }) }
                    catch { toast.error('Invalid JSON') }
                  }}
                  className="inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-[11px] text-muted-foreground hover:text-foreground hover:bg-accent"
                >
                  <Sparkles className="w-3 h-3" />Format JSON
                </button>
                <button type="button" onClick={() => setModalEdit({ ...modalEdit, draft: '', isNull: true })} className="inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-[11px] text-muted-foreground hover:text-rose-500 hover:bg-accent">
                  <Ban className="w-3 h-3" />{t('dataGrid.setNull')}
                </button>
              </div>
              <textarea
                value={modalEdit.isNull ? '' : modalEdit.draft} placeholder={modalEdit.isNull ? 'NULL' : ''} rows={10} spellCheck={false}
                onChange={(e) => setModalEdit({ ...modalEdit, draft: e.target.value, isNull: false })}
                className="w-full rounded-lg border border-input bg-background p-3 font-mono text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
              />
            </div>
          )}
          <DialogFooter>
            <Button variant="outline" size="sm" onClick={() => setModalEdit(null)}>{t('common.cancel')}</Button>
            <Button size="sm" onClick={() => {
              if (!modalEdit) return
              setCellValue(modalEdit.kind, modalEdit.rowIdx, modalEdit.colName, modalEdit.isNull ? null : coerceEditedValue(modalEdit.draft, colMetaMap.get(modalEdit.colName)))
              setModalEdit(null)
            }}>{t('common.confirm')}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Commit SQL Preview Dialog */}
      <Dialog open={commitDialogOpen} onOpenChange={setCommitDialogOpen}>
        <DialogContent className="max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t('dataGrid.previewSqlTitle')}</DialogTitle>
            <DialogDescription>{t('dataGrid.previewSqlDesc', { count: pendingSQLs.length })}</DialogDescription>
          </DialogHeader>
          <div className="p-4">
            <div className="max-h-72 overflow-y-auto rounded-lg border border-border bg-muted/40 p-3 space-y-2 font-mono text-xs">
              {pendingSQLs.map((stmt, idx) => (
                <div key={idx} className="flex gap-2 pb-2 border-b border-border/60 last:border-b-0 last:pb-0">
                  <span className="text-muted-foreground select-none shrink-0">{idx + 1}.</span>
                  <pre className="whitespace-pre-wrap break-all text-foreground">{stmt}</pre>
                </div>
              ))}
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" size="sm" disabled={committing} onClick={() => setCommitDialogOpen(false)}>{t('common.cancel')}</Button>
            <Button size="sm" disabled={committing || pendingSQLs.length === 0} onClick={() => void handleExecuteCommit()} className="bg-emerald-600 hover:bg-emerald-500 text-white">
              {committing ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Play className="w-3.5 h-3.5" />}{t('dataGrid.executeSql')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
