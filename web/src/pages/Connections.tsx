import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Plus, Search, RefreshCw, Terminal, Loader2, FolderCog, LayoutGrid, Layers,
  ChevronDown, ChevronRight, Filter,
} from 'lucide-react'
import { api, ApiError } from '../api/client'
import type { AccessMode, Connection, ConnectionType, TestConnectionResponse } from '../types/api'
import {
  CONNECTION_TYPE_META, DATA_SOURCE_PRESETS, copyToClipboard, getGroupMeta, getPresetMeta,
  loadCustomGroups, saveCustomGroups,
} from '../utils/format'
import { useI18n } from '../i18n'
import { ConnectionIcon } from '../components/ConnectionIcon'
import { ContextMenu, type ContextMenuItem } from '../components/ContextMenu'
import { useToast } from '../components/Toast'
import { Button } from '../components/ui/button'
import { Input } from '../components/ui/input'
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from '../components/ui/select'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '../components/ui/dialog'
import {
  VIEW_MODE_KEY, connectionToForm, defaultFormState, formToPayload, loadConnOrder,
  loadViewMode, saveConnOrder, toUpsert, type ConnectionFormState,
} from '../components/connections/types'
import { ConnectionCard } from '../components/connections/ConnectionCard'
import { ConnectionFormDialog } from '../components/connections/ConnectionFormDialog'
import { GroupManagerDialog } from '../components/connections/GroupManagerDialog'

const normGroup = (env?: string) => (env || '').trim() || '默认'

