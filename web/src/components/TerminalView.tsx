import React, { useCallback, useEffect, useRef, useState } from 'react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { WebLinksAddon } from '@xterm/addon-web-links'
import '@xterm/xterm/css/xterm.css'
import { RefreshCw, Trash2, Wifi, WifiOff, Loader2, Copy, ClipboardPaste, SquareTerminal, Zap, OctagonX, CopyPlus } from 'lucide-react'
import type { Connection } from '../types/api'
import { buildTerminalWebSocketUrl } from '../api/client'
import { copyToClipboard } from '../utils/format'
import { ContextMenu, type ContextMenuItem } from './ContextMenu'
import { useI18n } from '../i18n'
import { useToast } from './Toast'

interface TerminalViewProps {
  connection: Connection
  active?: boolean
  initialCwd?: string
  registerCwdGetter?: (getter: (() => string | undefined) | null) => void
  onDuplicate?: () => void
}

type ConnStatus = 'connecting' | 'connected' | 'disconnected' | 'error'

const QUICK_SNIPPET_DEFS = [
  { labelKey: 'workbench.termSnippetUptime', cmd: 'uptime\n' },
  { labelKey: 'workbench.termSnippetDisk', cmd: 'df -h\n' },
  { labelKey: 'workbench.termSnippetMemory', cmd: 'free -h\n' },
  { labelKey: 'workbench.termSnippetPorts', cmd: 'ss -tulpn\n' },
  { labelKey: 'workbench.termSnippetTopCpu', cmd: 'ps aux --sort=-%cpu | head -n 16\n' },
  { labelKey: 'workbench.termSnippetLs', cmd: 'ls -lah\n' },
] as const

const textEncoder = new TextEncoder()

type NativeFocusHandler = { postMessage: (v: string) => void }
type NativeTerminalWindow = Window & {
  webkit?: { messageHandlers?: { terminalFocus?: NativeFocusHandler } }
  __tunnoGetTerminalSelection?: () => string
  __tunnoSelectAllTerminal?: () => void
}
function getNativeFocusHandler(): NativeFocusHandler | undefined {
  try {
    return (window as unknown as NativeTerminalWindow).webkit?.messageHandlers?.terminalFocus
  } catch {
    return undefined
  }
}

const TERM_OPTIONS = {
  cursorBlink: true,
  fontSize: 13,
  lineHeight: 1.25,
  fontFamily: "'JetBrains Mono', 'Fira Code', Menlo, Monaco, Consolas, monospace",
  scrollback: 8000,
  theme: {
    background: '#141416', foreground: '#e4e4e7', cursor: '#38bdf8',
    selectionBackground: 'rgba(99, 102, 241, 0.35)', black: '#27272a', red: '#f87171',
    green: '#4ade80', yellow: '#facc15', blue: '#60a5fa', magenta: '#c084fc', cyan: '#22d3ee', white: '#f4f4f5',
  },
}

const BTN_CLS = 'inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[#96969f] hover:text-white hover:bg-[#2a2a30] disabled:opacity-40 transition-colors'

function parseOsc7Path(data: string): string | undefined {
  const m = data.match(/^file:\/\/[^/]*(\/.*)$/)
  if (!m) return undefined
  try { return decodeURIComponent(m[1]) } catch { return m[1] }
}

function parseTitlePath(title: string): string | undefined {
  const s = title.trim()
  const m = s.match(/:\s*((?:~|\/)[^\s]*)$/)
  if (m) return m[1]
  return /^(?:~\/|\/)\S*$/.test(s) ? s : undefined
}

