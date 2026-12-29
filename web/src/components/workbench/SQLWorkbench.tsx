import React, { useCallback, useEffect, useRef, useState } from 'react'
import {
  Play, Database, Table2, ChevronRight, ChevronDown, Copy, Check, AlertTriangle, Loader2,
  RefreshCw, Code2, ShieldAlert, Trash2, History, Hash, FileCode2, TableProperties, TerminalSquare, KeyRound,
} from 'lucide-react'
import { api, ApiError } from '../../api/client'
import type { ColumnInfo, Connection, SchemaResult, SQLResult } from '../../types/api'
import { copyToClipboard, formatDuration } from '../../utils/format'
import { SplitResizer } from '../SplitResizer'
import { ContextMenu, type ContextMenuItem } from '../ContextMenu'
import { useI18n } from '../../i18n'
import { useToast } from '../Toast'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select'
import { SQLDataGrid } from './SQLDataGrid'
import { quoteSQLIdent, quoteSQLTable, readNumPref, sqlResultToCSV, sqlResultToJSON } from './sqlUtils'

const formatCell = (cell: unknown) =>
  cell === null || cell === undefined ? 'NULL' : typeof cell === 'object' ? JSON.stringify(cell) : String(cell)

const EXPORT_BTN = 'inline-flex items-center gap-1 rounded px-2 py-1 text-[11px] border border-[#e0ddd6] dark:border-[#34343b] text-[#5c5b57] dark:text-[#c8c8cf] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]'

