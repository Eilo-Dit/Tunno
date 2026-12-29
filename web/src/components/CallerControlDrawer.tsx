import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Bot, PauseCircle, PlayCircle, RefreshCw, RotateCcw, ShieldAlert, ShieldBan, ShieldCheck,
  FolderOpen, Terminal, Cpu, Globe, Layers, Loader2,
} from 'lucide-react'
import { api, ApiError, getSessionToken } from '../api/client'
import type { ActiveCaller, CallerACLMode, CallerACLRule, Connection } from '../types/api'
import { formatDateTime, getPresetMeta } from '../utils/format'
import { useI18n } from '../i18n'
import { useToast } from './Toast'
import { ConnectionIcon } from './ConnectionIcon'
import { Button } from './ui/button'
import { Badge } from './ui/badge'
import { Switch } from './ui/switch'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from './ui/dialog'

interface CallerEntry {
  key: string; app: string; cwd: string; isWildcard: boolean; active?: ActiveCaller; paused: boolean; ruleCount: number
}

const ACL_MODES: CallerACLMode[] = ['inherit', 'read-only', 'read-write', 'deny']
const MODE_ACTIVE_CLASS: Record<CallerACLMode, string> = {
  inherit: 'bg-background text-foreground shadow-xs border-border',
  'read-only': 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 border-emerald-500/40',
  'read-write': 'bg-amber-500/15 text-amber-700 dark:text-amber-300 border-amber-500/40',
  deny: 'bg-rose-500/15 text-rose-700 dark:text-rose-300 border-rose-500/40',
}
const MODE_LABEL_KEY = {
  inherit: 'callers.modeInherit',
  'read-only': 'callers.modeReadOnly',
  'read-write': 'callers.modeReadWrite',
  deny: 'callers.modeDeny',
} as const

function shortenPath(p: string): string {
  if (!p || p === '*') return p
  const parts = p.replace(/\\/g, '/').split('/').filter(Boolean)
  return parts.length <= 2 ? p : `…/${parts.slice(-2).join('/')}`
}

