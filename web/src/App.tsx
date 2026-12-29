import React, { useCallback, useEffect, useRef, useState } from 'react'
import { Server, Terminal, History, Settings, Zap, Sun, Moon, ShieldAlert, Bot } from 'lucide-react'
import { api, getSessionToken, onVaultLocked } from './api/client'
import type { Connection } from './types/api'
import { I18nProvider, useI18n } from './i18n'
import { ToastProvider } from './components/Toast'
import { Button } from './components/ui/button'
import { Badge } from './components/ui/badge'
import { ConnectAIModal } from './components/ConnectAIModal'
import { VaultUnlockModal } from './components/VaultUnlockModal'
import { ApprovalModal } from './components/ApprovalModal'
import { CallerControlDrawer } from './components/CallerControlDrawer'
import { ConnectionsPage } from './pages/Connections'
import { WorkbenchPage } from './pages/Workbench'
import { HistoryPage } from './pages/History'
import { SettingsPage } from './pages/Settings'

type NavTab = 'connections' | 'workbench' | 'history' | 'settings'

function getInitialTheme(): 'dark' | 'light' {
  try {
    const saved = localStorage.getItem('tunno_theme')
    if (saved === 'light' || saved === 'dark') return saved
  } catch { /* ignore */ }
  return 'dark'
}