export const SQLWorkbench: React.FC<{ connection: Connection }> = ({ connection }) => {
  const toast = useToast()
  const { t } = useI18n()
  const [databases, setDatabases] = useState<string[]>([])
  const [loadingDbs, setLoadingDbs] = useState(false)
  const [expandedDbs, setExpandedDbs] = useState<Record<string, boolean>>({})
  const [tablesByDb, setTablesByDb] = useState<Record<string, NonNullable<SchemaResult['tables']>>>({})
  const [loadingTables, setLoadingTables] = useState<Record<string, boolean>>({})
  const [selectedTable, setSelectedTable] = useState<{ db: string; table: string } | null>(null)
  const [tableDetail, setTableDetail] = useState<SchemaResult | null>(null)
  const [loadingDetail, setLoadingDetail] = useState(false)
  const [copiedCreateTable, setCopiedCreateTable] = useState(false)
  const copyTimerRef = useRef<number | null>(null)

  const [viewMode, setViewMode] = useState<'grid' | 'sql'>('sql')
  const [gridTarget, setGridTarget] = useState<{ db: string; table: string; columns: ColumnInfo[] } | null>(null)
  const [loadingGridSchema, setLoadingGridSchema] = useState(false)

  const [query, setQuery] = useState('SELECT 1;')
  const [limit, setLimit] = useState(200)
  const [running, setRunning] = useState(false)
  const [result, setResult] = useState<SQLResult | null>(null)
  const [sqlError, setSqlError] = useState<{ message: string; blocked?: boolean; reason?: string } | null>(null)
  const [bottomTab, setBottomTab] = useState<'results' | 'schema'>('results')
  const [schemaWidth, setSchemaWidth] = useState(() => readNumPref('tunno_sql_schema_w', 220, 150, 460))
  const [editorHeight, setEditorHeight] = useState(() => readNumPref('tunno_sql_editor_h', 165, 90, 460))
  const [sqlHistory, setSqlHistory] = useState<string[]>([])
  const [historyOpen, setHistoryOpen] = useState(false)
  const [ctxMenu, setCtxMenu] = useState<{ x: number; y: number; items: ContextMenuItem[] } | null>(null)

  useEffect(() => () => { if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current) }, [])

  const handleCopyCreateTable = async () => {
    if (!tableDetail?.create_table) return
    await copyToClipboard(tableDetail.create_table)
    setCopiedCreateTable(true)
    toast.success(t('common.copied'))
    if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current)
    copyTimerRef.current = window.setTimeout(() => { setCopiedCreateTable(false); copyTimerRef.current = null }, 1500)
  }

  const fetchTablesForDb = useCallback(async (db: string, errMsg: string) => {
    setLoadingTables((prev) => ({ ...prev, [db]: true }))
    try {
      const res = await api.getSchema(connection.id, { database: db })
      setTablesByDb((prev) => ({ ...prev, [db]: res.tables || [] }))
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : errMsg)
    } finally {
      setLoadingTables((prev) => ({ ...prev, [db]: false }))
    }
  }, [connection.id, toast])

  const loadDatabases = useCallback(async () => {
    setLoadingDbs(true)
    try {
      const res = await api.getSchema(connection.id)
      const dbs = res.databases?.length ? res.databases : connection.type === 'sqlite' ? ['main'] : []
      setDatabases(dbs)
      if (connection.type === 'sqlite') {
        const defaultDb = dbs[0] || 'main'
        setExpandedDbs({ [defaultDb]: true })
        if (res.tables?.length) setTablesByDb((prev) => ({ ...prev, [defaultDb]: res.tables || [] }))
        else {
          const tblRes = await api.getSchema(connection.id, { database: defaultDb })
          setTablesByDb((prev) => ({ ...prev, [defaultDb]: tblRes.tables || [] }))
        }
      } else if (connection.database_name && dbs.includes(connection.database_name)) {
        setExpandedDbs({ [connection.database_name]: true })
        const tblRes = await api.getSchema(connection.id, { database: connection.database_name })
        setTablesByDb((prev) => ({ ...prev, [connection.database_name]: tblRes.tables || [] }))
      }
    } catch (err) {
      if (!(err instanceof ApiError && err.status === 423)) toast.error(err instanceof ApiError ? err.message : t('workbench.loadDbsFailed'))
    } finally { setLoadingDbs(false) }
  }, [connection.id, connection.type, connection.database_name, toast, t])

  useEffect(() => {
    setDatabases([]); setExpandedDbs({}); setTablesByDb({})
    setSelectedTable(null); setTableDetail(null); setGridTarget(null)
    setViewMode('sql'); setResult(null); setSqlError(null)
    loadDatabases()
  }, [connection.id, loadDatabases])

  const openTableInDataGrid = useCallback(async (db: string, table: string) => {
    setSelectedTable({ db, table }); setViewMode('grid'); setLoadingGridSchema(true)
    try {
      const res = await api.getSchema(connection.id, { database: db, table })
      setTableDetail(res)
      setGridTarget({ db, table, columns: res.columns || [] })
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t('workbench.loadTableDetailFailed'))
      setGridTarget({ db, table, columns: [] })
    } finally { setLoadingGridSchema(false) }
  }, [connection.id, toast, t])

  const toggleDb = async (db: string) => {
    const nextOpen = !expandedDbs[db]
    setExpandedDbs((prev) => ({ ...prev, [db]: nextOpen }))
    if (nextOpen && !tablesByDb[db]) await fetchTablesForDb(db, t('workbench.loadTablesFailed', { db }))
  }

  const inspectTable = async (db: string, table: string) => {
    setSelectedTable({ db, table }); setBottomTab('schema'); setLoadingDetail(true)
    try {
      setTableDetail(await api.getSchema(connection.id, { database: db, table }))
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t('workbench.loadTableDetailFailed'))
    } finally { setLoadingDetail(false) }
  }

  const runQueryText = useCallback(async (sqlText: string) => {
    const q = sqlText.trim()
    if (!q) return
    setRunning(true); setSqlError(null); setBottomTab('results')
    setSqlHistory((prev) => [q, ...prev.filter((x) => x !== q)].slice(0, 15))
    try {
      setResult(await api.execSQL(connection.id, q, limit))
    } catch (err) {
      setResult(null)
      setSqlError(err instanceof ApiError
        ? { message: err.message, blocked: err.status === 403 || err.code === 'GUARD_BLOCKED', reason: err.reason }
        : { message: t('workbench.sqlExecFailed') })
    } finally { setRunning(false) }
  }, [connection.id, limit, t])

  const runQuery = useCallback(() => { void runQueryText(query) }, [query, runQueryText])

  const openDbMenu = (e: React.MouseEvent, db: string) => {
    e.preventDefault()
    setCtxMenu({
      x: e.clientX, y: e.clientY,
      items: [
        { label: t('workbench.refreshTables'), icon: <RefreshCw className="w-3.5 h-3.5" />, onClick: () => { setExpandedDbs((p) => ({ ...p, [db]: true })); void fetchTablesForDb(db, t('workbench.refreshTablesFailed', { db })) } },
        { label: t('workbench.copyDbName', { db }), icon: <Copy className="w-3.5 h-3.5" />, onClick: async () => { await copyToClipboard(db); toast.success(t('workbench.copiedDbName', { db })) } },
        ...(connection.type !== 'sqlite' ? [{ label: t('workbench.insertUseDb', { db }), icon: <FileCode2 className="w-3.5 h-3.5" />, onClick: () => { setViewMode('sql'); setQuery(`USE ${quoteSQLIdent(connection.type, db)};`) } }] : []),
      ],
    })
  }

  const openTableMenu = (e: React.MouseEvent, db: string, tblName: string) => {
    e.preventDefault()
    const fullName = `${db}.${tblName}`, quoted = quoteSQLTable(connection.type, db, tblName)
    const runSql = (q: string) => { setViewMode('sql'); setQuery(q); void runQueryText(q) }
    setCtxMenu({
      x: e.clientX, y: e.clientY,
      items: [
        { label: t('dataGrid.dataTab'), icon: <TableProperties className="w-3.5 h-3.5" />, onClick: () => void openTableInDataGrid(db, tblName) },
        { label: t('workbench.queryTop100'), icon: <Play className="w-3.5 h-3.5" />, onClick: () => runSql(`SELECT * FROM ${quoted} LIMIT 100;`) },
        { label: t('workbench.countRows'), icon: <Hash className="w-3.5 h-3.5" />, onClick: () => runSql(`SELECT count(*) AS total FROM ${quoted};`) },
        { label: t('workbench.viewTableSchema'), icon: <Code2 className="w-3.5 h-3.5" />, onClick: () => { setViewMode('sql'); void inspectTable(db, tblName) } },
        { divider: true },
        { label: t('workbench.copyFullName', { name: fullName }), icon: <Copy className="w-3.5 h-3.5" />, onClick: async () => { await copyToClipboard(fullName); toast.success(t('workbench.copiedItem', { name: fullName })) } },
        { label: t('workbench.copyTableNameOnly', { table: tblName }), icon: <Copy className="w-3.5 h-3.5" />, onClick: async () => { await copyToClipboard(tblName); toast.success(t('workbench.copiedItem', { name: tblName })) } },
      ],
    })
  }

  const openCellMenu = (e: React.MouseEvent, row: unknown[], cIdx: number, cellText: string) => {
    if (!result) return
    e.preventDefault()
    const colName = result.columns[cIdx]
    setCtxMenu({
      x: e.clientX, y: e.clientY,
      items: [
        { label: t('workbench.copyCellValue'), icon: <Copy className="w-3.5 h-3.5" />, onClick: async () => { await copyToClipboard(cellText); toast.success(t('workbench.copiedCellValue')) } },
        { label: t('workbench.copyRowJson'), icon: <Code2 className="w-3.5 h-3.5" />, onClick: async () => { await copyToClipboard(JSON.stringify(Object.fromEntries(result.columns.map((col, i) => [col, row[i]])), null, 2)); toast.success(t('workbench.copiedRowJson')) } },
        { label: t('workbench.copyColumn', { col: colName }), icon: <Copy className="w-3.5 h-3.5" />, onClick: async () => { await copyToClipboard(result.rows.map((r) => (r[cIdx] === null || r[cIdx] === undefined ? '' : typeof r[cIdx] === 'object' ? JSON.stringify(r[cIdx]) : String(r[cIdx]))).join('\n')); toast.success(t('workbench.copiedColumn', { col: colName })) } },
      ],
    })
  }

  return (
    <div className="flex h-full overflow-hidden">
      {/* Left schema tree */}
      <div style={{ width: schemaWidth }} className="shrink-0 bg-[#ebe9e4]/85 dark:bg-[#1b1b1e] flex flex-col overflow-hidden">
        <div className="flex items-center justify-between px-2.5 py-1.5 border-b border-[#e0ddd6] dark:border-[#2e2e34] text-xs font-medium text-[#5c5b57] dark:text-[#c8c8cf]">
          <span className="inline-flex items-center gap-1.5"><Database className="w-3.5 h-3.5 text-indigo-500" />{t('workbench.schemaExplorer')}</span>
          <button onClick={loadDatabases} title={t('workbench.refreshSchema')} className="p-1 rounded hover:bg-slate-200/70 dark:hover:bg-[#2a2a30] text-[#94928c] hover:text-[#3f3e3b] dark:hover:text-white">
            <RefreshCw className={`w-3.5 h-3.5 ${loadingDbs ? 'animate-spin' : ''}`} />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-1 space-y-0.5 text-xs font-mono">
          {loadingDbs && databases.length === 0 ? (
            <div className="py-8 text-center text-[#94928c] font-sans"><Loader2 className="w-4 h-4 animate-spin inline mr-1.5" />{t('common.loading')}</div>
          ) : databases.length === 0 ? (
            <div className="py-8 text-center text-[#94928c] font-sans">{t('workbench.noDatabases')}</div>
          ) : (
            databases.map((db) => {
              const open = Boolean(expandedDbs[db])
              const tables = tablesByDb[db] || []
              return (
                <div key={db}>
                  <button
                    onClick={() => toggleDb(db)} onContextMenu={(e) => openDbMenu(e, db)}
                    className="w-full flex items-center gap-1.5 px-2 py-1 rounded-md text-left text-[#3f3e3b] dark:text-[#dcdce1] hover:bg-slate-200/60 dark:hover:bg-[#2a2a30]/80"
                  >
                    {open ? <ChevronDown className="w-3 h-3 text-[#94928c] shrink-0" /> : <ChevronRight className="w-3 h-3 text-[#94928c] shrink-0" />}
                    <Database className="w-3 h-3 text-indigo-400 shrink-0" />
                    <span className="truncate">{db}</span>
                  </button>
                  {open && (
                    <div className="pl-4 space-y-0.5 mt-0.5">
                      {loadingTables[db] ? (
                        <div className="px-2 py-1 text-[11px] text-[#94928c] font-sans">{t('workbench.loadingTables')}</div>
                      ) : tables.length === 0 ? (
                        <div className="px-2 py-1 text-[11px] text-[#94928c] font-sans">{t('common.empty')}</div>
                      ) : (
                        tables.map((tbl) => {
                          const isSel = selectedTable?.db === db && selectedTable?.table === tbl.name
                          return (
                            <button
                              key={tbl.name}
                              onClick={() => (viewMode === 'grid' ? void openTableInDataGrid(db, tbl.name) : void inspectTable(db, tbl.name))}
                              onDoubleClick={() => void openTableInDataGrid(db, tbl.name)}
                              onContextMenu={(e) => openTableMenu(e, db, tbl.name)}
                              title={t('workbench.tableItemTitle')}
                              className={`w-full flex items-center gap-1.5 px-2 py-1 rounded text-left transition-colors ${isSel ? 'bg-indigo-500/15 text-indigo-600 dark:text-indigo-300' : 'text-[#5c5b57] dark:text-[#96969f] hover:bg-slate-200/60 dark:hover:bg-[#2a2a30]/70'}`}
                            >
                              <Table2 className="w-3 h-3 shrink-0 opacity-75" /><span className="truncate flex-1">{tbl.name}</span>
                            </button>
                          )
                        })
                      )}
                    </div>
                  )}
                </div>
              )
            })
          )}
        </div>
      </div>

      <SplitResizer
        direction="vertical"
        onDrag={(delta) => setSchemaWidth((w) => Math.min(460, Math.max(150, w + delta)))}
        onDragEnd={() => { try { localStorage.setItem('tunno_sql_schema_w', String(schemaWidth)) } catch { /* ignore */ } }}
      />

      {/* Right pane */}
      <div className="flex-1 flex flex-col min-w-0 overflow-hidden bg-[#faf9f6] dark:bg-[#161618]">
        <div className="flex items-center justify-between px-3 py-1.5 border-b border-[#e0ddd6] dark:border-[#2e2e34] bg-[#ebe9e4]/95 dark:bg-[#1d1d21] shrink-0 gap-2">
          <div className="inline-flex rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#e2e0da] dark:bg-[#151518] p-0.5 text-xs">
            <button
              type="button"
              onClick={() => { if (!gridTarget && selectedTable) void openTableInDataGrid(selectedTable.db, selectedTable.table); else setViewMode('grid') }}
              className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded text-xs font-medium transition-colors ${viewMode === 'grid' ? 'bg-[#faf9f6] dark:bg-[#27272c] text-indigo-600 dark:text-indigo-400 shadow-sm' : 'text-[#787671] dark:text-[#96969f] hover:text-[#1d1d1f] dark:hover:text-white'}`}
            >
              <TableProperties className="w-3.5 h-3.5" />{t('dataGrid.dataTab')}
            </button>
            <button
              type="button" onClick={() => setViewMode('sql')}
              className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded text-xs font-medium transition-colors ${viewMode === 'sql' ? 'bg-[#faf9f6] dark:bg-[#27272c] text-indigo-600 dark:text-indigo-400 shadow-sm' : 'text-[#787671] dark:text-[#96969f] hover:text-[#1d1d1f] dark:hover:text-white'}`}
            >
              <TerminalSquare className="w-3.5 h-3.5" />{t('dataGrid.sqlTab')}
            </button>
          </div>
          {viewMode === 'grid' && gridTarget && (
            <div className="flex items-center gap-1.5 text-xs font-mono text-[#5c5b57] dark:text-[#c8c8cf] truncate">
              <Table2 className="w-3.5 h-3.5 text-indigo-500 shrink-0" /><span className="truncate">{gridTarget.db}.{gridTarget.table}</span>
            </div>
          )}
        </div>

        {viewMode === 'grid' ? (
          loadingGridSchema ? (
            <div className="flex-1 flex items-center justify-center text-xs text-[#94928c]"><Loader2 className="w-4 h-4 animate-spin mr-1.5" />{t('workbench.loadingTableSchema')}</div>
          ) : gridTarget ? (
            <SQLDataGrid connection={connection} database={gridTarget.db} table={gridTarget.table} columnsMeta={gridTarget.columns} />
          ) : (
            <div className="flex-1 flex flex-col items-center justify-center gap-2 text-xs text-[#94928c]"><TableProperties className="w-7 h-7 opacity-30" /><div>{t('workbench.tableItemTitle')}</div></div>
          )
        ) : (
          <>
            <div className="flex items-center justify-between px-3 py-1.5 border-b border-[#e0ddd6] dark:border-[#2e2e34] bg-[#ebe9e4]/85 dark:bg-[#202024] shrink-0 gap-2">
              <div className="flex items-center gap-1.5">
                <button onClick={runQuery} disabled={running} className="inline-flex items-center gap-1 rounded-md bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-2.5 py-1 text-xs font-medium text-white transition-colors">
                  {running ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Play className="w-3.5 h-3.5" />}{t('workbench.execSql')}
                </button>
                <span className="text-[11px] text-[#94928c] hidden sm:inline">Cmd/Ctrl + Enter</span>
                {sqlHistory.length > 0 && (
                  <div className="relative">
                    <button onClick={() => setHistoryOpen((v) => !v)} title={t('workbench.recentSqlTitle')} className="inline-flex items-center gap-1 rounded-md border border-[#e0ddd6] dark:border-[#34343b] px-2 py-1 text-[11px] text-[#5c5b57] dark:text-[#c8c8cf] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]">
                      <History className="w-3 h-3" />{t('workbench.sqlHistoryBtn', { count: sqlHistory.length })}
                    </button>
                    {historyOpen && (
                      <>
                        <div className="fixed inset-0 z-40" onClick={() => setHistoryOpen(false)} />
                        <div className="absolute left-0 top-full mt-1 z-50 w-80 max-h-60 overflow-y-auto rounded-lg border border-[#e0ddd6] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#27272c] shadow-xl py-1 text-xs font-mono">
                          {sqlHistory.map((h, i) => (
                            <button key={i} onClick={() => { setQuery(h); setHistoryOpen(false) }} className="w-full text-left px-2.5 py-1.5 text-[#3f3e3b] dark:text-[#dcdce1] hover:bg-indigo-500/10 truncate" title={h}>{h}</button>
                          ))}
                        </div>
                      </>
                    )}
                  </div>
                )}
                <button onClick={() => setQuery('')} title={t('workbench.clearEditorTitle')} className="inline-flex items-center gap-1 rounded-md px-1.5 py-1 text-[11px] text-[#94928c] hover:text-rose-500 hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]">
                  <Trash2 className="w-3 h-3" />
                </button>
              </div>
              <div className="flex items-center gap-2 text-xs">
                <label className="text-[#787671] dark:text-[#96969f]">{t('workbench.maxRowsLabel')}</label>
                <Select value={String(limit)} onValueChange={(v) => setLimit(Number(v))}>
                  <SelectTrigger className="h-7 w-[82px] text-xs font-mono px-2"><SelectValue /></SelectTrigger>
                  <SelectContent>{['50', '200', '500', '1000'].map((n) => <SelectItem key={n} value={n}>{n}</SelectItem>)}</SelectContent>
                </Select>
              </div>
            </div>

            <div style={{ height: editorHeight }} className="shrink-0">
              <textarea
                value={query} onChange={(e) => setQuery(e.target.value)} spellCheck={false} placeholder={t('workbench.sqlPlaceholder')}
                onKeyDown={(e) => { if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') { e.preventDefault(); runQuery() } }}
                className="w-full h-full resize-none bg-transparent p-3 font-mono text-xs leading-relaxed text-[#1d1d1f] dark:text-[#ececef] focus:outline-none"
              />
            </div>

            <SplitResizer
              direction="horizontal"
              onDrag={(delta) => setEditorHeight((h) => Math.min(460, Math.max(90, h + delta)))}
              onDragEnd={() => { try { localStorage.setItem('tunno_sql_editor_h', String(editorHeight)) } catch { /* ignore */ } }}
            />

            <div className="flex items-center justify-between px-4 py-1.5 border-b border-[#e0ddd6] dark:border-[#2e2e34] bg-[#ebe9e4]/85 dark:bg-[#202024] text-xs shrink-0">
              <div className="flex items-center gap-2">
                <button onClick={() => setBottomTab('results')} className={`px-2.5 py-1 rounded-md font-medium transition-colors ${bottomTab === 'results' ? 'bg-indigo-500/15 text-indigo-600 dark:text-indigo-400' : 'text-[#787671] hover:text-slate-800 dark:text-[#96969f]'}`}>
                  {t('workbench.queryResultsTab')}
                  {result && <span className="ml-1.5 font-mono text-[11px] opacity-80">{t('workbench.rowCountDuration', { rows: result.row_count, duration: formatDuration(result.duration_ms) })}</span>}
                </button>
                {selectedTable && (
                  <button onClick={() => setBottomTab('schema')} className={`inline-flex items-center gap-1 px-2.5 py-1 rounded-md font-medium transition-colors ${bottomTab === 'schema' ? 'bg-indigo-500/15 text-indigo-600 dark:text-indigo-400' : 'text-[#787671] hover:text-slate-800 dark:text-[#96969f]'}`}>
                    <Code2 className="w-3.5 h-3.5" />{t('workbench.tableSchemaTab', { db: selectedTable.db, table: selectedTable.table })}
                  </button>
                )}
              </div>
              {bottomTab === 'results' && result && result.columns.length > 0 && (
                <div className="flex items-center gap-1.5">
                  <button onClick={async () => { await copyToClipboard(sqlResultToCSV(result)); toast.success(t('workbench.copiedCsv')) }} className={EXPORT_BTN}><Copy className="w-3 h-3" />{t('workbench.copyCsv')}</button>
                  <button onClick={async () => { await copyToClipboard(sqlResultToJSON(result)); toast.success(t('workbench.copiedJson')) }} className={EXPORT_BTN}><Copy className="w-3 h-3" />{t('workbench.copyJson')}</button>
                </div>
              )}
            </div>

            <div className="flex-1 overflow-auto">
              {bottomTab === 'schema' && selectedTable ? (
                <div className="p-4 space-y-4">
                  {loadingDetail ? (
                    <div className="py-10 text-center text-xs text-[#94928c]"><Loader2 className="w-4 h-4 animate-spin inline mr-1.5" />{t('workbench.loadingTableSchema')}</div>
                  ) : (
                    <>
                      <div className="flex items-center justify-between">
                        <h3 className="text-xs font-mono font-semibold text-slate-800 dark:text-[#dcdce1]">{selectedTable.db}.{selectedTable.table}</h3>
                        <div className="flex items-center gap-3">
                          <button onClick={() => void openTableInDataGrid(selectedTable.db, selectedTable.table)} className="inline-flex items-center gap-1 text-xs text-indigo-500 hover:underline">
                            <TableProperties className="w-3.5 h-3.5" />{t('dataGrid.dataTab')}
                          </button>
                          <button onClick={() => setQuery(`SELECT * FROM ${quoteSQLTable(connection.type, selectedTable.db, selectedTable.table)} LIMIT 100;`)} className="text-xs text-indigo-500 hover:underline">
                            {t('workbench.insertSelectQuery')}
                          </button>
                        </div>
                      </div>
                      {tableDetail?.columns && tableDetail.columns.length > 0 && (
                        <div className="rounded-lg border border-[#e0ddd6] dark:border-[#2e2e34] overflow-hidden">
                          <table className="w-full text-left text-xs font-mono">
                            <thead className="bg-[#eae8e2] dark:bg-[#202024] text-[#787671] dark:text-[#96969f]">
                              <tr>
                                {(['workbench.colName', 'workbench.colType', 'workbench.colNullable', 'workbench.colDefault', 'workbench.colComment'] as const).map((k) => (
                                  <th key={k} className="px-3 py-2">{t(k)}</th>
                                ))}
                              </tr>
                            </thead>
                            <tbody className="divide-y divide-slate-100 dark:divide-[#2a2a30]">
                              {tableDetail.columns.map((c) => (
                                <tr key={c.name}>
                                  <td className="px-3 py-1.5 text-[#1d1d1f] dark:text-[#ececef]"><span className="inline-flex items-center gap-1.5">{c.primary_key && <KeyRound className="w-3 h-3 text-amber-500 shrink-0" />}{c.name}</span></td>
                                  <td className="px-3 py-1.5 text-indigo-500 dark:text-indigo-400">{c.type}</td>
                                  <td className="px-3 py-1.5 text-[#787671]">{c.nullable ? 'YES' : 'NO'}</td>
                                  <td className="px-3 py-1.5 text-[#787671]">{c.default || '-'}</td>
                                  <td className="px-3 py-1.5 text-[#787671] font-sans">{c.comment || '-'}</td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        </div>
                      )}
                      {tableDetail?.create_table && (
                        <div>
                          <div className="text-xs font-medium text-[#787671] dark:text-[#96969f] mb-1.5">SHOW CREATE TABLE</div>
                          <div className="relative">
                            <button
                              type="button" onClick={() => void handleCopyCreateTable()} title={t('common.copy')}
                              className="absolute top-2 right-2 inline-flex items-center gap-1 px-2 py-1 rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6]/90 dark:bg-[#161618]/90 backdrop-blur-sm text-[11px] font-sans text-[#5c5b57] dark:text-[#c8c8cf] hover:text-[#1d1d1f] dark:hover:text-white hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30] transition-colors"
                            >
                              {copiedCreateTable ? <Check className="w-3.5 h-3.5 text-emerald-500" /> : <Copy className="w-3.5 h-3.5" />}<span>{t('common.copy')}</span>
                            </button>
                            <pre className="rounded-lg border border-[#e0ddd6] dark:border-[#2e2e34] bg-[#f1f0ec] dark:bg-[#202024] p-3.5 pr-20 text-xs font-mono text-[#3f3e3b] dark:text-[#c8c8cf] whitespace-pre-wrap overflow-x-auto">
                              {tableDetail.create_table}
                            </pre>
                          </div>
                        </div>
                      )}
                    </>
                  )}
                </div>
              ) : sqlError ? (
                <div className="p-5">
                  <div className={`rounded-xl border p-4 text-xs space-y-1.5 ${sqlError.blocked ? 'border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-300' : 'border-rose-500/40 bg-rose-500/10 text-rose-700 dark:text-rose-300'}`}>
                    <div className="font-semibold flex items-center gap-1.5"><ShieldAlert className="w-4 h-4" />{sqlError.blocked ? t('workbench.guardBlockedSql') : t('workbench.sqlExecError')}</div>
                    <div className="font-mono whitespace-pre-wrap">{sqlError.message}</div>
                    {sqlError.reason && <div className="opacity-80">{t('workbench.blockReason', { reason: sqlError.reason })}</div>}
                  </div>
                </div>
              ) : !result ? (
                <div className="h-full flex items-center justify-center text-xs text-[#94928c]">{t('workbench.sqlEmptyHint')}</div>
              ) : (
                <div className="flex flex-col h-full">
                  {result.truncated && (
                    <div className="flex items-center gap-2 px-4 py-2 bg-amber-500/10 border-b border-amber-500/30 text-xs text-amber-600 dark:text-amber-300 shrink-0">
                      <AlertTriangle className="w-4 h-4 shrink-0" /><span>{result.hint || t('workbench.resultTruncatedHint')}</span>
                    </div>
                  )}
                  <div className="flex-1 overflow-auto">
                    {result.columns.length === 0 ? (
                      <div className="p-6 text-xs text-emerald-500 font-mono">Query OK ({result.row_count} rows affected, {formatDuration(result.duration_ms)})</div>
                    ) : (
                      <table className="w-full text-left border-collapse text-xs font-mono">
                        <thead className="sticky top-0 bg-[#eae8e2] dark:bg-[#202024] border-b border-[#e0ddd6] dark:border-[#2e2e34] text-[#5c5b57] dark:text-[#c8c8cf]">
                          <tr>
                            <th className="px-3 py-2 text-[#94928c] w-10">#</th>
                            {result.columns.map((col, idx) => <th key={`${col}-${idx}`} className="px-3 py-2 font-semibold whitespace-nowrap">{col}</th>)}
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-slate-100 dark:divide-[#2a2a30]/80">
                          {result.rows.map((row, rIdx) => (
                            <tr key={rIdx} className="hover:bg-indigo-500/5 dark:hover:bg-indigo-500/10">
                              <td className="px-3 py-1.5 text-[#94928c] select-none">{rIdx + 1}</td>
                              {row.map((cell, cIdx) => {
                                const cellText = formatCell(cell)
                                return (
                                  <td key={cIdx} onContextMenu={(e) => openCellMenu(e, row, cIdx, cellText)} className="px-2.5 py-1 text-slate-800 dark:text-[#dcdce1] max-w-md truncate whitespace-nowrap" title={cellText}>
                                    {cell === null || cell === undefined ? <span className="text-[#94928c] italic">NULL</span> : cellText}
                                  </td>
                                )
                              })}
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    )}
                  </div>
                </div>
              )}
            </div>
          </>
        )}
      </div>

      {ctxMenu && <ContextMenu x={ctxMenu.x} y={ctxMenu.y} items={ctxMenu.items} onClose={() => setCtxMenu(null)} />}
    </div>
  )
}
