import React, { useCallback, useEffect, useState } from 'react'
import {
  Search, RefreshCw, CheckCircle2, XCircle, ShieldBan, ShieldCheck, ShieldAlert,
  ChevronLeft, ChevronRight, X, Copy, Clock, Terminal, Cpu, Globe, Loader2,
  FolderOpen, FileCode2, AppWindow,
} from 'lucide-react'
import { api, ApiError } from '../api/client'
import type { AuditLog, Connection } from '../types/api'
import { copyToClipboard, formatDateTime, formatDuration } from '../utils/format'
import { useI18n } from '../i18n'
import { useToast } from '../components/Toast'
import { Button } from '../components/ui/button'
import { Input } from '../components/ui/input'
import { Badge } from '../components/ui/badge'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../components/ui/select'

const PAGE_SIZE = 50
const ALL_SENTINEL = '__all__'

const getCwdBasename = (cwd?: string) => {
  if (!cwd) return ''
  const parts = cwd.replace(/\\/g, '/').split('/').filter(Boolean)
  return parts.length > 0 ? parts[parts.length - 1] : cwd
}
const buildCallerTooltip = (row: AuditLog) =>
  [row.caller_app, row.caller_cwd && `CWD: ${row.caller_cwd}`, row.caller_path && `Path: ${row.caller_path}`].filter(Boolean).join('\n')