const AppShell: React.FC = () => {
  const { t } = useI18n()
  const [activeTab, setActiveTab] = useState<NavTab>('connections')
  const [workbenchRequest, setWorkbenchRequest] = useState<{ connectionId: string; connection?: Connection; nonce: number } | null>(null)
  const [workbenchMounted, setWorkbenchMounted] = useState(false)
  const [connectAIOpen, setConnectAIOpen] = useState(false)
  const [vaultLocked, setVaultLocked] = useState(false)
  const [refreshKey, setRefreshKey] = useState(0)
  const [theme, setTheme] = useState<'dark' | 'light'>(getInitialTheme)
  const [pendingApprovals, setPendingApprovals] = useState(0)
  const [callerDrawerOpen, setCallerDrawerOpen] = useState(false)
  const [activeCallersCount, setActiveCallersCount] = useState(0)
  const callerReconnectRef = useRef<number | null>(null)

  const refreshActiveCallersCount = useCallback(() => {
    api.listCallers().then((s) => setActiveCallersCount(s.callers?.length || 0)).catch(() => {})
  }, [])

  useEffect(() => {
    refreshActiveCallersCount()
    let closed = false
    let es: EventSource | null = null
    const connect = () => {
      if (closed) return
      const token = getSessionToken()
      es = new EventSource(token ? `/api/events?token=${encodeURIComponent(token)}` : '/api/events')
      es.addEventListener('caller_updated', () => refreshActiveCallersCount())
      es.onerror = () => {
        es?.close(); es = null
        if (!closed) callerReconnectRef.current = window.setTimeout(connect, 5000)
      }
    }
    connect()
    return () => {
      closed = true
      if (callerReconnectRef.current) { window.clearTimeout(callerReconnectRef.current); callerReconnectRef.current = null }
      es?.close()
    }
  }, [refreshActiveCallersCount])

  useEffect(() => {
    let active = true
    fetch('/api/settings', { credentials: 'include' })
      .then((r) => (r.ok ? r.json() : null))
      .then((d: { theme?: string } | null) => {
        if (active && (d?.theme === 'dark' || d?.theme === 'light')) setTheme(d.theme)
      })
      .catch(() => {})
    return () => { active = false }
  }, [])

  const handleSetTheme = (next: 'dark' | 'light') => {
    setTheme(next)
    api.patchUIPrefs({ theme: next }).catch(() => {})
  }

  useEffect(() => {
    document.documentElement.classList.toggle('dark', theme === 'dark')
    try { localStorage.setItem('tunno_theme', theme) } catch { /* ignore */ }
    fetch('/api/daemon/theme', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, credentials: 'include', body: JSON.stringify({ theme }),
    }).catch(() => {})
  }, [theme])

  useEffect(() => onVaultLocked(() => setVaultLocked(true)), [])

  const handleOpenWorkbench = (conn: Connection) => {
    setWorkbenchMounted(true)
    setWorkbenchRequest({ connectionId: conn.id, connection: conn, nonce: Date.now() })
    setActiveTab('workbench')
  }

  const handleSelectNav = (tab: NavTab) => {
    if (tab === 'workbench') setWorkbenchMounted(true)
    setActiveTab(tab)
  }

  const navItems: Array<{ key: NavTab; label: string; icon: React.ReactNode }> = [
    { key: 'connections', label: t('nav.connections'), icon: <Server className="w-4 h-4" /> },
    { key: 'workbench', label: t('nav.workbench'), icon: <Terminal className="w-4 h-4" /> },
    { key: 'history', label: t('nav.history'), icon: <History className="w-4 h-4" /> },
    { key: 'settings', label: t('nav.settings'), icon: <Settings className="w-4 h-4" /> },
  ]

  return (
    <div className="min-h-screen flex flex-col bg-background text-foreground">
      <header className="sticky top-0 z-30 h-11 border-b border-border bg-card/85 backdrop-blur-md px-3 sm:px-4 flex items-center justify-between gap-3 shrink-0">
        <div className="flex items-center gap-3.5 min-w-0">
          <button onClick={() => setActiveTab('connections')} className="flex items-center gap-2 shrink-0 group">
            <img src="/icon.svg" alt="Tunno" className="w-6 h-6 rounded-md shadow-sm" />
            <div className="text-left leading-none hidden sm:flex items-center gap-1.5">
              <span className="text-xs font-semibold tracking-tight text-foreground">Tunno</span>
              <span className="text-[10px] font-mono px-1.5 py-0.5 rounded bg-muted text-muted-foreground">tun</span>
            </div>
          </button>

          <nav className="flex items-center gap-0.5 overflow-x-auto">
            {navItems.map((item) => (
              <button
                key={item.key}
                onClick={() => handleSelectNav(item.key)}
                className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-xs font-medium transition-colors whitespace-nowrap ${
                  activeTab === item.key
                    ? 'bg-accent text-accent-foreground'
                    : 'text-muted-foreground hover:text-foreground hover:bg-accent/60'
                }`}
              >
                {item.icon}
                <span>{item.label}</span>
              </button>
            ))}
          </nav>
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
          {pendingApprovals > 0 && (
            <Badge variant="outline" className="border-amber-500/40 bg-amber-500/15 text-amber-600 dark:text-amber-400 text-[11px] font-medium px-2 py-0.5">
              <ShieldAlert className="w-3 h-3" />
              {t('nav.pendingApprovals', { count: pendingApprovals })}
            </Badge>
          )}

          <button
            type="button"
            onClick={() => setCallerDrawerOpen(true)}
            title={t('callers.title')}
            className={`inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md border text-[11px] font-medium transition-colors whitespace-nowrap ${
              activeCallersCount > 0
                ? 'border-emerald-500/40 bg-emerald-500/12 text-emerald-700 dark:text-emerald-300 hover:bg-emerald-500/20'
                : 'border-border bg-background text-muted-foreground hover:text-foreground hover:bg-accent'
            }`}
          >
            {activeCallersCount > 0 ? (
              <span className="relative flex h-2 w-2">
                <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-emerald-400 opacity-75" />
                <span className="relative inline-flex rounded-full h-2 w-2 bg-emerald-500" />
              </span>
            ) : <Bot className="w-3.5 h-3.5" />}
            <span>{activeCallersCount > 0 ? t('callers.navBadge', { count: activeCallersCount }) : t('callers.navIdle')}</span>
          </button>

          <Button
            variant="outline"
            size="icon"
            onClick={() => handleSetTheme(theme === 'dark' ? 'light' : 'dark')}
            title={theme === 'dark' ? t('nav.switchToLight') : t('nav.switchToDark')}
          >
            {theme === 'dark' ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
          </Button>

          <Button size="sm" onClick={() => setConnectAIOpen(true)}>
            <Zap className="w-3.5 h-3.5 text-amber-400 dark:text-amber-500 fill-current" />
            <span>{t('nav.connectAI')}</span>
          </Button>
        </div>
      </header>

      <main className="flex-1 min-h-0">
        {activeTab === 'connections' && <ConnectionsPage onOpenWorkbench={handleOpenWorkbench} refreshKey={refreshKey} />}
        {workbenchMounted && (
          <div className={activeTab === 'workbench' ? 'h-full' : 'hidden'}>
            <WorkbenchPage openRequest={workbenchRequest} isPageVisible={activeTab === 'workbench'} refreshKey={refreshKey} />
          </div>
        )}
        {activeTab === 'history' && <HistoryPage refreshKey={refreshKey} />}
        {activeTab === 'settings' && (
          <SettingsPage
            refreshKey={refreshKey}
            onVaultLocked={() => setVaultLocked(true)}
            theme={theme}
            onThemeChange={handleSetTheme}
            onDataChanged={() => setRefreshKey((k) => k + 1)}
          />
        )}
      </main>

      <ApprovalModal onPendingCountChange={setPendingApprovals} />
      <CallerControlDrawer open={callerDrawerOpen} onClose={() => setCallerDrawerOpen(false)} onActiveCountChange={setActiveCallersCount} />
      <ConnectAIModal open={connectAIOpen} onClose={() => setConnectAIOpen(false)} />
      <VaultUnlockModal open={vaultLocked} onUnlocked={() => { setVaultLocked(false); setRefreshKey((k) => k + 1) }} />
    </div>
  )
}

export const App: React.FC = () => (
  <I18nProvider>
    <ToastProvider>
      <AppShell />
    </ToastProvider>
  </I18nProvider>
)

export default App
