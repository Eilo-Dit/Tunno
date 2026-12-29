import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Search, Columns2, Terminal as TerminalIcon, FolderOpen, Copy, Loader2,
  PanelLeftClose, PanelLeftOpen, ShieldAlert, PlugZap, ShieldCheck, Plus, X, Pencil, CopyPlus,
} from 'lucide-react'
import { api, ApiError } from '../api/client'
import type { Connection } from '../types/api'
import { CONNECTION_TYPE_META, copyToClipboard } from '../utils/format'
import { TerminalView } from '../components/TerminalView'
import { FileManager } from '../components/FileManager'
import { SplitResizer } from '../components/SplitResizer'
import { ContextMenu, type ContextMenuItem } from '../components/ContextMenu'
import { useI18n } from '../i18n'
import { useToast } from '../components/Toast'
import { readNumPref } from '../components/workbench/sqlUtils'
import { SQLWorkbench } from '../components/workbench/SQLWorkbench'
import { RedisWorkbench } from '../components/workbench/RedisWorkbench'

interface WorkbenchPageProps {
  openRequest: { connectionId: string; connection?: Connection; nonce: number } | null
  isPageVisible: boolean
  refreshKey: number
}

type SSHLayoutMode = 'split' | 'terminal' | 'files'
interface WorkbenchTab {
  tabId: string
  connectionId: string
  title: string
  sshLayout: SSHLayoutMode
  initialCwd?: string
  initialSftpPath?: string
}

let nextTabSeq = 1

const SSH_LAYOUT_BTNS = [
  { mode: 'split' as const, Icon: Columns2, key: 'workbench.layoutSplit' as const },
  { mode: 'terminal' as const, Icon: TerminalIcon, key: 'workbench.layoutTerminal' as const },
  { mode: 'files' as const, Icon: FolderOpen, key: 'workbench.layoutSftp' as const },
]

