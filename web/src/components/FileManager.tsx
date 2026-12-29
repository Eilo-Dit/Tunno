import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowUp, RefreshCw, Upload, FolderPlus, FilePlus2, Search, Eye, EyeOff,
  Star, Lock, ChevronRight, Loader2, X, Folder, Menu,
} from 'lucide-react'
import { api, ApiError, buildFileDownloadUrl } from '../api/client'
import type { Connection, FileEntry } from '../types/api'
import { copyToClipboard, formatBytes, formatDateTime, joinRemotePath } from '../utils/format'
import { useI18n } from '../i18n'
import { useToast } from './Toast'
import { FileEditorDialog } from './files/FileEditorDialog'
import { FileActionDialogs } from './files/FileActionDialogs'
import { FileContextMenu } from './files/FileContextMenu'
import { FileTable } from './files/FileTable'
import type { FileContextMenuState, FileEditorState, PromptModalState, SortField } from './files/types'

interface FileManagerProps {
  connection: Connection
  compact?: boolean
  initialPath?: string
  onPathChange?: (path: string) => void
}

const DEFAULT_BOOKMARKS = ['/', '/tmp']
const PERMS_MIN_WIDTH = 560
const ICON_BTN = 'h-6 w-6 inline-flex items-center justify-center rounded border border-[#e0ddd6] dark:border-[#2e2e34] text-[#5c5b57] dark:text-[#c8c8cf] hover:bg-slate-200/70 dark:hover:bg-[#2a2a30] disabled:opacity-35 shrink-0'
const ACTION_BTN = 'h-6 w-6 inline-flex items-center justify-center rounded border border-[#e0ddd6] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#19191c] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30] text-[#5c5b57] dark:text-[#c8c8cf]'

function loadBookmarks(connId: string): string[] {
  try {
    const raw = localStorage.getItem(`tunno_bm_${connId}`)
    if (raw !== null) {
      const parsed = JSON.parse(raw)
      if (Array.isArray(parsed)) return parsed
    }
  } catch { /* ignore */ }
  return DEFAULT_BOOKMARKS
}

function saveBookmarks(connId: string, next: string[]): void {
  try { localStorage.setItem(`tunno_bm_${connId}`, JSON.stringify(next)) } catch { /* ignore */ }
}

function modeStringToOctal(mode?: string): string {
  if (!mode) return '0644'
  const s = mode.trim()
  if (/^[0-7]{3,4}$/.test(s)) return s.length === 3 ? `0${s}` : s
  if (s.length < 9) return '0644'
  const prefix = s.slice(0, -9)
  const rwx = s.slice(-9)
  if (!/^[r-][w-][xsStT-][r-][w-][xsStT-][r-][w-][xtT-]$/.test(rwx)) return '0644'
  let special = 0
  if (prefix.includes('u') || rwx[2] === 's' || rwx[2] === 'S') special |= 4
  if (prefix.includes('g') || rwx[5] === 's' || rwx[5] === 'S') special |= 2
  if (prefix.includes('t') || rwx[8] === 't' || rwx[8] === 'T') special |= 1
  const triad = (i: number) =>
    (rwx[i] === 'r' ? 4 : 0) + (rwx[i + 1] === 'w' ? 2 : 0) + (rwx[i + 2] === 'x' || rwx[i + 2] === 's' || rwx[i + 2] === 't' ? 1 : 0)
  return `${special}${triad(0)}${triad(3)}${triad(6)}`
}