function parsePromptCwd(term: Terminal | null): string | undefined {
  if (!term) return undefined
  const buf = term.buffer.active
  const start = buf.baseY + buf.cursorY
  for (let i = start; i >= Math.max(0, start - 6); i--) {
    const line = buf.getLine(i)?.translateToString(true).trim()
    if (!line) continue
    const m =
      line.match(/(?:^|\s)[^\s@:]+@[^\s:]+:((?:~|\/)[^\s#$%>]*)\s*[#$%>]/) ||
      line.match(/\[[^\s@\]]+@[^\s\]]+\s+((?:~|\/)[^\s\]]*)\]\s*[#$%>]/) ||
      line.match(/(?:^|\s)((?:~\/|\/)[^\s#$%>]+)\s*[#$%>]\s*$/)
    if (m?.[1]) return m[1]
  }
  return undefined
}

function buildCdCommand(dir?: string): string | null {
  const p = dir?.trim()
  if (!p || p === '~') return null
  const esc = (s: string) => `'${s.replace(/'/g, `'\\''`)}'`
  return p.startsWith('~/') ? `cd ~/${esc(p.slice(2))}\n` : `cd ${esc(p)}\n`
}

export const TerminalView: React.FC<TerminalViewProps> = ({ connection, active = true, initialCwd, registerCwdGetter, onDuplicate }) => {
  const toast = useToast()
  const { t } = useI18n()
  const containerRef = useRef<HTMLDivElement | null>(null)
  const termRef = useRef<Terminal | null>(null)
  const fitRef = useRef<FitAddon | null>(null)
  const wsRef = useRef<WebSocket | null>(null)
  const lastSizeRef = useRef({ cols: 0, rows: 0 })
  const resizeTimerRef = useRef<number | null>(null)
  const termIdRef = useRef('')
  const osc7CwdRef = useRef<string | undefined>(undefined)
  const titleCwdRef = useRef<string | undefined>(undefined)
  const pendingInitCwdRef = useRef<string | undefined>(initialCwd)
  const activeRef = useRef(active)
  activeRef.current = active

  const [status, setStatus] = useState<ConnStatus>('connecting')
  const [statusNote, setStatusNote] = useState('')
  const [sessionNonce, setSessionNonce] = useState(0)
  const [snippetsOpen, setSnippetsOpen] = useState(false)
  const [ctxMenu, setCtxMenu] = useState<{ x: number; y: number } | null>(null)

  const sendInput = useCallback((data: string) => {
    const ws = wsRef.current
    if (ws?.readyState === WebSocket.OPEN) {
      ws.send(textEncoder.encode(data))
      termRef.current?.focus()
    }
  }, [])

  const sendResize = useCallback((force = false) => {
    const container = containerRef.current, fit = fitRef.current, term = termRef.current, ws = wsRef.current
    if (!container || !fit || !term || container.clientWidth === 0 || container.clientHeight === 0) return
    try {
      fit.fit()
      const { cols, rows } = term
      if (ws?.readyState === WebSocket.OPEN && (force || cols !== lastSizeRef.current.cols || rows !== lastSizeRef.current.rows)) {
        lastSizeRef.current = { cols, rows }
        ws.send(JSON.stringify({ type: 'resize', cols, rows }))
      }
    } catch { /* ignore fit errors */ }
  }, [])

  const applyNativeFocus = useCallback((tid: string) => {
    const handler = getNativeFocusHandler()
    try { handler?.postMessage(tid) } catch { /* Not inside macOS WKWebView */ }
    if (!handler) return
    const focused = Boolean(tid)
    if (termRef.current) termRef.current.options.cursorInactiveStyle = focused ? 'block' : 'outline'
    containerRef.current?.classList.toggle('native-term-focused', focused)
  }, [])

  const registerCwdGetterRef = useRef(registerCwdGetter)
  registerCwdGetterRef.current = registerCwdGetter

  useEffect(() => {
    registerCwdGetterRef.current?.(() => osc7CwdRef.current || parsePromptCwd(termRef.current) || titleCwdRef.current)
    return () => registerCwdGetterRef.current?.(null)
  }, [])

  useEffect(() => {
    const win = window as unknown as NativeTerminalWindow
    const getSelection = () => termRef.current?.getSelection() || ''
    const selectAll = () => { termRef.current?.selectAll() }
    if (!active) {
      applyNativeFocus('')
      if (win.__tunnoGetTerminalSelection === getSelection) delete win.__tunnoGetTerminalSelection
      if (win.__tunnoSelectAllTerminal === selectAll) delete win.__tunnoSelectAllTerminal
      return
    }
    win.__tunnoGetTerminalSelection = getSelection
    win.__tunnoSelectAllTerminal = selectAll
    const id = window.requestAnimationFrame(() => {
      sendResize(false)
      termRef.current?.focus()
      if (termIdRef.current && wsRef.current?.readyState === WebSocket.OPEN) applyNativeFocus(termIdRef.current)
    })
    return () => {
      window.cancelAnimationFrame(id)
      if (win.__tunnoGetTerminalSelection === getSelection) delete win.__tunnoGetTerminalSelection
      if (win.__tunnoSelectAllTerminal === selectAll) delete win.__tunnoSelectAllTerminal
    }
  }, [active, sendResize, applyNativeFocus])

  useEffect(() => {
    const container = containerRef.current
    if (!container) return

    const term = new Terminal(TERM_OPTIONS)
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.loadAddon(new WebLinksAddon())
    term.open(container)

    if (term.textarea) {
      for (const [k, v] of [['autocomplete', 'off'], ['autocorrect', 'off'], ['autocapitalize', 'off'], ['spellcheck', 'false']]) {
        term.textarea.setAttribute(k, v)
      }
    }

    termRef.current = term
    fitRef.current = fit
    lastSizeRef.current = { cols: 0, rows: 0 }
    osc7CwdRef.current = undefined
    titleCwdRef.current = undefined
    const osc7Disposable = term.parser.registerOscHandler(7, (data) => {
      const parsed = parseOsc7Path(data)
      if (parsed) osc7CwdRef.current = parsed
      return true
    })
    const titleDisposable = term.onTitleChange((title) => {
      const parsed = parseTitlePath(title)
      if (parsed) titleCwdRef.current = parsed
    })
    try { if (container.clientWidth > 0 && container.clientHeight > 0) fit.fit() } catch { /* ignore */ }

    const initCols = term.cols || 120, initRows = term.rows || 30
    lastSizeRef.current = { cols: initCols, rows: initRows }
    setStatus('connecting')
    setStatusNote('')
    term.writeln(`\x1b[90m[Tunno] Connecting to ${connection.alias} (${connection.username}@${connection.host}:${connection.port})...\x1b[0m`)

    const termId = `${connection.id}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
    termIdRef.current = termId

    const focusIfOpen = () => {
      if (activeRef.current && wsRef.current?.readyState === WebSocket.OPEN) applyNativeFocus(termId)
    }
    const onDocFocusIn = (ev: FocusEvent) => {
      if (ev.target && ev.target !== term.textarea) applyNativeFocus('')
    }
    const textarea = term.textarea
    textarea?.addEventListener('focus', focusIfOpen)
    document.addEventListener('focusin', onDocFocusIn, true)
    container.addEventListener('mouseup', focusIfOpen)

    const ws = new WebSocket(buildTerminalWebSocketUrl(connection.id, initCols, initRows, termId))
    ws.binaryType = 'arraybuffer'
    wsRef.current = ws

    let initCdTimer: number | null = null
    const flushInitCd = () => {
      if (initCdTimer !== null) { window.clearTimeout(initCdTimer); initCdTimer = null }
      const cmd = buildCdCommand(pendingInitCwdRef.current)
      pendingInitCwdRef.current = undefined
      if (cmd && ws.readyState === WebSocket.OPEN) ws.send(textEncoder.encode(cmd))
    }
    const scheduleInitCd = (delayMs: number) => {
      if (!pendingInitCwdRef.current || initCdTimer !== null) return
      initCdTimer = window.setTimeout(flushInitCd, delayMs)
    }

    ws.onopen = () => {
      setStatus('connected')
      setStatusNote('')
      term.focus()
      if (activeRef.current) applyNativeFocus(termId)
      sendResize(false)
      if (pendingInitCwdRef.current) initCdTimer = window.setTimeout(flushInitCd, 900)
    }

    ws.onmessage = (event) => {
      if (event.data instanceof ArrayBuffer) {
        term.write(new Uint8Array(event.data))
        if (pendingInitCwdRef.current) {
          if (initCdTimer !== null) { window.clearTimeout(initCdTimer); initCdTimer = null }
          scheduleInitCd(160)
        }
        return
      }
      if (typeof event.data !== 'string') return
      try {
        const frame = JSON.parse(event.data) as { type?: string; data?: string; message?: string; code?: number }
        if (frame.type === 'output' && typeof frame.data === 'string') {
          term.write(frame.data)
          if (pendingInitCwdRef.current) {
            if (initCdTimer !== null) { window.clearTimeout(initCdTimer); initCdTimer = null }
            scheduleInitCd(160)
          }
        } else if (frame.type === 'error') {
          const msg = frame.message || 'Terminal error'
          setStatus('error'); setStatusNote(msg)
          term.writeln(`\r\n\x1b[31m[Error] ${msg}\x1b[0m`)
        } else if (frame.type === 'exit') {
          setStatus('disconnected'); setStatusNote(`Exited (${frame.code ?? 0})`)
          term.writeln(`\r\n\x1b[33m[Session exited with code ${frame.code ?? 0}]\x1b[0m`)
        }
      } catch { term.write(event.data) }
    }

    ws.onerror = () => { setStatus('error'); setStatusNote('WebSocket connection failed') }
    ws.onclose = () => { applyNativeFocus(''); setStatus((prev) => (prev === 'error' ? 'error' : 'disconnected')) }

    // Shortcuts (Cmd+C/V on macOS, Ctrl+Shift+C/V on Win/Linux) + fast-path printable ASCII
    term.attachCustomKeyEventHandler((e: KeyboardEvent) => {
      if (e.type !== 'keydown') return true
      const key = e.key.toLowerCase()
      const isCopyShortcut = (e.metaKey && !e.ctrlKey && !e.altKey && key === 'c') || (e.ctrlKey && e.shiftKey && !e.metaKey && !e.altKey && key === 'c')
      if (isCopyShortcut && term.hasSelection()) {
        e.preventDefault(); e.stopPropagation()
        void copyToClipboard(term.getSelection())
        return false
      }
      if (e.metaKey && !e.ctrlKey && !e.altKey && key === 'a') {
        e.preventDefault(); e.stopPropagation(); term.selectAll()
        return false
      }
      if (e.metaKey && !e.ctrlKey && !e.altKey && key === 'v') return false
      if (e.ctrlKey && e.shiftKey && !e.metaKey && !e.altKey && key === 'v') {
        e.preventDefault(); e.stopPropagation()
        if (ws.readyState === WebSocket.OPEN) {
          navigator.clipboard?.readText().then((text) => {
            if (text && ws.readyState === WebSocket.OPEN) ws.send(textEncoder.encode(text.replace(/\r?\n/g, '\r')))
          }).catch(() => { /* ignore clipboard permission error */ })
        }
        return false
      }
      if (!e.isComposing && e.keyCode !== 229 && !e.ctrlKey && !e.metaKey && !e.altKey && e.key.length === 1 && ws.readyState === WebSocket.OPEN) {
        const code = e.key.charCodeAt(0)
        if (code >= 0x20 && code <= 0x7e) {
          e.preventDefault(); e.stopPropagation(); term.scrollToBottom()
          ws.send(textEncoder.encode(e.key))
          return false
        }
      }
      return true
    })

    const inputDisposable = term.onData((data) => {
      if (ws.readyState === WebSocket.OPEN) ws.send(textEncoder.encode(data))
    })

    const ro = new ResizeObserver(() => {
      if (resizeTimerRef.current !== null) window.clearTimeout(resizeTimerRef.current)
      resizeTimerRef.current = window.setTimeout(() => { resizeTimerRef.current = null; sendResize(false) }, 80)
    })
    ro.observe(container)

    return () => {
      if (initCdTimer !== null) { window.clearTimeout(initCdTimer); initCdTimer = null }
      if (resizeTimerRef.current !== null) { window.clearTimeout(resizeTimerRef.current); resizeTimerRef.current = null }
      ro.disconnect()
      inputDisposable.dispose()
      osc7Disposable.dispose()
      titleDisposable.dispose()
      textarea?.removeEventListener('focus', focusIfOpen)
      document.removeEventListener('focusin', onDocFocusIn, true)
      container.removeEventListener('mouseup', focusIfOpen)
      applyNativeFocus('')
      termIdRef.current = ''
      if (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING) ws.close()
      wsRef.current = null
      term.dispose()
      termRef.current = null
      fitRef.current = null
    }
  }, [connection.id, connection.alias, connection.host, connection.port, connection.username, sessionNonce, sendResize, applyNativeFocus])

  const handleReconnect = () => setSessionNonce((n) => n + 1)
  const handleClear = () => termRef.current?.clear()

  const handleCopySelection = async () => {
    const sel = termRef.current?.getSelection()
    if (!sel) { toast.info(t('workbench.termNoSelection')); return }
    await copyToClipboard(sel)
    toast.success(t('workbench.termCopiedSelection'))
  }

  const handlePaste = async () => {
    try {
      const text = await navigator.clipboard.readText()
      if (text) sendInput(text)
    } catch { toast.error(t('workbench.termClipboardError')) }
  }

  const isConnected = status === 'connected'

  const buildMenuItems = (): ContextMenuItem[] => [
    { label: t('workbench.termCtxCopy'), icon: <Copy className="w-3.5 h-3.5" />, disabled: !termRef.current?.getSelection(), onClick: handleCopySelection },
    { label: t('workbench.termCtxPaste'), icon: <ClipboardPaste className="w-3.5 h-3.5" />, disabled: !isConnected, onClick: handlePaste },
    { label: t('workbench.termCtxCtrlC'), icon: <OctagonX className="w-3.5 h-3.5" />, disabled: !isConnected, onClick: () => sendInput('\x03') },
    { divider: true },
    ...QUICK_SNIPPET_DEFS.slice(0, 4).map((s) => ({
      label: t(s.labelKey), icon: <SquareTerminal className="w-3.5 h-3.5" />, disabled: !isConnected, onClick: () => sendInput(s.cmd),
    })),
    { divider: true },
    ...(onDuplicate ? [{ label: t('workbench.termCtxDuplicate'), icon: <CopyPlus className="w-3.5 h-3.5" />, onClick: onDuplicate }] : []),
    { label: t('workbench.termCtxClear'), icon: <Trash2 className="w-3.5 h-3.5" />, onClick: handleClear },
    { label: t('workbench.termCtxReconnect'), icon: <RefreshCw className="w-3.5 h-3.5" />, onClick: handleReconnect },
  ]

  return (
    <div className="flex flex-col h-full bg-[#141416] overflow-hidden">
      <div className="flex items-center justify-between px-2.5 py-1 bg-[#1c1c20] border-b border-[#2c2c32] text-[11px] shrink-0 gap-2">
        <div className="flex items-center gap-2 min-w-0">
          {status === 'connecting' && <span className="inline-flex items-center gap-1 text-amber-400"><Loader2 className="w-3 h-3 animate-spin" />{t('workbench.termConnecting')}</span>}
          {isConnected && <span className="inline-flex items-center gap-1 text-emerald-400"><Wifi className="w-3 h-3" />{t('workbench.termConnected')}</span>}
          {(status === 'disconnected' || status === 'error') && <span className="inline-flex items-center gap-1 text-rose-400"><WifiOff className="w-3 h-3" />{statusNote || t('workbench.termDisconnected')}</span>}
          <span className="text-[#8e8e97] font-mono truncate hidden sm:inline">{connection.username}@{connection.host}:{connection.port}</span>
        </div>

        <div className="flex items-center gap-1 shrink-0 relative">
          <div className="relative">
            <button onClick={() => setSnippetsOpen((v) => !v)} disabled={!isConnected} title={t('workbench.termQuickSnippetsTitle')} className={BTN_CLS}>
              <Zap className="w-3 h-3 text-amber-400" />
              <span className="hidden md:inline">{t('workbench.termQuickSnippets')}</span>
            </button>
            {snippetsOpen && (
              <>
                <div className="fixed inset-0 z-40" onClick={() => setSnippetsOpen(false)} />
                <div className="absolute right-0 top-full mt-1 z-50 w-48 rounded-lg border border-[#34343b] bg-[#24242a] shadow-xl py-1 text-xs">
                  {QUICK_SNIPPET_DEFS.map((s) => (
                    <button key={s.labelKey} onClick={() => { sendInput(s.cmd); setSnippetsOpen(false) }} className="w-full text-left px-2.5 py-1.5 text-[#e4e4e7] hover:bg-[#32323a] truncate">
                      {t(s.labelKey)}
                    </button>
                  ))}
                </div>
              </>
            )}
          </div>
          <button onClick={handlePaste} disabled={!isConnected} title={t('workbench.termPasteTitle')} className={BTN_CLS}><ClipboardPaste className="w-3 h-3" /></button>
          <button onClick={() => sendInput('\x03')} disabled={!isConnected} title={t('workbench.termCtrlCTitle')} className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[#96969f] hover:text-amber-400 hover:bg-[#2a2a30] disabled:opacity-40 transition-colors font-mono">^C</button>
          <button onClick={handleClear} title={t('workbench.termClearTitle')} className={BTN_CLS}><Trash2 className="w-3 h-3" /></button>
          {onDuplicate && (
            <button onClick={onDuplicate} title={t('workbench.termDuplicateTitle')} className={BTN_CLS}>
              <CopyPlus className="w-3 h-3" />
              <span className="hidden md:inline">{t('workbench.termDuplicate')}</span>
            </button>
          )}
          <button onClick={handleReconnect} title={t('workbench.termReconnectTitle')} className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[#c8c8cf] hover:text-white bg-[#28282e] hover:bg-[#34343c] transition-colors">
            <RefreshCw className="w-3 h-3" /><span>{t('workbench.termReconnect')}</span>
          </button>
        </div>
      </div>

      <div ref={containerRef} onContextMenu={(e) => { e.preventDefault(); setCtxMenu({ x: e.clientX, y: e.clientY }) }} className="flex-1 min-h-0 w-full" />

      {ctxMenu && <ContextMenu x={ctxMenu.x} y={ctxMenu.y} items={buildMenuItems()} onClose={() => setCtxMenu(null)} />}
    </div>
  )
}