export const HistoryPage: React.FC<{ refreshKey: number }> = ({ refreshKey }) => {
  const { t } = useI18n()
  const toast = useToast()
  const [items, setItems] = useState<AuditLog[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [connections, setConnections] = useState<Connection[]>([])
  const [alias, setAlias] = useState('')
  const [status, setStatus] = useState('')
  const [source, setSource] = useState('')
  const [callerApp, setCallerApp] = useState('')
  const [keyword, setKeyword] = useState('')
  const [page, setPage] = useState(0)
  const [selected, setSelected] = useState<AuditLog | null>(null)
  const [loadingDetail, setLoadingDetail] = useState(false)

  useEffect(() => {
    api.listConnections().then((l) => setConnections(l || [])).catch(() => {})
  }, [refreshKey])

  const loadLogs = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.listAuditLogs({
        alias: alias || undefined, status: status || undefined, source: source || undefined,
        caller_app: callerApp.trim() || undefined, keyword: keyword.trim() || undefined,
        limit: PAGE_SIZE, offset: page * PAGE_SIZE,
      })
      setItems(res.items || [])
      setTotal(res.total || 0)
    } catch (err) {
      if (!(err instanceof ApiError && err.status === 423))
        toast.error(err instanceof ApiError ? err.message : t('history.loadFailed'))
    } finally { setLoading(false) }
  }, [alias, status, source, callerApp, keyword, page, toast, t])

  useEffect(() => { void loadLogs() }, [loadLogs, refreshKey])

  const openDetail = async (row: AuditLog) => {
    setSelected(row); setLoadingDetail(true)
    try { setSelected(await api.getAuditLog(row.id)) }
    catch (err) { toast.error(err instanceof ApiError ? err.message : t('history.loadDetailFailed')) }
    finally { setLoadingDetail(false) }
  }

  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))

  const renderStatusBadge = (st: string) => {
    const cfg = st === 'success'
      ? { cls: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400', icon: <CheckCircle2 className="w-3 h-3" />, label: t('history.statusSuccess') }
      : st === 'blocked'
        ? { cls: 'border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400', icon: <ShieldBan className="w-3 h-3" />, label: t('history.statusBlocked') }
        : { cls: 'border-rose-500/30 bg-rose-500/10 text-rose-600 dark:text-rose-400', icon: <XCircle className="w-3 h-3" />, label: t('history.statusError') }
    return <span className={`inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] font-medium ${cfg.cls}`}>{cfg.icon}{cfg.label}</span>
  }

  const renderSourceBadge = (src: string) => {
    const cfg = src === 'mcp'
      ? { cls: 'border-purple-500/30 bg-purple-500/10 text-purple-600 dark:text-purple-400', icon: <Cpu className="w-3 h-3" />, label: 'MCP' }
      : src === 'cli'
        ? { cls: 'border-sky-500/30 bg-sky-500/10 text-sky-600 dark:text-sky-400', icon: <Terminal className="w-3 h-3" />, label: 'CLI' }
        : { cls: 'border-border bg-muted text-muted-foreground', icon: <Globe className="w-3 h-3" />, label: 'Web' }
    return <span className={`inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] font-mono font-medium ${cfg.cls}`}>{cfg.icon}{cfg.label}</span>
  }

  const renderApprovalBadge = (approvalStatus?: string) => {
    if (!approvalStatus) return null
    const st = approvalStatus.toLowerCase()
    if (['approved', 'approved_once', 'approve_once', 'once'].includes(st))
      return <Badge variant="outline" className="border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 text-[10px]"><ShieldCheck className="w-2.5 h-2.5" />{t('history.approvalOnce')}</Badge>
    if (['approved_session', 'approve_session', 'session'].includes(st))
      return <Badge variant="outline" className="border-indigo-500/30 bg-indigo-500/10 text-indigo-600 dark:text-indigo-400 text-[10px]"><ShieldCheck className="w-2.5 h-2.5" />{t('history.approvalSession')}</Badge>
    if (st === 'denied' || st === 'deny')
      return <Badge variant="destructive" className="text-[10px]"><ShieldAlert className="w-2.5 h-2.5" />{t('history.approvalDenied')}</Badge>
    if (['timeout', 'timed_out', 'expired'].includes(st))
      return <Badge variant="outline" className="border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400 text-[10px]"><Clock className="w-2.5 h-2.5" />{t('history.approvalTimeout')}</Badge>
    if (st === 'auto') return <Badge variant="outline" className="text-[10px]">{t('history.approvalAuto')}</Badge>
    return <Badge variant="outline" className="text-[10px] font-mono">{approvalStatus}</Badge>
  }

  const setFilter = (setter: (v: string) => void) => (v: string) => { setter(v === ALL_SENTINEL ? '' : v); setPage(0) }

  return (
    <div className="max-w-7xl mx-auto px-3 sm:px-4 py-3 space-y-3">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-foreground tracking-tight">{t('history.title')}</h1>
          <p className="text-xs text-muted-foreground mt-0.5">{t('history.subtitle')}</p>
        </div>
        <Button variant="outline" size="sm" onClick={() => void loadLogs()} className="self-start sm:self-auto">
          <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />{t('history.refreshLogs')}
        </Button>
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-6 gap-2.5 rounded-xl border border-border bg-card p-3">
        <Select value={alias || ALL_SENTINEL} onValueChange={setFilter(setAlias)}>
          <SelectTrigger><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL_SENTINEL}>{t('history.allConnections')}</SelectItem>
            {connections.map((c) => <SelectItem key={c.id} value={c.alias}>{c.alias} ({c.type})</SelectItem>)}
          </SelectContent>
        </Select>

        <Select value={status || ALL_SENTINEL} onValueChange={setFilter(setStatus)}>
          <SelectTrigger><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL_SENTINEL}>{t('history.allStatuses')}</SelectItem>
            <SelectItem value="success">{t('history.statusSuccessOpt')}</SelectItem>
            <SelectItem value="error">{t('history.statusErrorOpt')}</SelectItem>
            <SelectItem value="blocked">{t('history.statusBlockedOpt')}</SelectItem>
          </SelectContent>
        </Select>

        <Select value={source || ALL_SENTINEL} onValueChange={setFilter(setSource)}>
          <SelectTrigger><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL_SENTINEL}>{t('history.allSources')}</SelectItem>
            <SelectItem value="mcp">MCP</SelectItem>
            <SelectItem value="cli">CLI</SelectItem>
            <SelectItem value="web">Web</SelectItem>
          </SelectContent>
        </Select>

        <div className="relative">
          <AppWindow className="w-3.5 h-3.5 text-muted-foreground absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
          <Input type="text" value={callerApp} onChange={(e) => { setCallerApp(e.target.value); setPage(0) }} placeholder={t('history.allCallers')} className="pl-8" />
        </div>

        <div className="relative lg:col-span-2">
          <Search className="w-3.5 h-3.5 text-muted-foreground absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
          <Input type="text" value={keyword} onChange={(e) => { setKeyword(e.target.value); setPage(0) }} placeholder={t('history.searchPlaceholder')} className="pl-8" />
        </div>
      </div>

      <div className="rounded-xl border border-border bg-card overflow-hidden shadow-sm">
        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse text-xs">
            <thead className="bg-muted/60 border-b border-border text-[11px] text-muted-foreground">
              <tr>
                <th className="py-2.5 px-4 font-medium whitespace-nowrap">{t('history.colTime')}</th>
                <th className="py-2.5 px-3 font-medium">{t('history.colSource')}</th>
                <th className="py-2.5 px-3 font-medium">{t('history.colTarget')}</th>
                <th className="py-2.5 px-3 font-medium">{t('history.colAction')}</th>
                <th className="py-2.5 px-3 font-medium">{t('history.colCommand')}</th>
                <th className="py-2.5 px-3 font-medium">{t('history.colStatus')}</th>
                <th className="py-2.5 px-4 font-medium text-right">{t('history.colDuration')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border/70">
              {loading && items.length === 0 ? (
                <tr><td colSpan={7} className="py-14 text-center text-muted-foreground"><Loader2 className="w-4 h-4 animate-spin inline mr-2" />{t('history.loadingLogs')}</td></tr>
              ) : items.length === 0 ? (
                <tr><td colSpan={7} className="py-14 text-center text-muted-foreground">{t('history.emptyLogs')}</td></tr>
              ) : items.map((row) => (
                <tr key={row.id} onClick={() => void openDetail(row)} className="cursor-pointer hover:bg-indigo-500/5 dark:hover:bg-indigo-500/10 transition-colors">
                  <td className="py-2.5 px-4 font-mono text-muted-foreground whitespace-nowrap">{formatDateTime(row.created_at)}</td>
                  <td className="py-2.5 px-3 whitespace-nowrap">
                    <div className="flex items-center gap-1.5" title={buildCallerTooltip(row)}>
                      {renderSourceBadge(row.source)}
                      {(row.caller_app || row.caller_cwd) && (
                        <div className="flex flex-col min-w-0 leading-tight">
                          {row.caller_app && (
                            <span className="inline-flex items-center gap-1 text-[11px] font-medium text-foreground max-w-[130px] truncate">
                              <AppWindow className="w-3 h-3 text-muted-foreground shrink-0" />
                              <span className="truncate">{row.caller_app}</span>
                            </span>
                          )}
                          {row.caller_cwd && (
                            <span className="inline-flex items-center gap-0.5 text-[10px] font-mono text-muted-foreground max-w-[130px] truncate">
                              <FolderOpen className="w-2.5 h-2.5 shrink-0 opacity-70" />
                              <span className="truncate">{getCwdBasename(row.caller_cwd)}</span>
                            </span>
                          )}
                        </div>
                      )}
                    </div>
                  </td>
                  <td className="py-2.5 px-3 whitespace-nowrap">
                    <span className="font-mono font-medium text-foreground">{row.connection_alias}</span>
                    <span className="ml-1.5 text-[10px] text-muted-foreground uppercase">{row.connection_type}</span>
                  </td>
                  <td className="py-2.5 px-3 font-mono text-muted-foreground whitespace-nowrap">{row.action}</td>
                  <td className="py-2.5 px-3 max-w-md">
                    <div className="font-mono text-foreground/90 truncate">{row.command}</div>
                    {row.block_reason && <div className="text-[11px] text-amber-500 truncate mt-0.5">{t('history.blockReasonPrefix')} {row.block_reason}</div>}
                  </td>
                  <td className="py-2.5 px-3 whitespace-nowrap">
                    <div className="flex items-center gap-1.5 flex-wrap">{renderStatusBadge(row.status)}{renderApprovalBadge(row.approval_status)}</div>
                  </td>
                  <td className="py-2.5 px-4 font-mono text-right text-muted-foreground whitespace-nowrap">{formatDuration(row.duration_ms)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        <div className="flex items-center justify-between px-4 py-3 border-t border-border bg-muted/40 text-xs text-muted-foreground">
          <span>{t('history.paginationSummary', { total, page: page + 1, totalPages })}</span>
          <div className="flex items-center gap-1.5">
            <Button variant="outline" size="xs" disabled={page === 0} onClick={() => setPage((p) => Math.max(0, p - 1))}>
              <ChevronLeft className="w-3.5 h-3.5" />{t('history.prevPage')}
            </Button>
            <Button variant="outline" size="xs" disabled={page + 1 >= totalPages} onClick={() => setPage((p) => p + 1)}>
              {t('history.nextPage')}<ChevronRight className="w-3.5 h-3.5" />
            </Button>
          </div>
        </div>
      </div>

      {selected && (
        <div className="fixed inset-0 z-50 flex justify-end bg-black/60 backdrop-blur-xs" onClick={() => setSelected(null)}>
          <div className="w-full max-w-2xl h-full bg-card border-l border-border shadow-2xl flex flex-col overflow-hidden" onClick={(e) => e.stopPropagation()}>
            <div className="flex items-center justify-between px-6 py-4 border-b border-border">
              <div className="flex items-center gap-2 flex-wrap min-w-0">
                <span className="font-mono text-sm font-semibold text-foreground">Audit #{selected.id}</span>
                {renderStatusBadge(selected.status)}
                {renderSourceBadge(selected.source)}
                {renderApprovalBadge(selected.approval_status)}
              </div>
              <button onClick={() => setSelected(null)} className="p-1.5 rounded-lg text-muted-foreground hover:text-foreground hover:bg-accent"><X className="w-5 h-5" /></button>
            </div>

            <div className="flex-1 overflow-y-auto p-6 space-y-5">
              <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 text-xs">
                {[
                  { label: t('history.detailTarget'), value: selected.connection_alias, truncate: true },
                  { label: t('history.detailAction'), value: selected.action },
                  { label: t('history.detailDuration'), value: <span className="inline-flex items-center gap-1"><Clock className="w-3 h-3 text-muted-foreground" />{formatDuration(selected.duration_ms)}</span> },
                  { label: t('history.detailExitCode'), value: selected.exit_code },
                ].map((m, i) => (
                  <div key={i} className="rounded-lg border border-border bg-muted/50 p-3">
                    <div className="text-muted-foreground mb-1">{m.label}</div>
                    <div className={`font-mono font-medium text-foreground ${m.truncate ? 'truncate' : ''}`}>{m.value}</div>
                  </div>
                ))}
              </div>

              {(selected.caller_app || selected.caller_path || selected.caller_cwd || selected.approval_status) && (
                <div className="rounded-xl border border-border bg-muted/40 p-3.5 space-y-2 text-xs">
                  <div className="flex items-center justify-between gap-2 flex-wrap">
                    <div className="flex items-center gap-2">
                      <AppWindow className="w-3.5 h-3.5 text-muted-foreground shrink-0" />
                      <span className="text-muted-foreground">{t('history.caller')}:</span>
                      <span className="font-mono font-medium text-foreground">{selected.caller_app || '-'}</span>
                    </div>
                    {selected.approval_status && (
                      <div className="flex items-center gap-1.5">
                        <span className="text-muted-foreground">{t('history.approvalStatus')}:</span>
                        {renderApprovalBadge(selected.approval_status)}
                      </div>
                    )}
                  </div>
                  {selected.caller_path && (
                    <div className="flex items-start gap-2 text-[11px]">
                      <FileCode2 className="w-3.5 h-3.5 text-muted-foreground shrink-0 mt-0.5" />
                      <span className="text-muted-foreground shrink-0">{t('history.callerPath')}:</span>
                      <span className="font-mono text-foreground/90 break-all">{selected.caller_path}</span>
                    </div>
                  )}
                  {selected.caller_cwd && (
                    <div className="flex items-start gap-2 text-[11px]">
                      <FolderOpen className="w-3.5 h-3.5 text-muted-foreground shrink-0 mt-0.5" />
                      <span className="text-muted-foreground shrink-0">{t('history.callerCwd')}:</span>
                      <span className="font-mono text-foreground/90 break-all">{selected.caller_cwd}</span>
                    </div>
                  )}
                </div>
              )}

              <div className="text-xs text-muted-foreground">
                {t('history.detailTime')}<span className="font-mono">{formatDateTime(selected.created_at)}</span>
              </div>

              {selected.block_reason && (
                <div className="rounded-xl border border-amber-500/30 bg-amber-500/10 p-3.5 text-xs text-amber-600 dark:text-amber-300">
                  <div className="font-semibold mb-1">{t('history.detailBlockReason')}</div>
                  <div className="font-mono">{selected.block_reason}</div>
                </div>
              )}

              <div>
                <div className="flex items-center justify-between mb-1.5">
                  <span className="text-xs font-medium text-foreground/85">{t('history.fullCommand')}</span>
                  <button onClick={async () => { await copyToClipboard(selected.command); toast.success(t('history.copiedCommand')) }} className="inline-flex items-center gap-1 text-xs text-indigo-500 hover:underline">
                    <Copy className="w-3 h-3" />{t('common.copy')}
                  </button>
                </div>
                <pre className="rounded-xl border border-border bg-muted/50 p-3.5 text-xs font-mono text-foreground whitespace-pre-wrap break-all">{selected.command}</pre>
              </div>

              <div>
                <div className="flex items-center justify-between mb-1.5">
                  <span className="text-xs font-medium text-foreground/85">{t('history.fullOutput')}</span>
                  {(selected.output_full || selected.output_preview) && (
                    <button onClick={async () => { await copyToClipboard(selected.output_full || selected.output_preview || ''); toast.success(t('history.copiedOutput')) }} className="inline-flex items-center gap-1 text-xs text-indigo-500 hover:underline">
                      <Copy className="w-3 h-3" />{t('history.copyOutput')}
                    </button>
                  )}
                </div>
                {loadingDetail ? (
                  <div className="rounded-xl border border-border bg-muted/50 p-6 text-center text-xs text-muted-foreground">
                    <Loader2 className="w-4 h-4 animate-spin inline mr-1.5" />{t('history.loadingOutput')}
                  </div>
                ) : (
                  <pre className="rounded-xl border border-border bg-muted/50 p-3.5 text-xs font-mono text-foreground/85 whitespace-pre-wrap break-all max-h-[45vh] overflow-y-auto">
                    {selected.output_full || selected.output_preview || t('history.noOutput')}
                  </pre>
                )}
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