export const ConnectionsPage: React.FC<{ onOpenWorkbench: (conn: Connection) => void; refreshKey: number }> = ({
  onOpenWorkbench, refreshKey,
}) => {
  const { t, locale } = useI18n()
  const toast = useToast()
  const searchInputRef = useRef<HTMLInputElement | null>(null)

  const [connections, setConnections] = useState<Connection[]>([])
  const [loading, setLoading] = useState(true)
  const [typeFilter, setTypeFilter] = useState('all')
  const [groupFilter, setGroupFilter] = useState('all')
  const [search, setSearch] = useState('')
  const [viewMode, setViewMode] = useState<'grouped' | 'flat'>(loadViewMode)
  const [collapsedGroups, setCollapsedGroups] = useState<Record<string, boolean>>({})

  const [connOrder, setConnOrder] = useState<string[]>(loadConnOrder)
  const [draggingId, setDraggingId] = useState<string | null>(null)
  const [dragOverCardId, setDragOverCardId] = useState<string | null>(null)
  const [dragOverGroup, setDragOverGroup] = useState<string | null>(null)

  const [testingMap, setTestingMap] = useState<Record<string, boolean>>({})
  const [testResults, setTestResults] = useState<Record<string, TestConnectionResponse>>({})
  const [togglingMode, setTogglingMode] = useState<Record<string, boolean>>({})

  const [modalOpen, setModalOpen] = useState(false)
  const [editingConn, setEditingConn] = useState<Connection | null>(null)
  const [form, setForm] = useState<ConnectionFormState>(defaultFormState)
  const [saving, setSaving] = useState(false)
  const [draftTesting, setDraftTesting] = useState(false)
  const [draftTestResult, setDraftTestResult] = useState<TestConnectionResponse | null>(null)
  const [deletingConn, setDeletingConn] = useState<Connection | null>(null)

  const [customGroups, setCustomGroups] = useState<string[]>(loadCustomGroups)
  const [groupModalOpen, setGroupModalOpen] = useState(false)
  const [newGroupName, setNewGroupName] = useState('')
  const [renamingGroup, setRenamingGroup] = useState<string | null>(null)
  const [renameValue, setRenameValue] = useState('')
  const [groupBusy, setGroupBusy] = useState(false)
  const [ctxMenu, setCtxMenu] = useState<{ x: number; y: number; items: ContextMenuItem[] } | null>(null)

  const persistCustomGroups = (next: string[]) => {
    setCustomGroups(next)
    saveCustomGroups(next)
    api.patchUIPrefs({ custom_groups: next }).catch(() => {})
  }

  const toggleViewMode = useCallback((next?: 'grouped' | 'flat') => {
    setViewMode((prev) => {
      const mode = next ?? (prev === 'grouped' ? 'flat' : 'grouped')
      try { localStorage.setItem(VIEW_MODE_KEY, mode) } catch { /* ignore */ }
      api.patchUIPrefs({ view_mode: mode }).catch(() => {})
      return mode
    })
  }, [])

  useEffect(() => {
    let active = true
    api.getSettings().then((s) => {
      if (!active || !s) return
      if (Array.isArray(s.custom_groups) && s.custom_groups.length > 0) {
        setCustomGroups((prev) => {
          const merged = [...new Set([...s.custom_groups!, ...prev].map((g) => g.trim()).filter(Boolean))]
          saveCustomGroups(merged)
          return merged
        })
      }
      if (Array.isArray(s.conn_order) && s.conn_order.length > 0) {
        setConnOrder(s.conn_order); saveConnOrder(s.conn_order)
      }
      if (s.view_mode === 'grouped' || s.view_mode === 'flat') {
        setViewMode(s.view_mode)
        try { localStorage.setItem(VIEW_MODE_KEY, s.view_mode) } catch { /* ignore */ }
      }
    }).catch(() => {})
    return () => { active = false }
  }, [])

  const fetchConnections = useCallback(async () => {
    setLoading(true)
    try { setConnections((await api.listConnections()) || []) }
    catch (err) {
      if (!(err instanceof ApiError && err.status === 423))
        toast.error(err instanceof ApiError ? err.message : t('connections.loadFailed'))
    } finally { setLoading(false) }
  }, [toast, t])

  useEffect(() => { void fetchConnections() }, [fetchConnections, refreshKey])

  const existingGroups = useMemo(() => {
    const set = new Set<string>(customGroups)
    for (const c of connections) set.add(normGroup(c.env))
    return [...set].sort((a, b) => a.localeCompare(b))
  }, [connections, customGroups])

  const groupCounts = useMemo(() => {
    const map: Record<string, number> = Object.fromEntries(existingGroups.map((g) => [g, 0]))
    for (const c of connections) { const g = normGroup(c.env); map[g] = (map[g] || 0) + 1 }
    return map
  }, [connections, existingGroups])

  const groupSuggestions = useMemo(() => (existingGroups.length ? existingGroups : ['默认']), [existingGroups])

  useEffect(() => {
    if (groupFilter !== 'all' && !existingGroups.includes(groupFilter)) setGroupFilter('all')
  }, [groupFilter, existingGroups])

  const sshConnections = useMemo(
    () => connections.filter((c) => c.type === 'ssh' && (!editingConn || c.id !== editingConn.id)),
    [connections, editingConn]
  )

  const orderedConnections = useMemo(() => {
    if (connOrder.length === 0) return connections
    const idxMap = new Map(connOrder.map((id, i) => [id, i]))
    return [...connections].sort((a, b) => {
      const ia = idxMap.get(a.id) ?? Number.MAX_SAFE_INTEGER
      const ib = idxMap.get(b.id) ?? Number.MAX_SAFE_INTEGER
      return ia !== ib ? ia - ib : a.alias.localeCompare(b.alias)
    })
  }, [connections, connOrder])

  const { baseTypeOptions, dialectOptions } = useMemo(() => {
    const baseOrder = [...new Set<ConnectionType>([...DATA_SOURCE_PRESETS.map((p) => p.baseType), ...(Object.keys(CONNECTION_TYPE_META) as ConnectionType[])])]
    const baseCounts: Record<string, number> = {}
    const dialectCounts: Record<string, number> = {}
    for (const c of connections) {
      baseCounts[c.type] = (baseCounts[c.type] || 0) + 1
      const meta = getPresetMeta(c)
      if (meta.dialect) dialectCounts[meta.id] = (dialectCounts[meta.id] || 0) + 1
    }
    return {
      baseTypeOptions: baseOrder.map((bt) => ({ value: bt, iconType: bt, label: CONNECTION_TYPE_META[bt]?.shortLabel || bt, count: baseCounts[bt] || 0 })),
      dialectOptions: DATA_SOURCE_PRESETS.filter((p) => Boolean(p.dialect) && (dialectCounts[p.id] || 0) > 0)
        .map((p) => ({ value: p.id, iconType: p.baseType, label: p.label, count: dialectCounts[p.id] || 0 })),
    }
  }, [connections])

  useEffect(() => {
    if (typeFilter !== 'all' && !baseTypeOptions.some((o) => o.value === typeFilter) && !dialectOptions.some((o) => o.value === typeFilter))
      setTypeFilter('all')
  }, [typeFilter, baseTypeOptions, dialectOptions])

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    return orderedConnections.filter((c) => {
      if (typeFilter !== 'all') {
        if (typeFilter in CONNECTION_TYPE_META ? c.type !== typeFilter : getPresetMeta(c).id !== typeFilter) return false
      }
      if (groupFilter !== 'all' && normGroup(c.env) !== groupFilter) return false
      if (q && !`${c.alias} ${c.host} ${c.database_name} ${getPresetMeta(c).label} ${c.env} ${c.description} ${c.bastion_alias || ''}`.toLowerCase().includes(q)) return false
      return true
    })
  }, [orderedConnections, typeFilter, groupFilter, search])

  const groupedSections = useMemo(() => {
    const map = new Map<string, Connection[]>()
    if (!search.trim() && typeFilter === 'all') {
      for (const g of groupFilter === 'all' ? existingGroups : [groupFilter]) map.set(g, [])
    }
    for (const c of filtered) {
      const g = normGroup(c.env)
      if (!map.has(g)) map.set(g, [])
      map.get(g)!.push(c)
    }
    return [...map.entries()]
  }, [filtered, existingGroups, groupFilter, search, typeFilter])

  const openCreateModal = useCallback((presetGroup?: string) => {
    setEditingConn(null)
    setForm(defaultFormState(presetGroup || (groupFilter !== 'all' ? groupFilter : '默认')))
    setDraftTestResult(null)
    setModalOpen(true)
  }, [groupFilter])

  const openWithSecret = useCallback((conn: Connection, isClone: boolean) => {
    setEditingConn(isClone ? null : conn)
    const next = connectionToForm(conn)
    if (isClone) next.alias = `${conn.alias}-copy`
    setForm(next)
    setDraftTestResult(null)
    setModalOpen(true)
    if (conn.has_secret) {
      api.getConnectionSecret(conn.id).then((sec) => setForm((prev) => ({
        ...prev, password: sec.password || '', private_key: sec.private_key || '',
        private_key_path: sec.private_key_path || prev.private_key_path, passphrase: sec.passphrase || '',
      }))).catch(() => {})
    }
  }, [])

  const openEditModal = useCallback((conn: Connection) => openWithSecret(conn, false), [openWithSecret])
  const openCloneModal = useCallback((conn: Connection) => openWithSecret(conn, true), [openWithSecret])

  const handleSave = useCallback(async () => {
    if (!form.alias.trim() || (form.type === 'sqlite' ? !form.database_name.trim() : !form.host.trim())) {
      toast.error(t('connections.aliasHostRequired')); return
    }
    setSaving(true)
    try {
      const payload = formToPayload(form, Boolean(editingConn))
      if (editingConn) {
        await api.updateConnection(editingConn.id, payload)
        toast.success(t('connections.updatedConn', { alias: payload.alias }))
      } else {
        await api.createConnection(payload)
        toast.success(t('connections.createdConn', { alias: payload.alias }))
      }
      setModalOpen(false)
      await fetchConnections()
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t('connections.saveFailed'))
    } finally { setSaving(false) }
  }, [form, editingConn, fetchConnections, toast, t])

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (modalOpen && (e.metaKey || e.ctrlKey) && (e.key.toLowerCase() === 's' || e.key === 'Enter')) {
        e.preventDefault()
        if (!saving) void handleSave()
        return
      }
      if (modalOpen || groupModalOpen || deletingConn || e.metaKey || e.ctrlKey || e.altKey) return
      const el = e.target as HTMLElement | null
      if (el?.tagName === 'INPUT' || el?.tagName === 'TEXTAREA' || el?.tagName === 'SELECT' || el?.isContentEditable) return
      const k = e.key.toLowerCase()
      if (e.key === '/') { e.preventDefault(); searchInputRef.current?.focus() }
      else if (k === 'n') { e.preventDefault(); openCreateModal() }
      else if (k === 'g') { e.preventDefault(); toggleViewMode() }
      else if (k === 'r') { e.preventDefault(); void fetchConnections() }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [modalOpen, groupModalOpen, deletingConn, saving, handleSave, openCreateModal, toggleViewMode, fetchConnections])

  const handleToggleAccessMode = async (conn: Connection) => {
    const nextMode: AccessMode = conn.access_mode === 'read-only' ? 'read-write' : 'read-only'
    setTogglingMode((m) => ({ ...m, [conn.id]: true }))
    try {
      const updated = await api.patchAccessMode(conn.id, nextMode)
      setConnections((prev) => prev.map((c) => (c.id === conn.id ? updated : c)))
      toast.success(t('connections.switchedMode', { alias: conn.alias, mode: nextMode === 'read-only' ? t('common.readOnly') : t('common.readWrite') }))
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t('connections.switchModeFailed'))
    } finally { setTogglingMode((m) => ({ ...m, [conn.id]: false })) }
  }

  const handleTestCard = async (conn: Connection) => {
    setTestingMap((m) => ({ ...m, [conn.id]: true }))
    try {
      const res = await api.testConnection(conn.id)
      setTestResults((m) => ({ ...m, [conn.id]: res }))
      if (res.ok) toast.success(t('connections.connectOk', { alias: conn.alias, latency: res.latency_ms ?? 0 }))
      else toast.error(t('connections.connectFailed', { alias: conn.alias, error: res.error || t('common.unknownError') }))
    } catch (err) {
      const msg = err instanceof ApiError ? err.message : t('connections.testFailed')
      setTestResults((m) => ({ ...m, [conn.id]: { ok: false, error: msg } }))
      toast.error(msg)
    } finally { setTestingMap((m) => ({ ...m, [conn.id]: false })) }
  }

  const handleTestDraft = async () => {
    if (form.type === 'sqlite' ? !form.database_name.trim() : !form.host.trim()) {
      toast.error(t('connections.hostRequired')); return
    }
    setDraftTesting(true); setDraftTestResult(null)
    try { setDraftTestResult(await api.testConnectionDraft(formToPayload(form, Boolean(editingConn)))) }
    catch (err) { setDraftTestResult({ ok: false, error: err instanceof ApiError ? err.message : t('connections.testFailed') }) }
    finally { setDraftTesting(false) }
  }

  const handleDelete = async () => {
    if (!deletingConn) return
    try {
      await api.deleteConnection(deletingConn.id)
      toast.success(t('connections.deletedConn', { alias: deletingConn.alias }))
      setDeletingConn(null)
      await fetchConnections()
    } catch (err) { toast.error(err instanceof ApiError ? err.message : t('connections.deleteFailed')) }
  }

  const moveConnectionToGroup = async (conn: Connection, targetGroup: string) => {
    const cleanTarget = normGroup(targetGroup)
    if (normGroup(conn.env) === cleanTarget) return
    setConnections((prev) => prev.map((c) => (c.id === conn.id ? { ...c, env: cleanTarget } : c)))
    try {
      const updated = await api.updateConnection(conn.id, toUpsert(conn, { env: cleanTarget }))
      setConnections((prev) => prev.map((c) => (c.id === conn.id ? updated : c)))
      toast.success(t('connections.movedToGroup', { alias: conn.alias, group: getGroupMeta(cleanTarget).label }))
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t('connections.moveGroupFailed'))
      await fetchConnections()
    }
  }

  const reorderCards = (sourceId: string, targetId: string) => {
    if (sourceId === targetId) return
    const ids = orderedConnections.map((c) => c.id)
    const from = ids.indexOf(sourceId), to = ids.indexOf(targetId)
    if (from === -1 || to === -1) return
    const next = [...ids]
    next.splice(from, 1); next.splice(to, 0, sourceId)
    setConnOrder(next); saveConnOrder(next)
    api.patchUIPrefs({ conn_order: next }).catch(() => {})
  }

  const clearDrag = () => { setDraggingId(null); setDragOverCardId(null); setDragOverGroup(null) }

  const handleCardDrop = async (targetConn: Connection) => {
    if (!draggingId || draggingId === targetConn.id) return
    const draggedConn = connections.find((c) => c.id === draggingId)
    if (!draggedConn) return
    reorderCards(draggingId, targetConn.id)
    if (viewMode === 'grouped' && normGroup(draggedConn.env) !== normGroup(targetConn.env))
      await moveConnectionToGroup(draggedConn, normGroup(targetConn.env))
    clearDrag()
  }

  const handleGroupDrop = async (targetGroup: string) => {
    if (!draggingId) return
    const draggedConn = connections.find((c) => c.id === draggingId)
    clearDrag()
    if (draggedConn) await moveConnectionToGroup(draggedConn, targetGroup)
  }

  const handleAddGroup = () => {
    const name = newGroupName.trim()
    if (!name) return
    if (existingGroups.includes(name)) { toast.info(t('connections.groupExists', { name })); return }
    persistCustomGroups([...customGroups, name])
    setNewGroupName('')
    toast.success(t('connections.groupCreated', { name }))
  }

  const handleRenameGroup = async (oldName: string) => {
    const nextName = renameValue.trim()
    if (!nextName || nextName === oldName) { setRenamingGroup(null); return }
    setGroupBusy(true)
    try {
      const affected = connections.filter((c) => normGroup(c.env) === oldName)
      for (const c of affected) await api.updateConnection(c.id, toUpsert(c, { env: nextName }))
      persistCustomGroups(customGroups.filter((g) => g !== oldName).concat(nextName))
      if (groupFilter === oldName) setGroupFilter(nextName)
      setRenamingGroup(null)
      await fetchConnections()
      toast.success(affected.length > 0
        ? t('connections.groupRenamedMigrated', { oldName, newName: nextName, count: affected.length })
        : t('connections.groupRenamed', { oldName, newName: nextName }))
    } catch (err) { toast.error(err instanceof ApiError ? err.message : t('connections.groupRenameFailed')) }
    finally { setGroupBusy(false) }
  }

  const handleDeleteGroup = async (name: string) => {
    if (name === '默认') { toast.info(t('connections.defaultGroupImmutable')); return }
    setGroupBusy(true)
    try {
      const affected = connections.filter((c) => normGroup(c.env) === name)
      for (const c of affected) await api.updateConnection(c.id, toUpsert(c, { env: '默认' }))
      persistCustomGroups(customGroups.filter((g) => g !== name))
      if (groupFilter === name) setGroupFilter('all')
      await fetchConnections()
      toast.success(affected.length > 0
        ? t('connections.groupDeletedMigrated', { name, count: affected.length })
        : t('connections.groupDeleted', { name }))
    } catch (err) { toast.error(err instanceof ApiError ? err.message : t('connections.groupDeleteFailed')) }
    finally { setGroupBusy(false) }
  }

  const copiedAliasesRef = useRef<string[]>([])

  const handleCopyAlias = async (alias: string, append: boolean) => {
    const next = append
      ? (copiedAliasesRef.current.includes(alias) ? copiedAliasesRef.current : [...copiedAliasesRef.current, alias])
      : [alias]
    copiedAliasesRef.current = next
    await copyToClipboard(next.join(' '))
    toast.success(next.length > 1
      ? t('connections.copiedAliasesCount', { count: next.length, alias })
      : t('connections.copiedAlias', { alias }))
  }

  const renderCard = (conn: Connection, showGroupBadge: boolean) => (
    <ConnectionCard
      key={conn.id}
      conn={conn}
      showGroupBadge={showGroupBadge}
      existingGroups={existingGroups}
      testRes={testResults[conn.id]}
      isTesting={Boolean(testingMap[conn.id])}
      isTogglingMode={Boolean(togglingMode[conn.id])}
      isDragging={draggingId === conn.id}
      isDragTarget={dragOverCardId === conn.id && draggingId !== conn.id}
      onDragStart={() => setDraggingId(conn.id)}
      onDragOver={() => { if (draggingId && draggingId !== conn.id) setDragOverCardId(conn.id) }}
      onDragLeave={() => { if (dragOverCardId === conn.id) setDragOverCardId(null) }}
      onDrop={() => void handleCardDrop(conn)}
      onDragEnd={clearDrag}
      onOpenWorkbench={onOpenWorkbench}
      onTest={(c) => void handleTestCard(c)}
      onEdit={openEditModal}
      onClone={openCloneModal}
      onCopyAlias={(alias, append) => void handleCopyAlias(alias, append)}
      onToggleAccessMode={(c) => void handleToggleAccessMode(c)}
      onMoveToGroup={(c, g) => void moveConnectionToGroup(c, g)}
      onRequestDelete={setDeletingConn}
      onOpenContextMenu={(x, y, items) => setCtxMenu({ x, y, items })}
    />
  )

  const renderTypeOption = (opt: { value: string; iconType: ConnectionType; label: string; count: number }) => (
    <SelectItem key={opt.value} value={opt.value}>
      <span className="inline-flex items-center gap-2">
        <ConnectionIcon type={opt.iconType} className="w-3.5 h-3.5 shrink-0" />
        <span>{opt.label}</span>
        <span className="text-[11px] font-mono text-muted-foreground">({opt.count})</span>
      </span>
    </SelectItem>
  )

  return (
    <div className="max-w-7xl mx-auto px-4 py-3.5 space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1.5">
          <Select value={typeFilter} onValueChange={setTypeFilter}>
            <SelectTrigger className="h-7 min-w-[152px] w-auto bg-card text-xs gap-2 [&>span]:flex [&>span]:items-center [&>span]:whitespace-nowrap" aria-label={t('connections.connectionType')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">
                <span className="inline-flex items-center gap-1.5 whitespace-nowrap">
                  <Filter className="w-3.5 h-3.5 text-muted-foreground shrink-0" />
                  <span className="whitespace-nowrap">{t('common.all')}</span>
                  <span className="text-[11px] font-mono text-muted-foreground shrink-0">({connections.length})</span>
                </span>
              </SelectItem>
              <SelectGroup>{baseTypeOptions.map(renderTypeOption)}</SelectGroup>
              {dialectOptions.length > 0 && (
                <SelectGroup className="mt-1 pt-1 border-t border-border">
                  <div className="px-2.5 py-1 text-[10px] font-medium text-muted-foreground">
                    {locale === 'zh-CN' ? '方言 / 兼容引擎' : 'Dialect Presets'}
                  </div>
                  {dialectOptions.map(renderTypeOption)}
                </SelectGroup>
              )}
            </SelectContent>
          </Select>
        </div>

        <div className="flex items-center gap-1.5 flex-wrap">
          <div className="relative w-44">
            <Search className="w-3.5 h-3.5 text-muted-foreground absolute left-2.5 top-1/2 -translate-y-1/2" />
            <Input ref={searchInputRef} type="text" value={search} onChange={(e) => setSearch(e.target.value)} placeholder={t('connections.searchPlaceholder')} className="h-7 pl-8 text-xs bg-card" />
          </div>

          <div className="inline-flex rounded-md border border-border bg-muted/70 p-0.5">
            {([
              { id: 'grouped' as const, icon: <Layers className="w-3 h-3" />, label: t('connections.viewGrouped'), title: t('connections.viewGroupedTitle') },
              { id: 'flat' as const, icon: <LayoutGrid className="w-3 h-3" />, label: t('connections.viewFlat'), title: t('connections.viewFlatTitle') },
            ]).map((v) => (
              <button
                key={v.id}
                onClick={() => toggleViewMode(v.id)}
                title={v.title}
                className={`inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-medium transition-colors ${
                  viewMode === v.id ? 'bg-card text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground'
                }`}
              >
                {v.icon}{v.label}
              </button>
            ))}
          </div>

          <Button variant="outline" size="sm" onClick={() => setGroupModalOpen(true)} title={t('connections.groupManage')}>
            <FolderCog className="w-3.5 h-3.5" />{t('connections.groups')}
          </Button>
          <Button variant="outline" size="icon" onClick={fetchConnections} title={t('connections.refreshTitle')}>
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          </Button>
          <Button size="sm" onClick={() => openCreateModal()} title={t('connections.newConnectionTitle')}>
            <Plus className="w-3.5 h-3.5" />{t('connections.newConnection')}
          </Button>
        </div>
      </div>

      {loading && connections.length === 0 ? (
        <div className="flex items-center justify-center py-14 text-muted-foreground gap-2 text-xs">
          <Loader2 className="w-4 h-4 animate-spin" />{t('connections.loadingConnections')}
        </div>
      ) : filtered.length === 0 && (viewMode === 'flat' || groupedSections.length === 0) ? (
        <div className="rounded-xl border border-dashed border-border bg-card/40 py-12 text-center">
          <div className="w-9 h-9 rounded-xl bg-muted text-muted-foreground mx-auto flex items-center justify-center mb-2"><Terminal className="w-4 h-4" /></div>
          <h3 className="text-xs font-medium text-foreground">{connections.length === 0 ? t('connections.emptyTitle') : t('connections.emptyMatchTitle')}</h3>
          <p className="text-[11px] text-muted-foreground mt-0.5 mb-3">{connections.length === 0 ? t('connections.emptyDesc') : t('connections.emptyMatchDesc')}</p>
          {connections.length === 0 && (
            <Button size="sm" onClick={() => openCreateModal()}><Plus className="w-3.5 h-3.5" />{t('connections.createFirst')}</Button>
          )}
        </div>
      ) : viewMode === 'flat' ? (
        <div className="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 gap-2.5">
          {filtered.map((conn) => renderCard(conn, true))}
        </div>
      ) : (
        <div className="space-y-5">
          {groupedSections.map(([groupName, items]) => {
            const meta = getGroupMeta(groupName)
            const collapsed = Boolean(collapsedGroups[groupName])
            const isDropHighlight = dragOverGroup === groupName && Boolean(draggingId)
            return (
              <section
                key={groupName}
                onDragOver={(e) => { e.preventDefault(); if (draggingId) setDragOverGroup(groupName) }}
                onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node) && dragOverGroup === groupName) setDragOverGroup(null) }}
                onDrop={(e) => { e.preventDefault(); void handleGroupDrop(groupName) }}
                className={`rounded-xl transition-all ${isDropHighlight ? 'ring-2 ring-primary/40 bg-accent/40 p-2 -m-2' : ''}`}
              >
                <div className="group/hdr flex items-center justify-between gap-2 pb-2 mb-2.5 border-b border-border/70">
                  <button type="button" onClick={() => setCollapsedGroups((prev) => ({ ...prev, [groupName]: !prev[groupName] }))} className="flex items-center gap-2 text-left min-w-0">
                    {collapsed ? <ChevronRight className="w-3.5 h-3.5 text-muted-foreground shrink-0" /> : <ChevronDown className="w-3.5 h-3.5 text-muted-foreground shrink-0" />}
                    <span className="text-xs font-semibold text-foreground tracking-tight">{meta.label}</span>
                    <span className="text-[11px] font-mono text-muted-foreground">{items.length}</span>
                    {isDropHighlight && <span className="text-[11px] font-medium text-primary ml-1">{t('connections.dropToMoveGroup')}</span>}
                  </button>
                  <Button variant="ghost" size="xs" onClick={() => openCreateModal(groupName)} title={t('connections.newInGroupTitle', { group: meta.label })} className="opacity-0 group-hover/hdr:opacity-100 transition-opacity">
                    <Plus className="w-3 h-3" />{t('connections.newInGroup')}
                  </Button>
                </div>
                {!collapsed && (items.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-border py-5 text-center text-[11px] text-muted-foreground">{t('connections.emptyGroupHint')}</div>
                ) : (
                  <div className="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 gap-2.5">
                    {items.map((conn) => renderCard(conn, false))}
                  </div>
                ))}
              </section>
            )
          })}
        </div>
      )}

      <ConnectionFormDialog
        open={modalOpen} onOpenChange={setModalOpen} editingConn={editingConn}
        form={form} setForm={setForm} groupSuggestions={groupSuggestions} sshConnections={sshConnections}
        saving={saving} draftTesting={draftTesting} draftTestResult={draftTestResult}
        onTestDraft={() => void handleTestDraft()} onSave={() => void handleSave()}
      />

      <GroupManagerDialog
        open={groupModalOpen} onOpenChange={setGroupModalOpen} existingGroups={existingGroups}
        groupCounts={groupCounts} newGroupName={newGroupName} setNewGroupName={setNewGroupName}
        renamingGroup={renamingGroup} setRenamingGroup={setRenamingGroup} renameValue={renameValue}
        setRenameValue={setRenameValue} groupBusy={groupBusy} onAddGroup={handleAddGroup}
        onRenameGroup={(g) => void handleRenameGroup(g)} onDeleteGroup={(g) => void handleDeleteGroup(g)}
      />

      <Dialog open={Boolean(deletingConn)} onOpenChange={(v) => { if (!v) setDeletingConn(null) }}>
        <DialogContent className="max-w-xs p-0 overflow-hidden">
          <DialogHeader><DialogTitle>{t('connections.deleteDialogTitle')}</DialogTitle></DialogHeader>
          <div className="px-4 py-3 text-xs text-muted-foreground leading-relaxed">
            {t('connections.deleteDialogDescPrefix')} <code className="font-mono text-destructive font-semibold">{deletingConn?.alias}</code> {t('connections.deleteDialogDescSuffix')}
          </div>
          <DialogFooter>
            <Button variant="outline" size="sm" onClick={() => setDeletingConn(null)}>{t('common.cancel')}</Button>
            <Button variant="destructive" size="sm" onClick={handleDelete}>{t('common.confirmDelete')}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {ctxMenu && <ContextMenu x={ctxMenu.x} y={ctxMenu.y} items={ctxMenu.items} onClose={() => setCtxMenu(null)} />}
    </div>
  )
}