export const FileManager: React.FC<FileManagerProps> = ({ connection, initialPath, onPathChange }) => {
  const toast = useToast()
  const { t } = useI18n()
  const isReadOnly = connection.access_mode === 'read-only'
  const rootRef = useRef<HTMLDivElement | null>(null)
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const searchInputRef = useRef<HTMLInputElement | null>(null)
  const starMenuRef = useRef<HTMLDivElement | null>(null)
  const onPathChangeRef = useRef(onPathChange)
  onPathChangeRef.current = onPathChange
  const startPath = initialPath?.trim() || '/'

  const [containerWidth, setContainerWidth] = useState(0)
  const [currentPath, setCurrentPath] = useState(startPath)
  const [pathInput, setPathInput] = useState(startPath)
  const [editingPath, setEditingPath] = useState(false)
  const [entries, setEntries] = useState<FileEntry[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [selectedPath, setSelectedPath] = useState<string | null>(null)

  const [searchOpen, setSearchOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [showHidden, setShowHidden] = useState(false)
  const [sortField, setSortField] = useState<SortField>('name')
  const [sortAsc, setSortAsc] = useState(true)

  const [starMenuOpen, setStarMenuOpen] = useState(false)
  const [bookmarks, setBookmarks] = useState<string[]>(() => loadBookmarks(connection.id))
  const [dragging, setDragging] = useState(false)
  const [uploadProgress, setUploadProgress] = useState<number | null>(null)
  const [ctxMenu, setCtxMenu] = useState<FileContextMenuState | null>(null)
  const [editorState, setEditorState] = useState<FileEditorState | null>(null)
  const [promptModal, setPromptModal] = useState<PromptModalState | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<FileEntry | null>(null)

  useEffect(() => {
    const el = rootRef.current
    if (!el) return
    setContainerWidth(el.getBoundingClientRect().width)
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver((items) => { for (const item of items) setContainerWidth(item.contentRect.width) })
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  useEffect(() => {
    setBookmarks(loadBookmarks(connection.id))
    setCurrentPath(startPath); setPathInput(startPath); setSelectedPath(null)
    setSearch(''); setSearchOpen(false); setStarMenuOpen(false)
    onPathChangeRef.current?.(startPath)
  }, [connection.id, startPath])

  const loadDir = useCallback(async (targetPath: string) => {
    setLoading(true); setError('')
    try {
      const res = await api.listFiles(connection.id, targetPath)
      const resolved = res.path || targetPath
      setCurrentPath(resolved); setPathInput(resolved)
      onPathChangeRef.current?.(resolved)
      setEntries(res.entries || []); setSelectedPath(null)
    } catch (err) {
      const msg = err instanceof ApiError ? err.message : t('files.loadDirFailed')
      setError(msg)
      if (!(err instanceof ApiError && err.status === 423)) toast.error(msg)
    } finally { setLoading(false) }
  }, [connection.id, toast, t])

  useEffect(() => { loadDir(startPath) /* eslint-disable-next-line react-hooks/exhaustive-deps */ }, [connection.id, startPath])

  useEffect(() => {
    const onGlobalClick = (e: MouseEvent) => {
      setCtxMenu(null)
      if (starMenuRef.current && !starMenuRef.current.contains(e.target as Node)) setStarMenuOpen(false)
    }
    window.addEventListener('click', onGlobalClick)
    return () => window.removeEventListener('click', onGlobalClick)
  }, [])

  useEffect(() => { if (searchOpen) requestAnimationFrame(() => searchInputRef.current?.focus()) }, [searchOpen])

  const navigateTo = useCallback((nextPath: string) => {
    setEditingPath(false); setStarMenuOpen(false)
    loadDir(nextPath.trim() || '/')
  }, [loadDir])

  const navigateUp = useCallback(() => {
    if (currentPath === '/' || !currentPath) return
    const parts = currentPath.replace(/\/+$/, '').split('/').filter(Boolean)
    parts.pop()
    navigateTo('/' + parts.join('/'))
  }, [currentPath, navigateTo])

  const toggleBookmark = (targetPath: string = currentPath) => {
    setBookmarks((prev) => {
      const next = prev.includes(targetPath) ? prev.filter((p) => p !== targetPath) : [...prev, targetPath]
      saveBookmarks(connection.id, next)
      return next
    })
  }

  const handleSort = (field: SortField) => {
    if (sortField === field) setSortAsc((a) => !a)
    else { setSortField(field); setSortAsc(true) }
  }

  const filteredEntries = useMemo(() => {
    const q = search.trim().toLowerCase()
    return entries
      .filter((e) => (showHidden || !e.name.startsWith('.')) && (!q || e.name.toLowerCase().includes(q)))
      .sort((a, b) => {
        if (a.is_dir !== b.is_dir) return a.is_dir ? -1 : 1
        const cmp = sortField === 'name' ? a.name.localeCompare(b.name)
          : sortField === 'size' ? a.size - b.size
          : new Date(a.mod_time).getTime() - new Date(b.mod_time).getTime()
        return sortAsc ? cmp : -cmp
      })
  }, [entries, search, showHidden, sortField, sortAsc])

  const selectedEntry = useMemo(() => filteredEntries.find((e) => e.path === selectedPath) ?? null, [filteredEntries, selectedPath])

  const breadcrumbs = useMemo(() => {
    const items: Array<{ label: string; path: string }> = [{ label: '/', path: '/' }]
    let acc = ''
    for (const part of currentPath.split('/').filter(Boolean)) { acc += '/' + part; items.push({ label: part, path: acc }) }
    return items
  }, [currentPath])

  const visibleBookmarks = useMemo(() => {
    if (bookmarks.length === 0) return []
    const available = Math.max(0, (containerWidth > 0 ? containerWidth : 360) - 66)
    const result: string[] = []
    let used = 0
    for (let i = 0; i < bookmarks.length; i++) {
      const bm = bookmarks[i]
      const chipWidth = Math.min(124, Math.ceil(Math.min(bm.length, 16) * 6.2 + 28))
      const gap = i > 0 ? 4 : 0
      if (used + gap + chipWidth > available) { if (i === 0 && available >= 48) result.push(bm); break }
      used += gap + chipWidth
      result.push(bm)
    }
    return result
  }, [bookmarks, containerWidth])

  const overflowBookmarkCount = bookmarks.length - visibleBookmarks.length

  const handleUploadFiles = async (files: FileList | File[]) => {
    if (isReadOnly) { toast.error(t('files.readOnlyUploadBlocked')); return }
    const arr = Array.from(files)
    if (arr.length === 0) return
    setUploadProgress(1)
    try {
      const res = await api.uploadFiles(connection.id, currentPath, arr, setUploadProgress)
      toast.success(t('files.uploadSuccess', { count: res.uploaded?.length || arr.length }))
      await loadDir(currentPath)
    } catch (err) { toast.error(err instanceof ApiError ? err.message : t('files.uploadFailed')) }
    finally { setUploadProgress(null) }
  }

  const handleDrop = (e: React.DragEvent) => {
    e.preventDefault(); setDragging(false)
    if (isReadOnly) { toast.error(t('files.readOnlyUploadBlocked')); return }
    if (e.dataTransfer.files?.length) handleUploadFiles(e.dataTransfer.files)
  }

  const handleDownload = (entry: FileEntry) => {
    const a = document.createElement('a')
    a.href = buildFileDownloadUrl(connection.id, entry.path)
    a.download = entry.name
    document.body.appendChild(a); a.click(); document.body.removeChild(a)
  }

  const openPreviewOrEdit = useCallback(async (entry: FileEntry) => {
    if (entry.is_dir) { navigateTo(entry.path); return }
    setEditorState({ path: entry.path, content: '', original: '', size: entry.size, loading: true, saving: false })
    try {
      const res = await api.readFileContent(connection.id, entry.path)
      setEditorState({ path: res.path, content: res.content, original: res.content, size: res.size, loading: false, saving: false })
    } catch (err) {
      if (err instanceof ApiError && err.status === 413) {
        setEditorState({ path: entry.path, content: '', original: '', size: entry.size, loading: false, saving: false, tooLarge: true })
      } else {
        setEditorState(null)
        toast.error(err instanceof ApiError ? err.message : t('files.readFileFailed'))
      }
    }
  }, [connection.id, navigateTo, toast, t])

  const handleSaveEditor = async () => {
    if (!editorState || isReadOnly) return
    setEditorState((s) => (s ? { ...s, saving: true } : s))
    try {
      await api.writeFileContent(connection.id, editorState.path, editorState.content)
      toast.success(t('files.fileSaved'))
      setEditorState((s) => (s ? { ...s, original: s.content, saving: false } : s))
      await loadDir(currentPath)
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t('files.saveFileFailed'))
      setEditorState((s) => (s ? { ...s, saving: false } : s))
    }
  }

  const handlePromptSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!promptModal || isReadOnly) return
    const val = promptModal.value.trim()
    if (!val) return
    try {
      if (promptModal.kind === 'mkdir') {
        await api.mkdir(connection.id, joinRemotePath(currentPath, val))
        toast.success(t('files.mkdirSuccess', { name: val }))
      } else if (promptModal.kind === 'newfile') {
        await api.writeFileContent(connection.id, joinRemotePath(currentPath, val), '')
        toast.success(t('files.newFileSuccess', { name: val }))
      } else if (promptModal.kind === 'rename' && promptModal.entry) {
        const parent = promptModal.entry.path.replace(/\/[^/]+$/, '') || '/'
        await api.renameFile(connection.id, promptModal.entry.path, val.startsWith('/') ? val : joinRemotePath(parent, val))
        toast.success(t('files.renameSuccess'))
      } else if (promptModal.kind === 'chmod' && promptModal.entry) {
        await api.chmodFile(connection.id, promptModal.entry.path, val)
        toast.success(t('files.chmodSuccess', { mode: val }))
      }
      setPromptModal(null)
      await loadDir(currentPath)
    } catch (err) { toast.error(err instanceof ApiError ? err.message : t('files.opFailed')) }
  }

  const handleConfirmDelete = async () => {
    if (!deleteTarget || isReadOnly) return
    try {
      await api.deleteFile(connection.id, deleteTarget.path)
      toast.success(t('files.deleteSuccess', { name: deleteTarget.name }))
      setDeleteTarget(null)
      await loadDir(currentPath)
    } catch (err) { toast.error(err instanceof ApiError ? err.message : t('files.deleteFailed')) }
  }

  const handleKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (editorState || promptModal || deleteTarget) return
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'f') {
      e.preventDefault(); setSearchOpen(true); requestAnimationFrame(() => searchInputRef.current?.focus()); return
    }
    const target = e.target as HTMLElement | null
    const isTyping = Boolean(target && (['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName) || target.isContentEditable))
    if (e.key === 'Escape') {
      if (starMenuOpen) { setStarMenuOpen(false); return }
      if (ctxMenu) { setCtxMenu(null); return }
      if (searchOpen) { setSearch(''); setSearchOpen(false); rootRef.current?.focus(); return }
    }
    if (isTyping) return
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      if (!filteredEntries.length) return
      e.preventDefault()
      const idx = filteredEntries.findIndex((item) => item.path === selectedPath)
      const nextIdx = e.key === 'ArrowDown'
        ? (idx < 0 ? 0 : Math.min(idx + 1, filteredEntries.length - 1))
        : (idx < 0 ? filteredEntries.length - 1 : Math.max(idx - 1, 0))
      setSelectedPath(filteredEntries[nextIdx].path)
    } else if (e.key === 'Enter' && selectedEntry) {
      e.preventDefault(); openPreviewOrEdit(selectedEntry)
    } else if (e.key === 'Backspace' && currentPath !== '/') {
      e.preventDefault(); navigateUp()
    }
  }

  const isBookmarked = bookmarks.includes(currentPath)
  const showPerms = containerWidth >= PERMS_MIN_WIDTH

  return (
    <div
      ref={rootRef} tabIndex={0} onKeyDown={handleKeyDown}
      className="relative flex flex-col h-full bg-[#faf9f6] dark:bg-[#1b1b1e] overflow-hidden select-none outline-none"
      onDragOver={(e) => { e.preventDefault(); if (!isReadOnly) setDragging(true) }}
      onDragLeave={(e) => { if (e.currentTarget === e.target) setDragging(false) }}
      onDrop={handleDrop}
    >
      {dragging && !isReadOnly && (
        <div className="absolute inset-0 z-40 flex flex-col items-center justify-center bg-indigo-950/80 backdrop-blur-sm border-2 border-dashed border-indigo-400 text-indigo-100" onDragLeave={() => setDragging(false)}>
          <Upload className="w-10 h-10 mb-2 text-indigo-300" />
          <div className="text-sm font-medium">{t('files.dropOverlayTitle')} <code className="font-mono">{currentPath}</code></div>
          <div className="text-xs text-indigo-300 mt-1">{t('files.dropOverlaySubtitle')}</div>
        </div>
      )}

      {/* Single-row 32px toolbar */}
      <div className="h-8 flex items-center gap-1 px-1.5 border-b border-[#e0ddd6] dark:border-[#2e2e34] bg-[#ebe9e4]/90 dark:bg-[#202024] shrink-0">
        <button type="button" onClick={navigateUp} disabled={currentPath === '/'} title={t('files.parentDirTitle')} className={ICON_BTN}>
          <ArrowUp className="w-3.5 h-3.5" />
        </button>
        <button type="button" onClick={() => loadDir(currentPath)} title={t('files.refreshDirTitle')} className={ICON_BTN}>
          <RefreshCw className={`w-3 h-3 ${loading ? 'animate-spin' : ''}`} />
        </button>

        <div className="min-w-0 flex-1 h-6">
          {editingPath ? (
            <form onSubmit={(e) => { e.preventDefault(); navigateTo(pathInput) }} className="h-full">
              <input
                type="text" autoFocus value={pathInput} onChange={(e) => setPathInput(e.target.value)}
                onBlur={() => { setEditingPath(false); setPathInput(currentPath) }}
                onKeyDown={(e) => { if (e.key === 'Escape') { e.stopPropagation(); setEditingPath(false); setPathInput(currentPath) } }}
                className="w-full h-full rounded border border-indigo-500 bg-[#faf9f6] dark:bg-[#19191c] px-2 text-[11px] font-mono text-[#1d1d1f] dark:text-[#ececef] focus:outline-none"
              />
            </form>
          ) : (
            <div
              onClick={() => { setPathInput(currentPath); setEditingPath(true) }} title={t('files.clickEditPathTitle')}
              className="h-full flex items-center gap-0.5 rounded border border-[#e0ddd6] dark:border-[#2e2e34] bg-[#faf9f6] dark:bg-[#161618] px-1.5 text-[11px] font-mono overflow-x-auto whitespace-nowrap cursor-text"
            >
              {breadcrumbs.map((b, idx) => (
                <React.Fragment key={b.path}>
                  {idx > 0 && <ChevronRight className="w-2.5 h-2.5 text-[#94928c] shrink-0" />}
                  <button type="button" onClick={(e) => { e.stopPropagation(); navigateTo(b.path) }} className="px-1 rounded hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30] text-[#3f3e3b] dark:text-[#dcdce1] shrink-0 leading-tight">
                    {b.label}
                  </button>
                </React.Fragment>
              ))}
            </div>
          )}
        </div>

        <div className="flex items-center gap-0.5 shrink-0">
          <button
            type="button" onClick={() => toggleBookmark()}
            title={isBookmarked ? t('files.removeBookmarkTitle') : t('files.addBookmarkTitle')}
            className={`h-6 w-6 inline-flex items-center justify-center rounded border transition-colors ${isBookmarked ? 'border-amber-500/40 bg-amber-500/10 text-amber-500' : 'border-[#e0ddd6] dark:border-[#2e2e34] text-[#787671] dark:text-[#96969f] hover:text-amber-500 hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]'}`}
          >
            <Star className={`w-3.5 h-3.5 ${isBookmarked ? 'fill-current' : ''}`} />
          </button>

          <button
            type="button"
            onClick={() => { if (searchOpen) { setSearch(''); setSearchOpen(false) } else setSearchOpen(true) }}
            title={`${t('files.filterPlaceholder')} (⌘F)`}
            className={`h-6 w-6 inline-flex items-center justify-center rounded border transition-colors ${searchOpen || search ? 'border-indigo-500/40 bg-indigo-500/10 text-indigo-600 dark:text-indigo-400' : 'border-[#e0ddd6] dark:border-[#2e2e34] text-[#787671] dark:text-[#96969f] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]'}`}
          >
            <Search className="w-3 h-3" />
          </button>

          {isReadOnly ? (
            <span title={t('files.readOnlyBadge')} className="h-6 w-6 inline-flex items-center justify-center rounded border border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400">
              <Lock className="w-3 h-3" />
            </span>
          ) : (
            <>
              <input ref={fileInputRef} type="file" multiple className="hidden" onChange={(e) => { if (e.target.files) handleUploadFiles(e.target.files); e.target.value = '' }} />
              <button type="button" onClick={() => fileInputRef.current?.click()} title={t('files.upload')} className="h-6 w-6 inline-flex items-center justify-center rounded bg-indigo-600 hover:bg-indigo-500 text-white transition-colors">
                <Upload className="w-3 h-3" />
              </button>
              <button type="button" onClick={() => setPromptModal({ kind: 'mkdir', title: t('files.newFolderTitle'), label: t('files.newFolderLabel'), value: '' })} title={t('files.newFolderTitle')} className={ACTION_BTN}>
                <FolderPlus className="w-3.5 h-3.5" />
              </button>
              <button type="button" onClick={() => setPromptModal({ kind: 'newfile', title: t('files.newFileTitle'), label: t('files.newFileLabel'), value: '' })} title={t('files.newFileTooltip')} className={ACTION_BTN}>
                <FilePlus2 className="w-3.5 h-3.5" />
              </button>
            </>
          )}

          <button
            type="button" onClick={() => setShowHidden((v) => !v)}
            title={showHidden ? t('files.hideHiddenTitle') : t('files.showHiddenTitle')}
            className={`h-6 w-6 inline-flex items-center justify-center rounded border transition-colors ${showHidden ? 'border-indigo-500/40 bg-indigo-500/10 text-indigo-600 dark:text-indigo-400' : 'border-[#e0ddd6] dark:border-[#2e2e34] text-[#787671] dark:text-[#96969f] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]'}`}
          >
            {showHidden ? <Eye className="w-3.5 h-3.5" /> : <EyeOff className="w-3.5 h-3.5" />}
          </button>
        </div>
      </div>

      {/* 26px Bookmarks bar */}
      <div className="h-[26px] flex items-center gap-1.5 px-1.5 border-b border-[#e0ddd6] dark:border-[#2e2e34] bg-[#f3f1ec] dark:bg-[#1c1c20] shrink-0">
        <div ref={starMenuRef} className="relative shrink-0">
          <button
            type="button" onClick={(e) => { e.stopPropagation(); setStarMenuOpen((v) => !v) }} title={t('files.bookmarksLabel')}
            className={`h-[19px] inline-flex items-center justify-center gap-1 px-1.5 rounded border transition-colors ${starMenuOpen ? 'border-amber-500/40 bg-amber-500/10 text-amber-500' : 'border-[#e0ddd6] dark:border-[#2e2e34] bg-[#faf9f6] dark:bg-[#232328] text-[#787671] dark:text-[#96969f] hover:text-[#1d1d1f] dark:hover:text-[#ececef] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]'}`}
          >
            <Menu className="w-3 h-3 shrink-0" />
            {overflowBookmarkCount > 0 && <span className="text-[10px] font-mono leading-none">+{overflowBookmarkCount}</span>}
          </button>

          {starMenuOpen && (
            <div onClick={(e) => e.stopPropagation()} className="absolute left-0 top-full mt-1 z-40 w-56 rounded-lg border border-[#e0ddd6] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#242429] shadow-xl py-1 text-[11px]">
              <button type="button" onClick={() => toggleBookmark(currentPath)} className="w-full flex items-center gap-2 px-2.5 py-1.5 text-left hover:bg-indigo-500/10 text-[#1d1d1f] dark:text-[#ececef]">
                <Star className={`w-3.5 h-3.5 shrink-0 ${isBookmarked ? 'text-amber-500 fill-current' : 'text-[#94928c]'}`} />
                <span className="truncate flex-1">{isBookmarked ? t('files.removeBookmarkTitle') : t('files.addBookmarkTitle')}</span>
              </button>
              <div className="my-1 border-t border-[#e0ddd6] dark:border-[#2e2e34]" />
              <div className="px-2.5 py-0.5 text-[10px] text-[#94928c]">{t('files.bookmarksLabel')}</div>
              <div className="max-h-48 overflow-y-auto">
                {bookmarks.length === 0 ? (
                  <div className="px-2.5 py-2 text-[10px] text-[#94928c] text-center">{t('common.empty')}</div>
                ) : (
                  bookmarks.map((bm) => (
                    <div key={bm} className={`group flex items-center gap-1.5 px-2.5 py-1 hover:bg-indigo-500/10 ${currentPath === bm ? 'bg-indigo-500/10 text-indigo-600 dark:text-indigo-400 font-medium' : 'text-[#3f3e3b] dark:text-[#dcdce1]'}`}>
                      <button type="button" onClick={() => navigateTo(bm)} title={bm} className="flex-1 min-w-0 flex items-center gap-1.5 text-left font-mono">
                        <Folder className="w-3 h-3 text-amber-500 shrink-0" /><span className="truncate">{bm}</span>
                      </button>
                      <button type="button" onClick={(e) => { e.stopPropagation(); toggleBookmark(bm) }} title={t('files.removeBookmarkTitle')} className="opacity-0 group-hover:opacity-100 p-0.5 rounded text-[#94928c] hover:text-rose-500">
                        <X className="w-3 h-3" />
                      </button>
                    </div>
                  ))
                )}
              </div>
            </div>
          )}
        </div>

        <div className="flex-1 min-w-0 flex items-center gap-1 overflow-hidden">
          {visibleBookmarks.map((bm) => (
            <button
              key={bm} type="button" onClick={() => navigateTo(bm)} title={bm}
              className={`h-[19px] max-w-[124px] inline-flex items-center gap-1 px-1.5 rounded border text-[10px] font-mono leading-none whitespace-nowrap shrink-0 transition-colors ${currentPath === bm ? 'border-indigo-500/40 bg-indigo-500/15 text-indigo-600 dark:text-indigo-400 font-medium' : 'border-amber-500/25 bg-amber-500/[0.06] text-[#4a4843] dark:text-[#d4d4da] hover:border-amber-500/45 hover:bg-amber-500/12'}`}
            >
              <Star className="w-2.5 h-2.5 text-amber-500 fill-current shrink-0" /><span className="truncate">{bm}</span>
            </button>
          ))}
        </div>
      </div>

      {searchOpen && (
        <div className="h-[26px] flex items-center gap-1.5 px-2 border-b border-[#e0ddd6] dark:border-[#2e2e34]/80 bg-[#ebe9e4]/65 dark:bg-[#161618]/80 shrink-0">
          <Search className="w-3 h-3 text-[#94928c] shrink-0" />
          <input
            ref={searchInputRef} type="text" value={search} onChange={(e) => setSearch(e.target.value)}
            onKeyDown={(e) => { if (e.key === 'Escape') { e.stopPropagation(); setSearch(''); setSearchOpen(false); rootRef.current?.focus() } }}
            placeholder={t('files.filterPlaceholder')}
            className="flex-1 min-w-0 bg-transparent text-[11px] font-mono text-slate-800 dark:text-[#dcdce1] placeholder:text-[#94928c] focus:outline-none"
          />
          <span className="text-[10px] font-mono text-[#94928c] whitespace-nowrap shrink-0">{filteredEntries.length}/{entries.length}</span>
          <button type="button" onClick={() => { setSearch(''); setSearchOpen(false); rootRef.current?.focus() }} className="p-0.5 rounded text-[#94928c] hover:text-[#1d1d1f] dark:hover:text-white">
            <X className="w-3 h-3" />
          </button>
        </div>
      )}

      {uploadProgress !== null && (
        <div className="px-2 py-1 bg-indigo-500/10 border-b border-indigo-500/20 flex items-center gap-2 text-[11px] text-indigo-500 shrink-0">
          <Loader2 className="w-3 h-3 animate-spin shrink-0" />
          <div className="flex-1 h-1 rounded-full bg-indigo-500/20 overflow-hidden">
            <div className="h-full bg-indigo-500 transition-all duration-150" style={{ width: `${uploadProgress}%` }} />
          </div>
          <span className="font-mono">{uploadProgress}%</span>
        </div>
      )}

      <FileTable
        entries={filteredEntries} loading={loading} error={error} isReadOnly={isReadOnly} showPerms={showPerms}
        selectedPath={selectedPath} sortField={sortField} sortAsc={sortAsc}
        onRetry={() => loadDir(currentPath)} onSort={handleSort} onSelectEntry={(e) => setSelectedPath(e.path)}
        onOpenEntry={openPreviewOrEdit}
        onContextMenu={(e, entry) => { e.preventDefault(); setCtxMenu({ x: e.clientX, y: e.clientY, entry }) }}
        onDownload={handleDownload}
      />

      <div className="h-[22px] flex items-center justify-between gap-2 px-2 border-t border-[#e0ddd6] dark:border-[#2e2e34] bg-[#ebe9e4]/85 dark:bg-[#202024] text-[10px] leading-none text-[#787671] dark:text-[#96969f] shrink-0 overflow-hidden">
        <span className="whitespace-nowrap shrink-0">{t('files.totalItems', { count: filteredEntries.length })}</span>
        {selectedEntry ? (
          <div className="min-w-0 flex items-center gap-2 font-mono whitespace-nowrap truncate">
            {selectedEntry.mode && <span className="shrink-0">{selectedEntry.mode} ({modeStringToOctal(selectedEntry.mode)})</span>}
            {!selectedEntry.is_dir && (
              <span className="shrink-0">
                {selectedEntry.size < 1024 ? `${selectedEntry.size} B` : `${formatBytes(selectedEntry.size)} (${selectedEntry.size.toLocaleString()} B)`}
              </span>
            )}
            <span className="truncate">{formatDateTime(selectedEntry.mod_time)}</span>
          </div>
        ) : (
          <span className="truncate">{isReadOnly ? t('files.footerReadOnly') : t('files.footerReadWrite')}</span>
        )}
      </div>

      <FileContextMenu
        ctxMenu={ctxMenu} isReadOnly={isReadOnly} isSsh={connection.type === 'ssh'}
        onClose={() => setCtxMenu(null)} onPreviewOrEdit={openPreviewOrEdit} onDownload={handleDownload}
        onCopyAbsPath={async (path) => { await copyToClipboard(path); toast.success(t('files.copiedAbsPath')) }}
        onRename={(entry) => setPromptModal({ kind: 'rename', title: t('files.rename'), label: t('files.renameLabel'), value: entry.name, entry })}
        onChmod={(entry) => setPromptModal({ kind: 'chmod', title: t('files.chmodTitle', { name: entry.name }), label: t('files.chmodLabel'), value: modeStringToOctal(entry.mode), entry })}
        onDelete={setDeleteTarget}
      />

      <FileEditorDialog
        editorState={editorState} connectionId={connection.id} isReadOnly={isReadOnly}
        onChangeContent={(content) => setEditorState((s) => (s ? { ...s, content } : s))}
        onSave={handleSaveEditor} onClose={() => setEditorState(null)}
      />

      <FileActionDialogs
        promptModal={promptModal}
        onChangePromptValue={(value) => setPromptModal((prev) => (prev ? { ...prev, value } : prev))}
        onSubmitPrompt={handlePromptSubmit} onClosePrompt={() => setPromptModal(null)}
        deleteTarget={deleteTarget} onConfirmDelete={handleConfirmDelete} onCloseDelete={() => setDeleteTarget(null)}
      />
    </div>
  )
}