export const WorkbenchPage: React.FC<WorkbenchPageProps> = ({ openRequest, isPageVisible, refreshKey }) => {
  const toast = useToast()
  const { t } = useI18n()
  const [connections, setConnections] = useState<Connection[]>([])
  const [loading, setLoading] = useState(true)
  const [tabs, setTabs] = useState<WorkbenchTab[]>([])
  const [activeTabId, setActiveTabId] = useState<string | null>(null)
  const [renamingTabId, setRenamingTabId] = useState<string | null>(null)
  const [renameTabDraft, setRenameTabDraft] = useState('')
  const [sidebarOpen, setSidebarOpen] = useState(true)
  const [sidebarWidth, setSidebarWidth] = useState(() => readNumPref('tunno_wb_sidebar_w', 216, 160, 420))
  const [sshSplitPct, setSshSplitPct] = useState(() => readNumPref('tunno_wb_ssh_split', 58, 25, 80))
  const [ctxMenu, setCtxMenu] = useState<{ x: number; y: number; items: ContextMenuItem[] } | null>(null)
  const [search, setSearch] = useState('')
  const sshContainerRef = useRef<HTMLDivElement | null>(null)
  const lastHandledNonceRef = useRef(0)
  const termCwdGettersRef = useRef<Map<string, () => string | undefined>>(new Map())
  const sftpPathsRef = useRef<Map<string, string>>(new Map())

  const openConnectionTab = useCallback((conn: Connection, forceNew = false, opts?: { sshLayout?: SSHLayoutMode; initialCwd?: string; initialSftpPath?: string }) => {
    setTabs((prev) => {
      if (!forceNew) {
        const existing = prev.find((tab) => tab.connectionId === conn.id)
        if (existing) { setActiveTabId(existing.tabId); return prev }
      }
      const sameCount = prev.filter((tab) => tab.connectionId === conn.id).length
      const tabId = `tab-${nextTabSeq++}`
      setActiveTabId(tabId)
      return [...prev, {
        tabId,
        connectionId: conn.id,
        title: sameCount === 0 ? conn.alias : `${conn.alias} #${sameCount + 1}`,
        sshLayout: opts?.sshLayout ?? (sameCount === 0 ? 'split' : 'terminal'),
        initialCwd: opts?.initialCwd,
        initialSftpPath: opts?.initialSftpPath,
      }]
    })
  }, [])

  const duplicateTab = useCallback((sourceTab: WorkbenchTab, conn: Connection) => {
    if (conn.type !== 'ssh') {
      openConnectionTab(conn, true)
      return
    }
    const termCwd = termCwdGettersRef.current.get(sourceTab.tabId)?.()
    const sftpPath = sftpPathsRef.current.get(sourceTab.tabId)
    const initialCwd = termCwd || (sftpPath && sftpPath !== '/' ? sftpPath : undefined) || sourceTab.initialCwd
    const initialSftpPath = sftpPath || (termCwd?.startsWith('/') ? termCwd : undefined) || sourceTab.initialSftpPath
    openConnectionTab(conn, true, { sshLayout: sourceTab.sshLayout, initialCwd, initialSftpPath })
  }, [openConnectionTab])

  const closeTab = useCallback((tabId: string) => {
    termCwdGettersRef.current.delete(tabId)
    sftpPathsRef.current.delete(tabId)
    setTabs((prev) => {
      const idx = prev.findIndex((tab) => tab.tabId === tabId)
      if (idx === -1) return prev
      const next = prev.filter((tab) => tab.tabId !== tabId)
      setActiveTabId((cur) => (cur !== tabId ? cur : next.length === 0 ? null : next[Math.min(idx, next.length - 1)].tabId))
      return next
    })
  }, [])

  const closeOtherTabs = useCallback((keepTabId: string) => {
    for (const id of termCwdGettersRef.current.keys()) if (id !== keepTabId) termCwdGettersRef.current.delete(id)
    for (const id of sftpPathsRef.current.keys()) if (id !== keepTabId) sftpPathsRef.current.delete(id)
    setTabs((prev) => prev.filter((tab) => tab.tabId === keepTabId))
    setActiveTabId(keepTabId)
  }, [])

  const updateTabLayout = useCallback((tabId: string, sshLayout: SSHLayoutMode) => {
    setTabs((prev) => prev.map((tab) => (tab.tabId === tabId ? { ...tab, sshLayout } : tab)))
  }, [])

  const commitRenameTab = useCallback((tabId: string) => {
    const trimmed = renameTabDraft.trim()
    if (trimmed) setTabs((prev) => prev.map((tab) => (tab.tabId === tabId ? { ...tab, title: trimmed } : tab)))
    setRenamingTabId(null)
  }, [renameTabDraft])

  const loadConnections = useCallback(async () => {
    setLoading(true)
    try {
      setConnections((await api.listConnections()) || [])
    } catch (err) {
      if (!(err instanceof ApiError && err.status === 423)) {
        toast.error(err instanceof ApiError ? err.message : t('workbench.loadConnectionsFailed'))
      }
    } finally {
      setLoading(false)
    }
  }, [toast, t])

  useEffect(() => { loadConnections() }, [loadConnections, refreshKey])

  useEffect(() => {
    if (isPageVisible) void loadConnections()
  }, [isPageVisible, loadConnections])

  useEffect(() => {
    if (!openRequest || openRequest.nonce === lastHandledNonceRef.current) return
    const target = connections.find((c) => c.id === openRequest.connectionId) || openRequest.connection
    if (!target) { void loadConnections(); return }
    if (!connections.some((c) => c.id === target.id)) {
      setConnections((prev) => (prev.some((c) => c.id === target.id) ? prev : [target, ...prev]))
    }
    lastHandledNonceRef.current = openRequest.nonce
    openConnectionTab(target, false)
  }, [openRequest, connections, openConnectionTab, loadConnections])

  const connMap = useMemo(() => new Map(connections.map((c) => [c.id, c])), [connections])
  const openCountByConn = useMemo(() => {
    const m = new Map<string, number>()
    for (const tab of tabs) m.set(tab.connectionId, (m.get(tab.connectionId) || 0) + 1)
    return m
  }, [tabs])

  const filteredConnections = useMemo(() => {
    const q = search.trim().toLowerCase()
    if (!q) return connections
    return connections.filter((c) =>
      c.alias.toLowerCase().includes(q) || c.host.toLowerCase().includes(q) ||
      (c.database_name || '').toLowerCase().includes(q) || c.type.toLowerCase().includes(q)
    )
  }, [connections, search])

  const activeTab = useMemo(() => tabs.find((tab) => tab.tabId === activeTabId) || null, [tabs, activeTabId])
  const activeConn = activeTab ? connMap.get(activeTab.connectionId) || null : null

  const openConnMenu = (e: React.MouseEvent, conn: Connection) => {
    e.preventDefault()
    const isRO = conn.access_mode === 'read-only'
    setCtxMenu({
      x: e.clientX, y: e.clientY,
      items: [
        { label: t('workbench.openNewTab'), icon: <CopyPlus className="w-3.5 h-3.5" />, shortcut: t('workbench.doubleClickShortcut'), onClick: () => openConnectionTab(conn, true) },
        { divider: true },
        { label: t('workbench.copyAlias', { alias: conn.alias }), icon: <Copy className="w-3.5 h-3.5" />, onClick: async () => { await copyToClipboard(conn.alias); toast.success(t('workbench.copiedAlias', { alias: conn.alias })) } },
        {
          label: t('workbench.copyAddress'), icon: <Copy className="w-3.5 h-3.5" />,
          onClick: async () => {
            const addr = conn.type === 'sqlite' ? conn.database_name || conn.host : `${conn.username ? `${conn.username}@` : ''}${conn.host}:${conn.port}`
            await copyToClipboard(addr); toast.success(t('workbench.copiedAddress', { addr }))
          },
        },
        { divider: true },
        {
          label: t('workbench.testConnectivity'), icon: <PlugZap className="w-3.5 h-3.5" />,
          onClick: async () => {
            try {
              const res = await api.testConnection(conn.id)
              if (res.ok) toast.success(t('workbench.connectOk', { alias: conn.alias, latency: res.latency_ms ?? 0 }))
              else toast.error(t('workbench.connectFailed', { alias: conn.alias, error: res.error || t('common.unknownError') }))
            } catch (err) { toast.error(err instanceof ApiError ? err.message : t('workbench.testFailed')) }
          },
        },
        {
          label: isRO ? t('workbench.switchToReadWrite') : t('workbench.switchToReadOnly'),
          icon: isRO ? <ShieldAlert className="w-3.5 h-3.5" /> : <ShieldCheck className="w-3.5 h-3.5" />,
          onClick: async () => {
            const next = isRO ? 'read-write' : 'read-only'
            try {
              const updated = await api.patchAccessMode(conn.id, next)
              setConnections((prev) => prev.map((c) => (c.id === conn.id ? updated : c)))
              toast.success(t('workbench.switchedMode', { alias: conn.alias, mode: next }))
            } catch (err) { toast.error(err instanceof ApiError ? err.message : t('workbench.switchModeFailed')) }
          },
        },
      ],
    })
  }

  const openTabMenu = (e: React.MouseEvent, tab: WorkbenchTab, conn: Connection | undefined) => {
    e.preventDefault()
    setCtxMenu({
      x: e.clientX, y: e.clientY,
      items: [
        ...(conn ? [
          { label: t('workbench.newSession'), icon: <Plus className="w-3.5 h-3.5" />, onClick: () => openConnectionTab(conn, true) },
          ...(conn.type === 'ssh' ? [{ label: t('workbench.duplicateSession'), icon: <CopyPlus className="w-3.5 h-3.5" />, onClick: () => duplicateTab(tab, conn) }] : []),
        ] : []),
        { label: t('workbench.renameTab'), icon: <Pencil className="w-3.5 h-3.5" />, onClick: () => { setRenamingTabId(tab.tabId); setRenameTabDraft(tab.title) } },
        { divider: true },
        { label: t('workbench.closeOtherTabs'), icon: <X className="w-3.5 h-3.5" />, disabled: tabs.length <= 1, onClick: () => closeOtherTabs(tab.tabId) },
        { label: t('workbench.closeCurrentTab'), icon: <X className="w-3.5 h-3.5" />, danger: true, onClick: () => closeTab(tab.tabId) },
      ],
    })
  }

  return (
    <div className="flex h-[calc(100vh-44px)] overflow-hidden bg-background">
      {sidebarOpen && (
        <>
          <aside style={{ width: sidebarWidth }} className="shrink-0 bg-card flex flex-col overflow-hidden">
            <div className="p-2 border-b border-border flex items-center gap-1">
              <div className="relative flex-1">
                <Search className="w-3 h-3 text-muted-foreground absolute left-2.5 top-1/2 -translate-y-1/2" />
                <input
                  type="text" value={search} onChange={(e) => setSearch(e.target.value)}
                  placeholder={t('workbench.searchPlaceholder')}
                  className="w-full rounded-md border border-input bg-background pl-7 pr-2 py-1 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
                />
              </div>
              <button onClick={() => setSidebarOpen(false)} title={t('workbench.collapseSidebar')} className="p-1 rounded-md text-muted-foreground hover:text-foreground hover:bg-accent">
                <PanelLeftClose className="w-3.5 h-3.5" />
              </button>
            </div>

            <div className="flex-1 overflow-y-auto p-1 space-y-0.5">
              {loading && connections.length === 0 ? (
                <div className="py-8 text-center text-xs text-muted-foreground"><Loader2 className="w-4 h-4 animate-spin inline mr-1.5" />{t('common.loading')}</div>
              ) : filteredConnections.length === 0 ? (
                <div className="py-8 text-center text-xs text-muted-foreground">{t('workbench.noConnections')}</div>
              ) : (
                filteredConnections.map((conn) => {
                  const isActive = conn.id === activeConn?.id
                  const meta = CONNECTION_TYPE_META[conn.type]
                  const count = openCountByConn.get(conn.id) || 0
                  return (
                    <div
                      key={conn.id}
                      onClick={() => openConnectionTab(conn, false)}
                      onDoubleClick={() => openConnectionTab(conn, true)}
                      onContextMenu={(e) => openConnMenu(e, conn)}
                      title={t('workbench.sidebarItemTitle')}
                      className={`group w-full flex items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors cursor-pointer select-none ${isActive ? 'bg-accent text-accent-foreground' : 'text-muted-foreground hover:text-foreground hover:bg-accent/50'}`}
                    >
                      <span className={`w-2 h-2 rounded-full shrink-0 ${meta.dotClass}`} title={meta.shortLabel} />
                      <div className="min-w-0 flex-1">
                        <div className="text-xs font-mono font-medium text-foreground truncate">{conn.alias}</div>
                        <div className="text-[10px] font-mono text-muted-foreground truncate">
                          {conn.type === 'sqlite' ? conn.database_name || conn.host : `${conn.host}:${conn.port}`}
                        </div>
                      </div>
                      {count > 0 && <span className="text-[10px] font-mono px-1.5 py-px rounded-full bg-muted text-muted-foreground shrink-0">{count}</span>}
                      <button
                        type="button"
                        onClick={(e) => { e.stopPropagation(); openConnectionTab(conn, true) }}
                        title={t('workbench.newTabTitle', { alias: conn.alias })}
                        className="p-0.5 rounded opacity-0 group-hover:opacity-100 text-muted-foreground hover:text-foreground hover:bg-background transition-opacity shrink-0"
                      >
                        <Plus className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  )
                })
              )}
            </div>
          </aside>
          <SplitResizer
            direction="vertical"
            onDrag={(delta) => setSidebarWidth((w) => Math.min(420, Math.max(160, w + delta)))}
            onDragEnd={() => { try { localStorage.setItem('tunno_wb_sidebar_w', String(sidebarWidth)) } catch { /* ignore */ } }}
          />
        </>
      )}

      <div className="flex-1 flex flex-col min-w-0 overflow-hidden">
        <div className="flex items-center justify-between h-9 px-2 border-b border-border bg-card shrink-0 gap-2">
          <div className="flex items-center gap-1 min-w-0 flex-1 overflow-x-auto">
            {!sidebarOpen && (
              <button onClick={() => setSidebarOpen(true)} title={t('workbench.expandSidebar')} className="p-1.5 rounded-md text-muted-foreground hover:text-foreground hover:bg-accent shrink-0">
                <PanelLeftOpen className="w-3.5 h-3.5" />
              </button>
            )}

            {tabs.length === 0 ? (
              <span className="text-xs text-muted-foreground px-2">{t('workbench.emptyTabsHint')}</span>
            ) : (
              <>
                {tabs.map((tab) => {
                  const conn = connMap.get(tab.connectionId)
                  const isActive = tab.tabId === activeTabId
                  const dotClass = conn ? CONNECTION_TYPE_META[conn.type].dotClass : 'bg-zinc-500'
                  return (
                    <div
                      key={tab.tabId}
                      onClick={() => setActiveTabId(tab.tabId)}
                      onMouseDown={(e) => { if (e.button === 1) { e.preventDefault(); closeTab(tab.tabId) } }}
                      onContextMenu={(e) => openTabMenu(e, tab, conn)}
                      className={`group flex items-center gap-1.5 h-7 px-2.5 rounded-md text-xs font-mono cursor-pointer select-none transition-colors shrink-0 max-w-[200px] ${isActive ? 'bg-accent text-foreground font-medium shadow-sm' : 'text-muted-foreground hover:text-foreground hover:bg-accent/50'}`}
                    >
                      <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${dotClass}`} />
                      {renamingTabId === tab.tabId ? (
                        <input
                          type="text" autoFocus value={renameTabDraft}
                          onChange={(e) => setRenameTabDraft(e.target.value)}
                          onBlur={() => commitRenameTab(tab.tabId)}
                          onKeyDown={(e) => { if (e.key === 'Enter') commitRenameTab(tab.tabId); if (e.key === 'Escape') setRenamingTabId(null) }}
                          onClick={(e) => e.stopPropagation()}
                          className="w-24 bg-background border border-ring rounded px-1 py-0 text-xs outline-none"
                        />
                      ) : (
                        <span className="truncate" onDoubleClick={(e) => { e.stopPropagation(); setRenamingTabId(tab.tabId); setRenameTabDraft(tab.title) }} title={t('workbench.tabTooltip')}>
                          {tab.title}
                        </span>
                      )}
                      <button
                        type="button" onClick={(e) => { e.stopPropagation(); closeTab(tab.tabId) }}
                        title={t('workbench.closeTabTitle')}
                        className="p-0.5 rounded opacity-60 group-hover:opacity-100 hover:bg-background/80 hover:text-destructive transition-opacity shrink-0"
                      >
                        <X className="w-3 h-3" />
                      </button>
                    </div>
                  )
                })}

                {activeConn && (
                  <div className="inline-flex items-center gap-0.5 shrink-0">
                    <button
                      type="button" onClick={() => openConnectionTab(activeConn, true)}
                      title={t('workbench.newTabTitle', { alias: activeConn.alias })}
                      className="inline-flex items-center gap-1 h-7 px-2 rounded-md text-[11px] text-muted-foreground hover:text-foreground hover:bg-accent transition-colors shrink-0"
                    >
                      <Plus className="w-3.5 h-3.5" />
                      <span className="hidden md:inline">{t('workbench.newTabBtn')}</span>
                    </button>
                    {activeTab && activeConn.type === 'ssh' && (
                      <button
                        type="button" onClick={() => duplicateTab(activeTab, activeConn)}
                        title={t('workbench.duplicateTabTitle')}
                        className="inline-flex items-center gap-1 h-7 px-2 rounded-md text-[11px] text-muted-foreground hover:text-foreground hover:bg-accent transition-colors shrink-0"
                      >
                        <CopyPlus className="w-3.5 h-3.5" />
                        <span className="hidden md:inline">{t('workbench.duplicateBtn')}</span>
                      </button>
                    )}
                  </div>
                )}
              </>
            )}
          </div>

          {activeTab && activeConn?.type === 'ssh' && (
            <div className="inline-flex rounded-md border border-border bg-muted p-0.5 text-[11px] shrink-0">
              {SSH_LAYOUT_BTNS.map(({ mode, Icon, key }) => (
                <button
                  key={mode} onClick={() => updateTabLayout(activeTab.tabId, mode)}
                  className={`inline-flex items-center gap-1 px-2 py-0.5 rounded transition-colors ${activeTab.sshLayout === mode ? 'bg-card text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground'}`}
                >
                  <Icon className="w-3 h-3" />{t(key)}
                </button>
              ))}
            </div>
          )}
        </div>

        <div className="flex-1 min-h-0 overflow-hidden relative">
          {tabs.length === 0 ? (
            <div className="h-full flex flex-col items-center justify-center gap-2 text-xs text-muted-foreground">
              <TerminalIcon className="w-7 h-7 opacity-30" />
              <div>{t('workbench.emptyWorkspaceTitle')}</div>
              <div className="text-[11px] opacity-75">{t('workbench.emptyWorkspaceDesc')}</div>
            </div>
          ) : (
            tabs.map((tab) => {
              const conn = connMap.get(tab.connectionId)
              if (!conn) return null
              const isTabActive = tab.tabId === activeTabId
              return (
                <div key={tab.tabId} className={isTabActive ? 'h-full w-full' : 'hidden'}>
                  {conn.type === 'ssh' ? (
                    <div ref={isTabActive ? sshContainerRef : undefined} className="flex flex-row h-full overflow-hidden">
                      {tab.sshLayout !== 'files' && (
                        <div style={tab.sshLayout === 'split' ? { width: `${sshSplitPct}%` } : undefined} className={`${tab.sshLayout === 'split' ? 'h-full shrink-0' : 'h-full w-full'} min-w-0 min-h-0`}>
                          <TerminalView
                            connection={conn}
                            active={isTabActive && isPageVisible}
                            initialCwd={tab.initialCwd}
                            registerCwdGetter={(getter) => {
                              if (getter) termCwdGettersRef.current.set(tab.tabId, getter)
                              else termCwdGettersRef.current.delete(tab.tabId)
                            }}
                            onDuplicate={() => duplicateTab(tab, conn)}
                          />
                        </div>
                      )}
                      {tab.sshLayout === 'split' && (
                        <SplitResizer
                          direction="vertical"
                          onDrag={(delta) => {
                            const total = sshContainerRef.current?.clientWidth || 1000
                            setSshSplitPct((pct) => Math.min(80, Math.max(25, pct + (delta / total) * 100)))
                          }}
                          onDragEnd={() => { try { localStorage.setItem('tunno_wb_ssh_split', String(Math.round(sshSplitPct))) } catch { /* ignore */ } }}
                        />
                      )}
                      {tab.sshLayout !== 'terminal' && (
                        <div className="flex-1 h-full min-w-0 min-h-0">
                          <FileManager
                            connection={conn}
                            compact={tab.sshLayout === 'split'}
                            initialPath={tab.initialSftpPath}
                            onPathChange={(p) => sftpPathsRef.current.set(tab.tabId, p)}
                          />
                        </div>
                      )}
                    </div>
                  ) : conn.type === 'ftp' ? (
                    <FileManager connection={conn} />
                  ) : conn.type === 'redis' ? (
                    <RedisWorkbench connection={conn} />
                  ) : (
                    <SQLWorkbench connection={conn} />
                  )}
                </div>
              )
            })
          )}
        </div>
      </div>

      {ctxMenu && <ContextMenu x={ctxMenu.x} y={ctxMenu.y} items={ctxMenu.items} onClose={() => setCtxMenu(null)} />}
    </div>
  )
}