export const CallerControlDrawer: React.FC<{ open: boolean; onClose: () => void; onActiveCountChange?: (count: number) => void }> = ({
  open, onClose, onActiveCountChange,
}) => {
  const { t } = useI18n()
  const toast = useToast()
  const [callers, setCallers] = useState<ActiveCaller[]>([])
  const [rules, setRules] = useState<CallerACLRule[]>([])
  const [connections, setConnections] = useState<Connection[]>([])
  const [loading, setLoading] = useState(false)
  const [selectedKey, setSelectedKey] = useState('')
  const [persist, setPersist] = useState(true)
  const [busyKey, setBusyKey] = useState<string | null>(null)
  const reconnectRef = useRef<number | null>(null)

  const loadData = useCallback(async (silent = false) => {
    if (!silent) setLoading(true)
    try {
      const [snap, conns] = await Promise.all([api.listCallers(), api.listConnections()])
      const nextCallers = snap.callers || []
      setCallers(nextCallers)
      setRules(snap.rules || [])
      setConnections(conns || [])
      onActiveCountChange?.(nextCallers.length)
    } catch (err) {
      if (!silent && !(err instanceof ApiError && err.status === 423))
        toast.error(err instanceof ApiError ? err.message : t('common.unknownError'))
    } finally { if (!silent) setLoading(false) }
  }, [onActiveCountChange, toast, t])

  useEffect(() => { if (open) void loadData() }, [open, loadData])

  useEffect(() => {
    if (!open) return
    let closed = false
    let es: EventSource | null = null
    const connect = () => {
      if (closed) return
      const token = getSessionToken()
      es = new EventSource(token ? `/api/events?token=${encodeURIComponent(token)}` : '/api/events')
      es.addEventListener('caller_updated', () => void loadData(true))
      es.onerror = () => {
        es?.close(); es = null
        if (!closed) reconnectRef.current = window.setTimeout(connect, 3000)
      }
    }
    connect()
    return () => {
      closed = true
      if (reconnectRef.current) { window.clearTimeout(reconnectRef.current); reconnectRef.current = null }
      es?.close()
    }
  }, [open, loadData])

  const entries = useMemo<CallerEntry[]>(() => {
    const map = new Map<string, CallerEntry>()
    const ruleCountMap = new Map<string, number>()
    for (const r of rules) if (r.mode !== 'inherit') ruleCountMap.set(r.caller_key, (ruleCountMap.get(r.caller_key) || 0) + 1)

    const seenApps = new Set<string>()
    for (const c of callers) {
      const app = c.app || c.source || 'Unknown'
      seenApps.add(app)
      map.set(c.key, { key: c.key, app, cwd: c.cwd, isWildcard: c.key.endsWith('|*'), active: c, paused: c.paused, ruleCount: ruleCountMap.get(c.key) || 0 })
    }
    for (const r of rules) {
      if (!map.has(r.caller_key)) {
        const [app, cwd = '*'] = r.caller_key.split('|')
        seenApps.add(app)
        map.set(r.caller_key, { key: r.caller_key, app, cwd, isWildcard: cwd === '*', paused: false, ruleCount: ruleCountMap.get(r.caller_key) || 0 })
      }
    }
    for (const app of seenApps) {
      const wildKey = `${app}|*`
      if (!map.has(wildKey)) map.set(wildKey, { key: wildKey, app, cwd: '*', isWildcard: true, paused: false, ruleCount: ruleCountMap.get(wildKey) || 0 })
    }
    return [...map.values()].sort((a, b) =>
      a.isWildcard !== b.isWildcard ? (a.isWildcard ? 1 : -1)
        : Boolean(a.active) !== Boolean(b.active) ? (a.active ? -1 : 1)
          : a.key.localeCompare(b.key)
    )
  }, [callers, rules])

  useEffect(() => {
    if (entries.length === 0) setSelectedKey('')
    else if (!selectedKey || !entries.some((e) => e.key === selectedKey)) setSelectedKey(entries[0].key)
  }, [entries, selectedKey])

  const selectedEntry = useMemo(() => entries.find((e) => e.key === selectedKey) || null, [entries, selectedKey])
  const selectedRulesMap = useMemo(() => {
    const m = new Map<string, CallerACLRule>()
    for (const r of rules) if (r.caller_key === selectedKey) m.set(r.connection_id, r)
    return m
  }, [rules, selectedKey])
  const wildcardConnRule = selectedRulesMap.get('*')

  const showErr = (err: unknown) => toast.error(err instanceof ApiError ? err.message : t('callers.ruleUpdateFailed'))

  const handleSetMode = async (connId: string, mode: CallerACLMode) => {
    if (!selectedKey) return
    const prevRules = rules
    setRules((cur) => {
      const filtered = cur.filter((r) => !(r.caller_key === selectedKey && r.connection_id === connId))
      return mode === 'inherit' ? filtered : [...filtered, { caller_key: selectedKey, connection_id: connId, mode, persist, updated_at: new Date().toISOString() }]
    })
    try {
      await api.setCallerACL({ caller_key: selectedKey, connection_id: connId, mode, persist })
      toast.success(t('callers.ruleUpdated'))
    } catch (err) { setRules(prevRules); showErr(err) }
  }

  const handleTogglePause = async () => {
    if (!selectedEntry) return
    const nextPaused = !selectedEntry.paused
    setBusyKey('pause')
    setCallers((cur) => cur.map((c) => (c.key === selectedEntry.key ? { ...c, paused: nextPaused } : c)))
    try {
      await api.setCallerPaused(selectedEntry.key, nextPaused)
      toast.success(t(nextPaused ? 'callers.pausedToast' : 'callers.resumedToast', { name: selectedEntry.app }))
      void loadData(true)
    } catch (err) { void loadData(true); showErr(err) }
    finally { setBusyKey(null) }
  }

  const handleQuickAll = async (mode: 'read-only' | 'deny') => {
    if (!selectedKey) return
    setBusyKey(mode)
    try {
      await api.setCallerACL({ caller_key: selectedKey, connection_id: '*', mode, persist })
      await loadData(true)
      toast.success(t('callers.ruleUpdated'))
    } catch (err) { showErr(err) }
    finally { setBusyKey(null) }
  }

  const handleResetRules = async () => {
    if (!selectedKey) return
    setBusyKey('reset')
    try {
      for (const r of rules.filter((x) => x.caller_key === selectedKey)) await api.deleteCallerACL(selectedKey, r.connection_id)
      if (selectedEntry?.paused) await api.setCallerPaused(selectedKey, false)
      await loadData(true)
      toast.success(t('callers.resetDone'))
    } catch (err) { showErr(err) }
    finally { setBusyKey(null) }
  }

  return (
    <Dialog open={open} onOpenChange={(v) => !v && onClose()}>
      <DialogContent className="max-w-3xl h-[80vh] max-h-[680px] p-0 flex flex-col overflow-hidden">
        <DialogHeader className="flex-row items-center justify-between gap-3 space-y-0 pr-10">
          <div className="flex items-center gap-2.5 min-w-0">
            <div className="w-8 h-8 rounded-lg bg-emerald-500/15 text-emerald-600 dark:text-emerald-400 border border-emerald-500/30 flex items-center justify-center shrink-0">
              <Bot className="w-4 h-4" />
            </div>
            <div className="min-w-0">
              <DialogTitle className="truncate">{t('callers.title')}</DialogTitle>
              <DialogDescription className="truncate">{t('callers.subtitle')}</DialogDescription>
            </div>
          </div>
          <Button variant="outline" size="xs" onClick={() => void loadData()} disabled={loading}>
            <RefreshCw className={`w-3 h-3 ${loading ? 'animate-spin' : ''}`} />
            {t('common.refresh')}
          </Button>
        </DialogHeader>

        <div className="flex-1 min-h-0 flex flex-col sm:flex-row overflow-hidden">
          <div className="w-full sm:w-64 shrink-0 border-b sm:border-b-0 sm:border-r border-border bg-muted/25 flex flex-col overflow-hidden">
            <div className="px-3 py-2 border-b border-border/70 flex items-center justify-between text-[11px] font-medium text-muted-foreground">
              <span>{t('callers.activeCallers')}</span>
              <Badge variant="secondary" className="text-[10px] px-1.5 py-0">{callers.length}</Badge>
            </div>

            <div className="flex-1 overflow-y-auto p-2 space-y-1">
              {loading && entries.length === 0 ? (
                <div className="py-10 text-center text-xs text-muted-foreground">
                  <Loader2 className="w-4 h-4 animate-spin inline mr-1.5" />{t('common.loading')}
                </div>
              ) : entries.length === 0 ? (
                <div className="py-8 px-3 text-center space-y-1.5">
                  <Bot className="w-7 h-7 mx-auto text-muted-foreground/40" />
                  <div className="text-xs font-medium text-foreground/80">{t('callers.noActiveCallers')}</div>
                  <p className="text-[11px] text-muted-foreground leading-relaxed">{t('callers.noActiveCallersDesc')}</p>
                </div>
              ) : entries.map((entry) => (
                <button
                  key={entry.key}
                  type="button"
                  onClick={() => setSelectedKey(entry.key)}
                  className={`w-full text-left rounded-lg border px-2.5 py-2 transition-all space-y-1 ${
                    entry.key === selectedKey ? 'bg-card border-primary/50 shadow-xs' : 'bg-transparent border-transparent hover:bg-card/60 hover:border-border/60'
                  }`}
                >
                  <div className="flex items-center justify-between gap-1.5">
                    <div className="flex items-center gap-1.5 min-w-0">
                      {entry.isWildcard ? <Globe className="w-3.5 h-3.5 text-indigo-500 shrink-0" />
                        : entry.active?.source === 'mcp' ? <Cpu className="w-3.5 h-3.5 text-purple-500 shrink-0" />
                          : <Terminal className="w-3.5 h-3.5 text-sky-500 shrink-0" />}
                      <span className="text-xs font-semibold text-foreground truncate">{entry.app}</span>
                    </div>
                    <div className="flex items-center gap-1 shrink-0">
                      {entry.paused && <span className="inline-flex items-center gap-0.5 rounded px-1 py-px text-[9px] font-medium bg-rose-500/15 text-rose-600 dark:text-rose-400 border border-rose-500/30">{t('callers.paused')}</span>}
                      {entry.ruleCount > 0 && <span className="rounded px-1 py-px text-[9px] font-mono bg-indigo-500/15 text-indigo-600 dark:text-indigo-400">{entry.ruleCount}</span>}
                    </div>
                  </div>
                  <div className="flex items-center gap-1 text-[10px] font-mono text-muted-foreground truncate" title={entry.isWildcard ? t('callers.appWildcardDesc') : entry.cwd}>
                    <FolderOpen className="w-2.5 h-2.5 shrink-0 opacity-70" />
                    <span className="truncate">{entry.isWildcard ? t('callers.appWildcard', { app: entry.app }) : shortenPath(entry.cwd) || '/'}</span>
                  </div>
                  {entry.active && (
                    <div className="flex items-center justify-between gap-2 text-[10px] text-muted-foreground/80">
                      <span className="truncate font-mono">{entry.active.last_command || entry.active.last_alias || '-'}</span>
                      <span className="shrink-0 font-mono">{t('callers.calls', { count: entry.active.call_count })}</span>
                    </div>
                  )}
                </button>
              ))}
            </div>
          </div>

          <div className="flex-1 min-w-0 flex flex-col overflow-hidden bg-background">
            {!selectedEntry ? (
              <div className="flex-1 flex flex-col items-center justify-center p-6 text-center text-muted-foreground space-y-2">
                <Layers className="w-8 h-8 opacity-30" />
                <div className="text-xs">{t('callers.noActiveCallers')}</div>
              </div>
            ) : (
              <>
                <div className="p-3.5 border-b border-border bg-card/60 space-y-2.5 shrink-0">
                  <div className="flex items-start justify-between gap-3">
                    <div className="min-w-0 space-y-0.5">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="text-sm font-semibold text-foreground">
                          {selectedEntry.isWildcard ? t('callers.appWildcard', { app: selectedEntry.app }) : selectedEntry.app}
                        </span>
                        {selectedEntry.active && <Badge variant="outline" className="text-[10px] font-mono uppercase px-1.5 py-0">{selectedEntry.active.source}</Badge>}
                        {selectedEntry.paused && <Badge variant="destructive" className="text-[10px] px-1.5 py-0">{t('callers.paused')}</Badge>}
                      </div>
                      <div className="text-[11px] font-mono text-muted-foreground truncate" title={selectedEntry.isWildcard ? t('callers.appWildcardDesc') : selectedEntry.cwd}>
                        {selectedEntry.isWildcard ? t('callers.appWildcardDesc') : selectedEntry.cwd || '-'}
                      </div>
                      {selectedEntry.active && (
                        <div className="text-[10px] text-muted-foreground flex items-center gap-2 flex-wrap">
                          <span>{t('callers.lastSeen')}: <span className="font-mono">{formatDateTime(selectedEntry.active.last_seen)}</span></span>
                          {selectedEntry.active.last_command && (
                            <span className="truncate max-w-[260px]">· {t('callers.lastCommand')}: <span className="font-mono text-foreground/80">{selectedEntry.active.last_command}</span></span>
                          )}
                        </div>
                      )}
                    </div>
                    <Button size="xs" variant={selectedEntry.paused ? 'default' : 'destructive'} onClick={() => void handleTogglePause()} disabled={busyKey === 'pause'} className="shrink-0">
                      {selectedEntry.paused ? <><PlayCircle className="w-3.5 h-3.5" />{t('callers.resume')}</> : <><PauseCircle className="w-3.5 h-3.5" />{t('callers.pauseAll')}</>}
                    </Button>
                  </div>

                  <div className="flex items-center justify-between gap-2 flex-wrap pt-1 border-t border-border/60">
                    <div className="flex items-center gap-1.5 flex-wrap">
                      <Button size="xs" variant="outline" onClick={() => void handleQuickAll('read-only')} disabled={busyKey !== null}>
                        <ShieldCheck className="w-3 h-3 text-emerald-500" />{t('callers.allReadOnly')}
                      </Button>
                      <Button size="xs" variant="outline" onClick={() => void handleQuickAll('deny')} disabled={busyKey !== null}>
                        <ShieldBan className="w-3 h-3 text-rose-500" />{t('callers.allDeny')}
                      </Button>
                      <Button size="xs" variant="ghost" onClick={() => void handleResetRules()} disabled={busyKey !== null}>
                        <RotateCcw className="w-3 h-3" />{t('callers.resetRules')}
                      </Button>
                    </div>
                    <label className="inline-flex items-center gap-1.5 text-[11px] text-muted-foreground cursor-pointer select-none">
                      <Switch checked={persist} onCheckedChange={setPersist} />
                      <span>{persist ? t('callers.persistRule') : t('callers.tempRule')}</span>
                    </label>
                  </div>

                  {wildcardConnRule && wildcardConnRule.mode !== 'inherit' && (
                    <div className="flex items-center justify-between gap-2 rounded-md border border-indigo-500/30 bg-indigo-500/10 px-2.5 py-1.5 text-[11px] text-indigo-700 dark:text-indigo-300">
                      <span>* ({t('common.all')}): <strong className="font-mono">{t(MODE_LABEL_KEY[wildcardConnRule.mode])}</strong></span>
                      <button type="button" onClick={() => void handleSetMode('*', 'inherit')} className="text-[10px] underline hover:opacity-80">{t('callers.modeInherit')}</button>
                    </div>
                  )}
                </div>

                <div className="flex-1 overflow-y-auto">
                  {connections.length === 0 ? (
                    <div className="py-12 text-center text-xs text-muted-foreground">{t('callers.noConnections')}</div>
                  ) : (
                    <table className="w-full text-left border-collapse text-xs">
                      <thead className="sticky top-0 z-10 bg-muted/80 backdrop-blur-xs border-b border-border text-[11px] text-muted-foreground">
                        <tr>
                          <th className="py-2 px-3.5 font-medium">{t('callers.connectionCol')}</th>
                          <th className="py-2 px-3.5 font-medium text-right">{t('callers.permissionCol')}</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-border/60">
                        {connections.map((conn) => {
                          const activeMode: CallerACLMode = selectedRulesMap.get(conn.id)?.mode || 'inherit'
                          const preset = getPresetMeta(conn)
                          const isBaseRO = conn.access_mode === 'read-only'
                          return (
                            <tr key={conn.id} className="hover:bg-muted/30 transition-colors">
                              <td className="py-2 px-3.5 min-w-0">
                                <div className="flex items-center gap-2 min-w-0">
                                  <div className="w-6 h-6 rounded-md bg-muted border border-border/70 flex items-center justify-center shrink-0 text-foreground/80">
                                    <ConnectionIcon type={conn.type} className="w-3.5 h-3.5" />
                                  </div>
                                  <div className="min-w-0">
                                    <div className="flex items-center gap-1.5">
                                      <span className="font-mono font-medium text-foreground truncate">{conn.alias}</span>
                                      <span className="text-[10px] text-muted-foreground">{preset.shortLabel}</span>
                                    </div>
                                    <div className="flex items-center gap-1 text-[10px] text-muted-foreground">
                                      <span className={`inline-flex items-center gap-0.5 ${isBaseRO ? 'text-emerald-600 dark:text-emerald-400' : 'text-amber-600 dark:text-amber-400'}`}>
                                        {isBaseRO ? <ShieldCheck className="w-2.5 h-2.5" /> : <ShieldAlert className="w-2.5 h-2.5" />}
                                        {isBaseRO ? t('common.readOnly') : t('common.readWrite')}
                                      </span>
                                      {conn.env && <><span className="opacity-40">·</span><span>{conn.env}</span></>}
                                    </div>
                                  </div>
                                </div>
                              </td>
                              <td className="py-2 px-3.5 text-right whitespace-nowrap">
                                <div className="inline-flex items-center rounded-lg border border-border bg-muted/60 p-0.5 gap-0.5">
                                  {ACL_MODES.map((m) => (
                                    <button
                                      key={m}
                                      type="button"
                                      onClick={() => void handleSetMode(conn.id, m)}
                                      className={`px-2 py-0.5 rounded-md text-[11px] font-medium border transition-all ${
                                        activeMode === m ? MODE_ACTIVE_CLASS[m] : 'border-transparent text-muted-foreground hover:text-foreground'
                                      }`}
                                    >
                                      {t(MODE_LABEL_KEY[m])}
                                    </button>
                                  ))}
                                </div>
                              </td>
                            </tr>
                          )
                        })}
                      </tbody>
                    </table>
                  )}
                </div>
              </>
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}
