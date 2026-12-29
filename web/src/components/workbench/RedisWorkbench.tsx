import React, { useCallback, useEffect, useMemo, useState } from 'react'
import {
  Copy, Loader2, Trash2, Send, KeyRound, TerminalSquare, RefreshCw, Plus, Search,
  ChevronRight, ChevronDown, Folder, FolderOpen, Save, Clock, Lock, Sparkles, Check, X, Pencil,
} from 'lucide-react'
import { api, ApiError } from '../../api/client'
import type { Connection, RedisResult } from '../../types/api'
import { copyToClipboard, formatDuration } from '../../utils/format'
import { useI18n } from '../../i18n'
import { useToast } from '../Toast'
import { SplitResizer } from '../SplitResizer'
import { readNumPref } from './sqlUtils'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '../ui/dialog'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select'
import { Button } from '../ui/button'

/* ==================== Helpers ==================== */

function parseRedisCommandLine(input: string): string[] {
  const args: string[] = []
  let current = '', quote: '"' | "'" | null = null, escaped = false
  for (let i = 0; i < input.length; i++) {
    const ch = input[i]
    if (escaped) { current += ch; escaped = false; continue }
    if (ch === '\\' && quote !== "'") { escaped = true; continue }
    if (quote) { if (ch === quote) quote = null; else current += ch; continue }
    if (ch === '"' || ch === "'") { quote = ch; continue }
    if (/\s/.test(ch)) { if (current.length) { args.push(current); current = '' } continue }
    current += ch
  }
  if (current.length) args.push(current)
  return args
}

const toStr = (v: unknown) => (v === null || v === undefined ? '' : String(v))

function parseScanResult(val: unknown): { cursor: string; keys: string[] } {
  if (Array.isArray(val) && val.length >= 2) {
    return { cursor: String(val[0] ?? '0'), keys: Array.isArray(val[1]) ? val[1].map(String) : [] }
  }
  return { cursor: '0', keys: [] }
}

function parseHashResult(val: unknown): Array<{ field: string; value: string }> {
  if (Array.isArray(val)) {
    const out: Array<{ field: string; value: string }> = []
    for (let i = 0; i < val.length; i += 2) out.push({ field: toStr(val[i]), value: toStr(val[i + 1]) })
    return out
  }
  return val && typeof val === 'object'
    ? Object.entries(val as Record<string, unknown>).map(([field, v]) => ({ field, value: toStr(v) }))
    : []
}

const parseStringArray = (val: unknown) => (Array.isArray(val) ? val.map(toStr) : [])

function parseZSetResult(val: unknown): Array<{ member: string; score: string }> {
  if (!Array.isArray(val)) return []
  if (val.length > 0 && Array.isArray(val[0])) {
    return val.map((p) => ({ member: String((p as unknown[])[0] ?? ''), score: String((p as unknown[])[1] ?? '0') }))
  }
  const out: Array<{ member: string; score: string }> = []
  for (let i = 0; i < val.length; i += 2) out.push({ member: String(val[i] ?? ''), score: String(val[i + 1] ?? '0') })
  return out
}

interface NamespaceNode { id: string; label: string; fullKey?: string; children: NamespaceNode[]; keyCount: number }

function buildNamespaceTree(keys: string[]): NamespaceNode[] {
  interface MutableNode { id: string; label: string; folders: Map<string, MutableNode>; leaves: NamespaceNode[]; keyCount: number }
  const root: MutableNode = { id: '', label: '', folders: new Map(), leaves: [], keyCount: 0 }
  for (const key of [...keys].sort((a, b) => a.localeCompare(b))) {
    const parts = key.split(':')
    if (parts.length === 1) {
      root.leaves.push({ id: `key:${key}`, label: key, fullKey: key, children: [], keyCount: 1 })
      root.keyCount++
      continue
    }
    let curr = root
    for (let i = 0; i < parts.length - 1; i++) {
      const seg = parts[i]
      let next = curr.folders.get(seg)
      if (!next) {
        next = { id: curr.id ? `${curr.id}:${seg}` : seg, label: seg, folders: new Map(), leaves: [], keyCount: 0 }
        curr.folders.set(seg, next)
      }
      next.keyCount++
      curr = next
    }
    curr.leaves.push({ id: `key:${key}`, label: parts[parts.length - 1] || key, fullKey: key, children: [], keyCount: 1 })
    root.keyCount++
  }
  const finalize = (node: MutableNode): NamespaceNode[] => [
    ...Array.from(node.folders.values()).sort((a, b) => a.label.localeCompare(b.label)).map((f) => ({
      id: `dir:${f.id}`, label: f.label, children: finalize(f), keyCount: f.keyCount,
    })),
    ...node.leaves,
  ]
  return finalize(root)
}

const REDIS_TYPE_BADGE: Record<string, string> = {
  string: 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-300 border-emerald-500/30',
  hash: 'bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 border-indigo-500/30',
  list: 'bg-amber-500/15 text-amber-600 dark:text-amber-300 border-amber-500/30',
  set: 'bg-sky-500/15 text-sky-600 dark:text-sky-300 border-sky-500/30',
  zset: 'bg-violet-500/15 text-violet-600 dark:text-violet-300 border-violet-500/30',
}

const QUICK_COMMANDS = ['PING', 'DBSIZE', 'INFO server', 'SCAN 0 COUNT 50', 'CLIENT LIST', 'SLOWLOG GET 10']
const KEY_TYPES = ['string', 'hash', 'list', 'set', 'zset'] as const
const ADD_INPUT_CLS = 'h-7 rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#ffffff] dark:bg-[#19191d] px-2 text-xs font-mono'
const DIALOG_INPUT_CLS = 'w-full h-8 rounded-md border border-input bg-background px-2.5 font-mono text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring'

interface RedisHistoryItem { id: number; command: string; result?: RedisResult; error?: string; blocked?: boolean; timestamp: string }
type RedisKeyType = 'string' | 'hash' | 'list' | 'set' | 'zset' | 'other'
interface LoadedKeyState {
  key: string; type: RedisKeyType; rawType: string; ttl: number; stringVal: string
  hashEntries: Array<{ field: string; value: string }>; listItems: string[]
  setMembers: string[]; zsetEntries: Array<{ member: string; score: string }>; rawFormatted?: string
}

/* ==================== Component ==================== */

export const RedisWorkbench: React.FC<{ connection: Connection }> = ({ connection }) => {
  const toast = useToast()
  const { locale, t } = useI18n()
  const isReadOnly = connection.access_mode === 'read-only'

  const [mode, setMode] = useState<'keys' | 'cli'>('keys')
  const [input, setInput] = useState('')
  const [running, setRunning] = useState(false)
  const [history, setHistory] = useState<RedisHistoryItem[]>([])
  const [cmdHistory, setCmdHistory] = useState<string[]>([])
  const [histCursor, setHistCursor] = useState(-1)

  const [treeWidth, setTreeWidth] = useState(() => readNumPref('tunno_redis_tree_w', 260, 180, 480))
  const [pattern, setPattern] = useState('*')
  const [keys, setKeys] = useState<string[]>([])
  const [scanCursor, setScanCursor] = useState('0')
  const [scanning, setScanning] = useState(false)
  const [expandedDirs, setExpandedDirs] = useState<Record<string, boolean>>({})

  const [selectedKey, setSelectedKey] = useState<string | null>(null)
  const [loadingKey, setLoadingKey] = useState(false)
  const [keyState, setKeyState] = useState<LoadedKeyState | null>(null)
  const [ttlDraft, setTtlDraft] = useState('-1')
  const [saving, setSaving] = useState(false)

  const [stringDraft, setStringDraft] = useState('')
  const [jsonPretty, setJsonPretty] = useState(false)

  // Unified inline edit state across hash / list / zset
  const [editItem, setEditItem] = useState<{ id: string | number; draft: string } | null>(null)
  const [newHashField, setNewHashField] = useState('')
  const [newHashVal, setNewHashVal] = useState('')
  const [newListVal, setNewListVal] = useState('')
  const [newSetMember, setNewSetMember] = useState('')
  const [newZMember, setNewZMember] = useState('')
  const [newZScore, setNewZScore] = useState('0')

  const [newKeyOpen, setNewKeyOpen] = useState(false)
  const [newKeyName, setNewKeyName] = useState('')
  const [newKeyType, setNewKeyType] = useState<(typeof KEY_TYPES)[number]>('string')
  const [newKeyField, setNewKeyField] = useState('')
  const [newKeyScore, setNewKeyScore] = useState('0')
  const [newKeyValue, setNewKeyValue] = useState('')
  const [creatingKey, setCreatingKey] = useState(false)

  const formatApiError = useCallback((err: unknown) =>
    err instanceof ApiError ? (err.reason ? `${err.message} (${err.reason})` : err.message) : t('workbench.redisExecFailed'), [t])

  const scanKeys = useCallback(async (cursor: string, append: boolean, matchPattern?: string) => {
    const pat = (matchPattern ?? pattern).trim() || '*'
    setScanning(true)
    try {
      const parsed = parseScanResult((await api.execRedis(connection.id, ['SCAN', cursor, 'MATCH', pat, 'COUNT', '200'])).value)
      setScanCursor(parsed.cursor)
      setKeys((prev) => (append ? Array.from(new Set([...prev, ...parsed.keys])) : parsed.keys))
    } catch (err) {
      if (!(err instanceof ApiError && err.status === 423)) toast.error(formatApiError(err))
    } finally { setScanning(false) }
  }, [connection.id, pattern, toast, formatApiError])

  const loadKeyDetail = useCallback(async (key: string) => {
    setSelectedKey(key); setLoadingKey(true); setEditItem(null); setJsonPretty(false)
    try {
      const [typeRes, ttlRes] = await Promise.all([api.execRedis(connection.id, ['TYPE', key]), api.execRedis(connection.id, ['TTL', key])])
      const rawType = String(typeRes.value ?? 'none').toLowerCase()
      const ttl = Number(ttlRes.value ?? -1)
      const type: RedisKeyType = (KEY_TYPES as readonly string[]).includes(rawType) ? (rawType as RedisKeyType) : 'other'
      const next: LoadedKeyState = { key, type, rawType, ttl: Number.isFinite(ttl) ? ttl : -1, stringVal: '', hashEntries: [], listItems: [], setMembers: [], zsetEntries: [] }

      if (type === 'string') {
        next.stringVal = toStr((await api.execRedis(connection.id, ['GET', key])).value)
        setStringDraft(next.stringVal)
      } else if (type === 'hash') {
        next.hashEntries = parseHashResult((await api.execRedis(connection.id, ['HGETALL', key])).value)
      } else if (type === 'list') {
        next.listItems = parseStringArray((await api.execRedis(connection.id, ['LRANGE', key, '0', '199'])).value)
      } else if (type === 'set') {
        next.setMembers = parseStringArray((await api.execRedis(connection.id, ['SMEMBERS', key])).value)
      } else if (type === 'zset') {
        next.zsetEntries = parseZSetResult((await api.execRedis(connection.id, ['ZRANGE', key, '0', '199', 'WITHSCORES'])).value)
      } else {
        next.rawFormatted = typeRes.formatted
      }
      setKeyState(next); setTtlDraft(String(next.ttl))
    } catch (err) { toast.error(formatApiError(err)) }
    finally { setLoadingKey(false) }
  }, [connection.id, toast, formatApiError])

  useEffect(() => {
    setHistory([]); setInput(''); setKeys([]); setScanCursor('0')
    setSelectedKey(null); setKeyState(null); setPattern('*'); setExpandedDirs({})
    void scanKeys('0', false, '*')
  }, [connection.id]) // eslint-disable-line react-hooks/exhaustive-deps

  const treeNodes = useMemo(() => buildNamespaceTree(keys), [keys])

  /* ---------- Mutations ---------- */

  const runMutation = async (fn: () => Promise<void>, reload = true) => {
    if (isReadOnly || !keyState) return
    setSaving(true)
    try {
      await fn()
      if (reload) await loadKeyDetail(keyState.key)
    } catch (err) { toast.error(formatApiError(err)) }
    finally { setSaving(false) }
  }

  const handleSaveTTL = () => {
    if (!keyState || saving) return
    const n = Number(ttlDraft.trim())
    if (!Number.isInteger(n) || n < -1 || n === 0) { toast.error('TTL must be -1 or a positive integer'); return }
    void runMutation(async () => {
      await api.execRedis(connection.id, n === -1 ? ['PERSIST', keyState.key] : ['EXPIRE', keyState.key, String(n)])
      setKeyState((prev) => (prev ? { ...prev, ttl: n } : null))
      toast.success('TTL updated')
    }, false)
  }

  const handleDeleteKey = () => {
    if (!keyState || saving) return
    const removed = keyState.key
    void runMutation(async () => {
      await api.execRedis(connection.id, ['DEL', removed])
      setKeys((prev) => prev.filter((k) => k !== removed))
      setSelectedKey(null); setKeyState(null)
      toast.success(`Deleted ${removed}`)
    }, false)
  }

  const handleSaveString = () => {
    if (!keyState || saving) return
    void runMutation(async () => {
      await api.execRedis(connection.id, ['SET', keyState.key, stringDraft])
      setKeyState((prev) => (prev ? { ...prev, stringVal: stringDraft } : null))
      toast.success(t('redisBrowser.saveValue'))
    }, false)
  }

  const handleToggleJsonPretty = () => {
    try {
      const parsed = JSON.parse(stringDraft)
      setStringDraft(jsonPretty ? JSON.stringify(parsed) : JSON.stringify(parsed, null, 2))
      setJsonPretty(!jsonPretty)
    } catch {
      if (!jsonPretty) toast.error('Not valid JSON')
      else setJsonPretty(false)
    }
  }

  const handleHashSet = (field: string, value: string) => {
    if (!field.trim()) return
    void runMutation(async () => {
      await api.execRedis(connection.id, ['HSET', keyState!.key, field, value])
      setEditItem(null); setNewHashField(''); setNewHashVal('')
    })
  }

  const handleListRemove = (idx: number) => void runMutation(async () => {
    const sentinel = `__TUNNO_DEL_${Date.now()}__`
    await api.execRedis(connection.id, ['LSET', keyState!.key, String(idx), sentinel])
    await api.execRedis(connection.id, ['LREM', keyState!.key, '1', sentinel])
  })

  const handleZSetAdd = (member: string, score: string) => {
    if (!member.trim()) return
    const numScore = Number(score)
    if (!Number.isFinite(numScore)) { toast.error('Score must be a valid number'); return }
    void runMutation(async () => {
      await api.execRedis(connection.id, ['ZADD', keyState!.key, String(numScore), member])
      setEditItem(null); setNewZMember(''); setNewZScore('0')
    })
  }

  const handleCreateNewKey = async () => {
    if (isReadOnly || !newKeyName.trim() || creatingKey) return
    const k = newKeyName.trim()
    setCreatingKey(true)
    try {
      if (newKeyType === 'hash' && !newKeyField.trim()) { toast.error('Field name is required'); return }
      if (newKeyType === 'zset' && !Number.isFinite(Number(newKeyScore))) { toast.error('Score must be a valid number'); return }
      const cmd = newKeyType === 'string' ? ['SET', k, newKeyValue]
        : newKeyType === 'hash' ? ['HSET', k, newKeyField.trim(), newKeyValue]
        : newKeyType === 'list' ? ['RPUSH', k, newKeyValue]
        : newKeyType === 'set' ? ['SADD', k, newKeyValue]
        : ['ZADD', k, String(Number(newKeyScore)), newKeyValue]
      await api.execRedis(connection.id, cmd)
      setNewKeyOpen(false); setNewKeyName(''); setNewKeyField(''); setNewKeyScore('0'); setNewKeyValue('')
      setKeys((prev) => (prev.includes(k) ? prev : [k, ...prev]))
      await loadKeyDetail(k)
    } catch (err) { toast.error(formatApiError(err)) }
    finally { setCreatingKey(false) }
  }

  const executeCli = async (e?: React.FormEvent) => {
    e?.preventDefault()
    const trimmed = input.trim()
    if (!trimmed || running) return
    const args = parseRedisCommandLine(trimmed)
    if (!args.length) return
    setRunning(true); setCmdHistory((prev) => [trimmed, ...prev.slice(0, 49)]); setHistCursor(-1); setInput('')
    const id = Date.now(), timestamp = new Date().toLocaleTimeString(locale, { hour12: false })
    try {
      const result = await api.execRedis(connection.id, args)
      setHistory((prev) => [{ id, command: trimmed, result, timestamp }, ...prev])
    } catch (err) {
      const blocked = err instanceof ApiError && (err.status === 403 || err.code === 'GUARD_BLOCKED')
      setHistory((prev) => [{ id, command: trimmed, error: formatApiError(err), blocked, timestamp }, ...prev])
    } finally { setRunning(false) }
  }

  /* ---------- Shared Sub-Renderers ---------- */

  const renderTreeNodes = (nodes: NamespaceNode[], depth = 0): React.ReactNode =>
    nodes.map((node) => {
      if (node.fullKey) {
        const isSel = selectedKey === node.fullKey
        return (
          <button
            key={node.id} type="button" onClick={() => void loadKeyDetail(node.fullKey!)}
            style={{ paddingLeft: `${depth * 12 + 8}px` }} title={node.fullKey}
            className={`w-full flex items-center gap-1.5 pr-2 py-1 rounded text-left text-xs font-mono transition-colors ${isSel ? 'bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 font-medium' : 'text-[#3f3e3b] dark:text-[#c8c8cf] hover:bg-slate-200/60 dark:hover:bg-[#2a2a30]/70'}`}
          >
            <KeyRound className="w-3 h-3 shrink-0 opacity-65 text-rose-500" />
            <span className="truncate flex-1">{node.label}</span>
          </button>
        )
      }
      const open = Boolean(expandedDirs[node.id])
      return (
        <div key={node.id}>
          <button
            type="button" onClick={() => setExpandedDirs((prev) => ({ ...prev, [node.id]: !open }))}
            style={{ paddingLeft: `${depth * 12 + 6}px` }}
            className="w-full flex items-center gap-1.5 pr-2 py-1 rounded text-left text-xs font-mono text-[#5c5b57] dark:text-[#b4b4bd] hover:bg-slate-200/60 dark:hover:bg-[#2a2a30]/70"
          >
            {open ? <ChevronDown className="w-3 h-3 shrink-0 text-[#94928c]" /> : <ChevronRight className="w-3 h-3 shrink-0 text-[#94928c]" />}
            {open ? <FolderOpen className="w-3 h-3 shrink-0 text-amber-500/80" /> : <Folder className="w-3 h-3 shrink-0 text-amber-500/80" />}
            <span className="truncate flex-1">{node.label}:</span>
            <span className="text-[10px] text-[#94928c] shrink-0">{node.keyCount}</span>
          </button>
          {open && <div>{renderTreeNodes(node.children, depth + 1)}</div>}
        </div>
      )
    })

  const renderInlineInput = (onSave: () => void, cls = 'w-full px-2') => (
    <input
      type="text" autoFocus value={editItem?.draft ?? ''}
      onChange={(e) => setEditItem((prev) => (prev ? { ...prev, draft: e.target.value } : null))}
      onKeyDown={(e) => { if (e.key === 'Enter') onSave(); else if (e.key === 'Escape') setEditItem(null) }}
      className={`${cls} rounded border border-indigo-500 bg-background py-0.5 text-xs font-mono outline-none`}
    />
  )

  const renderRowActions = (isEd: boolean, onSave: () => void, onStartEdit: () => void, onDelete: () => void) => (
    <td className="px-3 py-1.5 text-right whitespace-nowrap">
      {isEd ? (
        <span className="inline-flex items-center gap-1">
          <button type="button" onClick={onSave} className="p-1 rounded text-emerald-500 hover:bg-emerald-500/10"><Check className="w-3.5 h-3.5" /></button>
          <button type="button" onClick={() => setEditItem(null)} className="p-1 rounded text-[#94928c] hover:bg-accent"><X className="w-3.5 h-3.5" /></button>
        </span>
      ) : (
        <span className="inline-flex items-center gap-1">
          <button type="button" onClick={onStartEdit} className="p-1 rounded text-[#94928c] hover:text-indigo-500"><Pencil className="w-3 h-3" /></button>
          <button type="button" onClick={onDelete} className="p-1 rounded text-[#94928c] hover:text-rose-500"><Trash2 className="w-3 h-3" /></button>
        </span>
      )}
    </td>
  )

  return (
    <div className="flex flex-col h-full bg-[#faf9f6] dark:bg-[#161618] overflow-hidden">
      {/* Top Dual-Mode Toggle Bar */}
      <div className="flex items-center justify-between px-3 py-1.5 border-b border-[#e0ddd6] dark:border-[#2e2e34] bg-[#ebe9e4]/95 dark:bg-[#1d1d21] shrink-0 gap-2">
        <div className="inline-flex rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#e2e0da] dark:bg-[#151518] p-0.5 text-xs">
          {([['keys', KeyRound, 'redisBrowser.keysTab'], ['cli', TerminalSquare, 'redisBrowser.cliTab']] as const).map(([m, Icon, key]) => (
            <button
              key={m} type="button" onClick={() => setMode(m)}
              className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded text-xs font-medium transition-colors ${mode === m ? 'bg-[#faf9f6] dark:bg-[#27272c] text-indigo-600 dark:text-indigo-400 shadow-sm' : 'text-[#787671] dark:text-[#96969f] hover:text-[#1d1d1f] dark:hover:text-white'}`}
            >
              <Icon className="w-3.5 h-3.5" />{t(key)}
            </button>
          ))}
        </div>
        {isReadOnly && (
          <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-amber-500/10 border border-amber-500/30 text-[11px] text-amber-700 dark:text-amber-300">
            <Lock className="w-3 h-3" />{t('dataGrid.readOnlyLocked')}
          </span>
        )}
      </div>

      {mode === 'keys' ? (
        <div className="flex-1 flex min-h-0 overflow-hidden">
          {/* Left Panel: Pattern Filter + Namespace Tree */}
          <div style={{ width: treeWidth }} className="shrink-0 bg-[#ebe9e4]/85 dark:bg-[#1b1b1e] flex flex-col overflow-hidden">
            <div className="p-2 border-b border-[#e0ddd6] dark:border-[#2e2e34] space-y-1.5 shrink-0">
              <div className="flex items-center gap-1">
                <div className="relative flex-1 min-w-0">
                  <Search className="w-3 h-3 text-[#94928c] absolute left-2 top-1/2 -translate-y-1/2" />
                  <input
                    type="text" value={pattern} onChange={(e) => setPattern(e.target.value)} spellCheck={false}
                    onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); void scanKeys('0', false) } }}
                    placeholder={t('redisBrowser.searchKeysPlaceholder')}
                    className="w-full h-7 rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#161618] pl-6 pr-2 text-xs font-mono text-[#1d1d1f] dark:text-[#ececef] focus:outline-none focus:ring-1 focus:ring-indigo-500"
                  />
                </div>
                <button type="button" onClick={() => void scanKeys('0', false)} disabled={scanning} title={t('redisBrowser.refreshKeys')} className="p-1.5 rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#161618] text-[#5c5b57] dark:text-[#c8c8cf] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30] shrink-0">
                  <RefreshCw className={`w-3.5 h-3.5 ${scanning ? 'animate-spin' : ''}`} />
                </button>
                {!isReadOnly && (
                  <button type="button" onClick={() => setNewKeyOpen(true)} title={t('redisBrowser.addKey')} className="p-1.5 rounded-md bg-indigo-600 hover:bg-indigo-500 text-white shrink-0">
                    <Plus className="w-3.5 h-3.5" />
                  </button>
                )}
              </div>
              <div className="flex items-center justify-between text-[10px] font-mono text-[#94928c] px-0.5">
                <span>{keys.length} keys</span>
                {scanCursor !== '0' && <span>cursor: {scanCursor}</span>}
              </div>
            </div>

            <div className="flex-1 overflow-y-auto p-1 space-y-0.5">
              {scanning && keys.length === 0 ? (
                <div className="py-8 text-center text-xs text-[#94928c]"><Loader2 className="w-4 h-4 animate-spin inline mr-1.5" />{t('common.loading')}</div>
              ) : keys.length === 0 ? (
                <div className="py-8 text-center text-xs text-[#94928c]">{t('common.empty')}</div>
              ) : (
                <>
                  {renderTreeNodes(treeNodes)}
                  {scanCursor !== '0' && (
                    <div className="pt-2 pb-1 px-1">
                      <button type="button" onClick={() => void scanKeys(scanCursor, true)} disabled={scanning} className="w-full py-1.5 rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#202024] text-[11px] font-medium text-indigo-600 dark:text-indigo-400 hover:bg-indigo-500/10 disabled:opacity-50">
                        {scanning && <Loader2 className="w-3 h-3 animate-spin inline mr-1" />}{t('redisBrowser.scanMore')}
                      </button>
                    </div>
                  )}
                </>
              )}
            </div>
          </div>

          <SplitResizer
            direction="vertical"
            onDrag={(delta) => setTreeWidth((w) => Math.min(480, Math.max(180, w + delta)))}
            onDragEnd={() => { try { localStorage.setItem('tunno_redis_tree_w', String(treeWidth)) } catch { /* ignore */ } }}
          />

          {/* Right Panel: Key Inspector & Visual Editor */}
          <div className="flex-1 flex flex-col min-w-0 overflow-hidden bg-[#faf9f6] dark:bg-[#161618]">
            {!selectedKey ? (
              <div className="flex-1 flex flex-col items-center justify-center gap-2 text-xs text-[#94928c]"><KeyRound className="w-7 h-7 opacity-30" /><div>{t('redisBrowser.noKeySelected')}</div></div>
            ) : loadingKey && !keyState ? (
              <div className="flex-1 flex items-center justify-center text-xs text-[#94928c]"><Loader2 className="w-4 h-4 animate-spin mr-1.5" />{t('common.loading')}</div>
            ) : keyState ? (
              <>
                <div className="flex items-center justify-between gap-2 px-4 py-2.5 border-b border-[#e0ddd6] dark:border-[#2e2e34] bg-[#ebe9e4]/60 dark:bg-[#1e1e22] shrink-0 flex-wrap">
                  <div className="flex items-center gap-2 min-w-0 flex-1">
                    <span className={`px-2 py-0.5 rounded border text-[10px] font-mono font-semibold uppercase shrink-0 ${REDIS_TYPE_BADGE[keyState.type] || 'bg-zinc-500/15 text-zinc-500 border-zinc-500/30'}`}>
                      {keyState.rawType}
                    </span>
                    <span className="font-mono text-xs font-semibold text-[#1d1d1f] dark:text-[#ececef] truncate" title={keyState.key}>{keyState.key}</span>
                    <button type="button" onClick={async () => { await copyToClipboard(keyState.key); toast.success(t('workbench.copiedResult')) }} className="p-1 rounded text-[#94928c] hover:text-indigo-500 shrink-0"><Copy className="w-3.5 h-3.5" /></button>
                  </div>

                  <div className="flex items-center gap-1.5 shrink-0">
                    <div className="inline-flex items-center gap-1 rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#161618] px-2 h-7">
                      <Clock className="w-3 h-3 text-[#94928c]" />
                      <span className="text-[10px] text-[#787671] dark:text-[#96969f]">{t('redisBrowser.ttlLabel')}</span>
                      <input type="text" value={ttlDraft} disabled={isReadOnly} onChange={(e) => setTtlDraft(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') handleSaveTTL() }} className="w-16 bg-transparent font-mono text-xs text-right text-[#1d1d1f] dark:text-[#ececef] focus:outline-none disabled:opacity-60" />
                      {!isReadOnly && <button type="button" onClick={handleSaveTTL} disabled={saving} title="Save TTL" className="p-0.5 rounded text-indigo-500 hover:bg-indigo-500/10"><Check className="w-3 h-3" /></button>}
                    </div>
                    <button type="button" onClick={() => void loadKeyDetail(keyState.key)} disabled={loadingKey} title={t('common.refresh')} className="p-1.5 rounded-md border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#161618] text-[#5c5b57] dark:text-[#c8c8cf] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]">
                      <RefreshCw className={`w-3.5 h-3.5 ${loadingKey ? 'animate-spin' : ''}`} />
                    </button>
                    {!isReadOnly && (
                      <button type="button" onClick={handleDeleteKey} disabled={saving} title={t('redisBrowser.deleteKey')} className="inline-flex items-center gap-1 h-7 px-2 rounded-md border border-rose-500/30 bg-rose-500/10 text-[11px] font-medium text-rose-600 dark:text-rose-400 hover:bg-rose-500/20">
                        <Trash2 className="w-3.5 h-3.5" /><span className="hidden sm:inline">{t('redisBrowser.deleteKey')}</span>
                      </button>
                    )}
                  </div>
                </div>

                <div className="flex-1 overflow-auto p-4">
                  {keyState.type === 'string' && (
                    <div className="flex flex-col h-full gap-2.5">
                      <div className="flex items-center justify-between">
                        <div className="flex items-center gap-2">
                          <button type="button" onClick={handleToggleJsonPretty} className={`inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[11px] transition-colors ${jsonPretty ? 'border-indigo-500/50 bg-indigo-500/15 text-indigo-600 dark:text-indigo-300' : 'border-[#d8d5cd] dark:border-[#34343b] text-[#5c5b57] dark:text-[#c8c8cf] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]'}`}>
                            <Sparkles className="w-3 h-3" />JSON Pretty
                          </button>
                          <button type="button" onClick={async () => { await copyToClipboard(stringDraft); toast.success(t('workbench.copiedResult')) }} className="inline-flex items-center gap-1 rounded-md border border-[#d8d5cd] dark:border-[#34343b] px-2 py-1 text-[11px] text-[#5c5b57] dark:text-[#c8c8cf] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]">
                            <Copy className="w-3 h-3" />{t('common.copy')}
                          </button>
                        </div>
                        {!isReadOnly && (
                          <Button size="xs" disabled={saving} onClick={handleSaveString} className="bg-indigo-600 hover:bg-indigo-500 text-white">
                            <Save className="w-3 h-3" />{t('redisBrowser.saveValue')}
                          </Button>
                        )}
                      </div>
                      <textarea value={stringDraft} readOnly={isReadOnly} onChange={(e) => setStringDraft(e.target.value)} spellCheck={false} className="flex-1 min-h-[240px] w-full rounded-lg border border-[#d8d5cd] dark:border-[#34343b] bg-[#ffffff] dark:bg-[#19191d] p-3 font-mono text-xs leading-relaxed text-[#1d1d1f] dark:text-[#ececef] focus:outline-none focus:ring-1 focus:ring-indigo-500" />
                    </div>
                  )}

                  {keyState.type === 'hash' && (
                    <div className="space-y-3">
                      {!isReadOnly && (
                        <div className="flex items-center gap-2">
                          <input type="text" value={newHashField} onChange={(e) => setNewHashField(e.target.value)} placeholder="field" className={`w-44 ${ADD_INPUT_CLS}`} />
                          <input type="text" value={newHashVal} onChange={(e) => setNewHashVal(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') handleHashSet(newHashField, newHashVal) }} placeholder="value" className={`flex-1 ${ADD_INPUT_CLS}`} />
                          <Button size="xs" disabled={saving || !newHashField.trim()} onClick={() => handleHashSet(newHashField, newHashVal)} className="h-7 bg-indigo-600 hover:bg-indigo-500 text-white">
                            <Plus className="w-3 h-3" />{t('redisBrowser.addField')}
                          </Button>
                        </div>
                      )}
                      <div className="rounded-lg border border-[#e0ddd6] dark:border-[#2e2e34] overflow-hidden">
                        <table className="w-full text-left text-xs font-mono">
                          <thead className="bg-[#eae8e2] dark:bg-[#202024] text-[#787671] dark:text-[#96969f]">
                            <tr><th className="px-3 py-1.5 w-1/3">Field</th><th className="px-3 py-1.5">Value</th>{!isReadOnly && <th className="px-3 py-1.5 w-20 text-right" />}</tr>
                          </thead>
                          <tbody className="divide-y divide-[#eceae4] dark:divide-[#26262c]">
                            {keyState.hashEntries.map((entry) => {
                              const isEd = editItem?.id === entry.field
                              const save = () => handleHashSet(entry.field, editItem?.draft ?? '')
                              return (
                                <tr key={entry.field} className="hover:bg-indigo-500/[0.04]">
                                  <td className="px-3 py-1.5 text-indigo-600 dark:text-indigo-300 align-top break-all">{entry.field}</td>
                                  <td className="px-3 py-1.5 text-[#1d1d1f] dark:text-[#ececef] break-all">{isEd ? renderInlineInput(save) : entry.value}</td>
                                  {!isReadOnly && renderRowActions(isEd, save, () => setEditItem({ id: entry.field, draft: entry.value }), () => void runMutation(() => api.execRedis(connection.id, ['HDEL', keyState.key, entry.field]).then(() => {})))}
                                </tr>
                              )
                            })}
                          </tbody>
                        </table>
                      </div>
                    </div>
                  )}

                  {keyState.type === 'list' && (
                    <div className="space-y-3">
                      {!isReadOnly && (
                        <div className="flex items-center gap-2">
                          <input type="text" value={newListVal} onChange={(e) => setNewListVal(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter' && newListVal) void runMutation(async () => { await api.execRedis(connection.id, ['RPUSH', keyState.key, newListVal]); setNewListVal('') }) }} placeholder="RPUSH value..." className={`flex-1 ${ADD_INPUT_CLS}`} />
                          <Button size="xs" disabled={saving || !newListVal} onClick={() => void runMutation(async () => { await api.execRedis(connection.id, ['RPUSH', keyState.key, newListVal]); setNewListVal('') })} className="h-7 bg-indigo-600 hover:bg-indigo-500 text-white">
                            <Plus className="w-3 h-3" />RPUSH
                          </Button>
                        </div>
                      )}
                      <div className="rounded-lg border border-[#e0ddd6] dark:border-[#2e2e34] overflow-hidden">
                        <table className="w-full text-left text-xs font-mono">
                          <thead className="bg-[#eae8e2] dark:bg-[#202024] text-[#787671] dark:text-[#96969f]">
                            <tr><th className="px-3 py-1.5 w-16">Index</th><th className="px-3 py-1.5">Value</th>{!isReadOnly && <th className="px-3 py-1.5 w-20 text-right" />}</tr>
                          </thead>
                          <tbody className="divide-y divide-[#eceae4] dark:divide-[#26262c]">
                            {keyState.listItems.map((item, idx) => {
                              const isEd = editItem?.id === idx
                              const save = () => void runMutation(async () => { await api.execRedis(connection.id, ['LSET', keyState.key, String(idx), editItem?.draft ?? '']); setEditItem(null) })
                              return (
                                <tr key={idx} className="hover:bg-indigo-500/[0.04]">
                                  <td className="px-3 py-1.5 text-[#94928c]">{idx}</td>
                                  <td className="px-3 py-1.5 text-[#1d1d1f] dark:text-[#ececef] break-all">{isEd ? renderInlineInput(save) : item}</td>
                                  {!isReadOnly && renderRowActions(isEd, save, () => setEditItem({ id: idx, draft: item }), () => handleListRemove(idx))}
                                </tr>
                              )
                            })}
                          </tbody>
                        </table>
                      </div>
                    </div>
                  )}

                  {keyState.type === 'set' && (
                    <div className="space-y-3">
                      {!isReadOnly && (
                        <div className="flex items-center gap-2">
                          <input type="text" value={newSetMember} onChange={(e) => setNewSetMember(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter' && newSetMember.trim()) void runMutation(async () => { await api.execRedis(connection.id, ['SADD', keyState.key, newSetMember]); setNewSetMember('') }) }} placeholder="SADD member..." className={`flex-1 ${ADD_INPUT_CLS}`} />
                          <Button size="xs" disabled={saving || !newSetMember.trim()} onClick={() => void runMutation(async () => { await api.execRedis(connection.id, ['SADD', keyState.key, newSetMember]); setNewSetMember('') })} className="h-7 bg-indigo-600 hover:bg-indigo-500 text-white">
                            <Plus className="w-3 h-3" />SADD
                          </Button>
                        </div>
                      )}
                      <div className="rounded-lg border border-[#e0ddd6] dark:border-[#2e2e34] overflow-hidden">
                        <table className="w-full text-left text-xs font-mono">
                          <thead className="bg-[#eae8e2] dark:bg-[#202024] text-[#787671] dark:text-[#96969f]">
                            <tr><th className="px-3 py-1.5">Member</th>{!isReadOnly && <th className="px-3 py-1.5 w-16 text-right" />}</tr>
                          </thead>
                          <tbody className="divide-y divide-[#eceae4] dark:divide-[#26262c]">
                            {keyState.setMembers.map((member) => (
                              <tr key={member} className="hover:bg-indigo-500/[0.04]">
                                <td className="px-3 py-1.5 text-[#1d1d1f] dark:text-[#ececef] break-all">{member}</td>
                                {!isReadOnly && (
                                  <td className="px-3 py-1.5 text-right">
                                    <button type="button" onClick={() => void runMutation(() => api.execRedis(connection.id, ['SREM', keyState.key, member]).then(() => {}))} className="p-1 rounded text-[#94928c] hover:text-rose-500">
                                      <Trash2 className="w-3 h-3" />
                                    </button>
                                  </td>
                                )}
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </div>
                    </div>
                  )}

                  {keyState.type === 'zset' && (
                    <div className="space-y-3">
                      {!isReadOnly && (
                        <div className="flex items-center gap-2">
                          <input type="text" value={newZScore} onChange={(e) => setNewZScore(e.target.value)} placeholder="score" className={`w-28 ${ADD_INPUT_CLS}`} />
                          <input type="text" value={newZMember} onChange={(e) => setNewZMember(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') handleZSetAdd(newZMember, newZScore) }} placeholder="member" className={`flex-1 ${ADD_INPUT_CLS}`} />
                          <Button size="xs" disabled={saving || !newZMember.trim()} onClick={() => handleZSetAdd(newZMember, newZScore)} className="h-7 bg-indigo-600 hover:bg-indigo-500 text-white">
                            <Plus className="w-3 h-3" />ZADD
                          </Button>
                        </div>
                      )}
                      <div className="rounded-lg border border-[#e0ddd6] dark:border-[#2e2e34] overflow-hidden">
                        <table className="w-full text-left text-xs font-mono">
                          <thead className="bg-[#eae8e2] dark:bg-[#202024] text-[#787671] dark:text-[#96969f]">
                            <tr><th className="px-3 py-1.5 w-32">Score</th><th className="px-3 py-1.5">Member</th>{!isReadOnly && <th className="px-3 py-1.5 w-20 text-right" />}</tr>
                          </thead>
                          <tbody className="divide-y divide-[#eceae4] dark:divide-[#26262c]">
                            {keyState.zsetEntries.map((entry) => {
                              const isEd = editItem?.id === entry.member
                              const save = () => handleZSetAdd(entry.member, editItem?.draft ?? '')
                              return (
                                <tr key={entry.member} className="hover:bg-indigo-500/[0.04]">
                                  <td className="px-3 py-1.5 text-violet-600 dark:text-violet-300">{isEd ? renderInlineInput(save, 'w-24 px-1.5') : entry.score}</td>
                                  <td className="px-3 py-1.5 text-[#1d1d1f] dark:text-[#ececef] break-all">{entry.member}</td>
                                  {!isReadOnly && renderRowActions(isEd, save, () => setEditItem({ id: entry.member, draft: entry.score }), () => void runMutation(() => api.execRedis(connection.id, ['ZREM', keyState.key, entry.member]).then(() => {})))}
                                </tr>
                              )
                            })}
                          </tbody>
                        </table>
                      </div>
                    </div>
                  )}

                  {keyState.type === 'other' && (
                    <pre className="rounded-lg border border-[#e0ddd6] dark:border-[#2e2e34] bg-[#f1f0ec] dark:bg-[#202024] p-3 text-xs font-mono text-[#5c5b57] dark:text-[#c8c8cf] whitespace-pre-wrap">
                      {keyState.rawFormatted || keyState.rawType}
                    </pre>
                  )}
                </div>
              </>
            ) : null}
          </div>
        </div>
      ) : (
        /* ---------- CLI Mode ---------- */
        <div className="flex-1 flex flex-col min-h-0 overflow-hidden">
          <form onSubmit={executeCli} className="flex items-center gap-2 px-4 py-3 border-b border-[#e0ddd6] dark:border-[#2e2e34] bg-[#ebe9e4]/85 dark:bg-[#202024] shrink-0">
            <span className="font-mono text-xs font-semibold text-rose-500 shrink-0">redis&gt;</span>
            <input
              type="text" value={input} onChange={(e) => setInput(e.target.value)} placeholder={t('workbench.redisPlaceholder')}
              onKeyDown={(e) => {
                if (e.key === 'ArrowUp' && cmdHistory.length > 0) {
                  e.preventDefault(); const next = Math.min(histCursor + 1, cmdHistory.length - 1); setHistCursor(next); setInput(cmdHistory[next])
                } else if (e.key === 'ArrowDown') {
                  e.preventDefault()
                  if (histCursor <= 0) { setHistCursor(-1); setInput('') } else { const next = histCursor - 1; setHistCursor(next); setInput(cmdHistory[next]) }
                }
              }}
              className="flex-1 rounded-lg border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#19191c] px-3 py-2 text-xs font-mono text-[#1d1d1f] dark:text-[#ececef] focus:outline-none focus:ring-2 focus:ring-indigo-500"
            />
            <button type="submit" disabled={running || !input.trim()} className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-3.5 py-2 text-xs font-medium text-white">
              {running ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Send className="w-3.5 h-3.5" />}{t('workbench.redisExec')}
            </button>
            {history.length > 0 && (
              <button type="button" onClick={() => setHistory([])} title={t('workbench.clearOutputHistory')} className="p-2 rounded-lg border border-[#e0ddd6] dark:border-[#34343b] text-[#94928c] hover:text-rose-500">
                <Trash2 className="w-3.5 h-3.5" />
              </button>
            )}
          </form>

          <div className="flex items-center gap-1.5 px-4 py-1.5 border-b border-[#e0ddd6] dark:border-[#2e2e34]/80 text-[11px] overflow-x-auto shrink-0">
            <span className="text-[#94928c] shrink-0">{t('workbench.quickCommands')}</span>
            {QUICK_COMMANDS.map((cmd) => (
              <button key={cmd} onClick={() => setInput(cmd)} className="px-2 py-0.5 rounded bg-[#eae8e2] dark:bg-[#28282e]/90 hover:bg-indigo-500/15 hover:text-indigo-500 font-mono text-[#5c5b57] dark:text-[#c8c8cf] shrink-0">{cmd}</button>
            ))}
          </div>

          <div className="flex-1 overflow-y-auto p-4 space-y-3">
            {history.length === 0 ? (
              <div className="h-full flex items-center justify-center text-xs text-[#94928c]">{t('workbench.redisEmptyHint')}</div>
            ) : (
              history.map((item) => (
                <div key={item.id} className="rounded-xl border border-[#e0ddd6] dark:border-[#2e2e34] bg-[#ebe9e4]/85 dark:bg-[#202024] overflow-hidden">
                  <div className="flex items-center justify-between px-3.5 py-2 border-b border-[#e0ddd6] dark:border-[#2e2e34] text-xs font-mono">
                    <div className="flex items-center gap-2 min-w-0">
                      <span className="text-rose-500 font-semibold">&gt;</span>
                      <span className="text-[#1d1d1f] dark:text-white truncate">{item.command}</span>
                    </div>
                    <div className="flex items-center gap-2 shrink-0 text-[11px] text-[#94928c]">
                      {item.result && <span>{formatDuration(item.result.duration_ms)}</span>}
                      <span>{item.timestamp}</span>
                      {item.result && (
                        <button onClick={async () => { await copyToClipboard(item.result?.formatted ?? JSON.stringify(item.result?.value, null, 2)); toast.success(t('workbench.copiedResult')) }} className="text-[#94928c] hover:text-indigo-400">
                          <Copy className="w-3.5 h-3.5" />
                        </button>
                      )}
                    </div>
                  </div>
                  <div className="p-3.5">
                    {item.error ? (
                      <div className={`text-xs font-mono whitespace-pre-wrap ${item.blocked ? 'text-amber-500' : 'text-rose-500'}`}>
                        {item.blocked ? '[GUARD BLOCKED] ' : '[ERROR] '}{item.error}
                      </div>
                    ) : (
                      <pre className="text-xs font-mono text-emerald-700 dark:text-emerald-300 whitespace-pre-wrap break-all overflow-x-auto">
                        {item.result?.formatted || JSON.stringify(item.result?.value, null, 2)}
                      </pre>
                    )}
                  </div>
                </div>
              ))
            )}
          </div>
        </div>
      )}

      {/* New Key Dialog */}
      <Dialog open={newKeyOpen} onOpenChange={setNewKeyOpen}>
        <DialogContent className="max-w-md">
          <DialogHeader><DialogTitle>{t('redisBrowser.addKey')}</DialogTitle></DialogHeader>
          <div className="p-4 space-y-3 text-xs">
            <div className="space-y-1">
              <label className="text-[11px] font-medium text-muted-foreground">{t('redisBrowser.keyName')}</label>
              <input type="text" value={newKeyName} onChange={(e) => setNewKeyName(e.target.value)} placeholder="user:1001:profile" className={DIALOG_INPUT_CLS} />
            </div>
            <div className="space-y-1">
              <label className="text-[11px] font-medium text-muted-foreground">{t('redisBrowser.keyType')}</label>
              <Select value={newKeyType} onValueChange={(v) => setNewKeyType(v as (typeof KEY_TYPES)[number])}>
                <SelectTrigger className="h-8 text-xs font-mono"><SelectValue /></SelectTrigger>
                <SelectContent>{KEY_TYPES.map((kt) => <SelectItem key={kt} value={kt}>{kt}</SelectItem>)}</SelectContent>
              </Select>
            </div>
            {newKeyType === 'hash' && (
              <div className="space-y-1">
                <label className="text-[11px] font-medium text-muted-foreground">Field</label>
                <input type="text" value={newKeyField} onChange={(e) => setNewKeyField(e.target.value)} placeholder="name" className={DIALOG_INPUT_CLS} />
              </div>
            )}
            {newKeyType === 'zset' && (
              <div className="space-y-1">
                <label className="text-[11px] font-medium text-muted-foreground">Score</label>
                <input type="text" value={newKeyScore} onChange={(e) => setNewKeyScore(e.target.value)} placeholder="0" className={DIALOG_INPUT_CLS} />
              </div>
            )}
            <div className="space-y-1">
              <label className="text-[11px] font-medium text-muted-foreground">{t('redisBrowser.keyValue')}</label>
              <textarea value={newKeyValue} onChange={(e) => setNewKeyValue(e.target.value)} rows={4} spellCheck={false} className="w-full rounded-md border border-input bg-background p-2.5 font-mono text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring" />
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" size="sm" disabled={creatingKey} onClick={() => setNewKeyOpen(false)}>{t('common.cancel')}</Button>
            <Button size="sm" disabled={creatingKey || !newKeyName.trim()} onClick={() => void handleCreateNewKey()}>
              {creatingKey && <Loader2 className="w-3.5 h-3.5 animate-spin" />}{t('common.create')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
