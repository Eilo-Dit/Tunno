import React, { useEffect, useRef } from 'react'
import { ArrowDown, ArrowUp, ArrowUpDown, Download, FileText, Folder, Link2, Loader2 } from 'lucide-react'
import type { FileEntry } from '../../types/api'
import { formatBytes, formatDateTime } from '../../utils/format'
import { useI18n } from '../../i18n'
import type { SortField } from './types'

interface FileTableProps {
  entries: FileEntry[]
  loading: boolean
  error: string
  isReadOnly: boolean
  showPerms: boolean
  selectedPath: string | null
  sortField: SortField
  sortAsc: boolean
  onRetry: () => void
  onSort: (field: SortField) => void
  onSelectEntry: (entry: FileEntry) => void
  onOpenEntry: (entry: FileEntry) => void
  onContextMenu: (e: React.MouseEvent, entry: FileEntry) => void
  onDownload: (entry: FileEntry) => void
}

function formatCompactSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '-'
  if (bytes < 1024) return `${bytes}B`
  const units = ['B', 'K', 'M', 'G', 'T']
  const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / Math.pow(1024, idx)
  return `${val >= 10 ? val.toFixed(0) : val.toFixed(1)}${units[idx]}`
}

function formatCompactDateTime(iso: string): string {
  if (!iso) return '-'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const pad = (n: number) => String(n).padStart(2, '0')
  const mm = pad(d.getMonth() + 1), dd = pad(d.getDate())
  return d.getFullYear() === new Date().getFullYear()
    ? `${mm}-${dd} ${pad(d.getHours())}:${pad(d.getMinutes())}`
    : `${String(d.getFullYear()).slice(-2)}-${mm}-${dd}`
}

const HOVER_BTN = 'h-[20px] w-[20px] inline-flex items-center justify-center rounded bg-[#eae8e2] dark:bg-[#2a2a30] text-[#5c5b57] dark:text-[#c8c8cf] hover:text-indigo-600 dark:hover:text-indigo-400 hover:bg-indigo-500/15'
const SORT_BTN = 'inline-flex items-center gap-0.5 hover:text-[#1d1d1f] dark:hover:text-white whitespace-nowrap'

export const FileTable: React.FC<FileTableProps> = ({
  entries, loading, error, isReadOnly, showPerms, selectedPath, sortField, sortAsc,
  onRetry, onSort, onSelectEntry, onOpenEntry, onContextMenu, onDownload,
}) => {
  const { t } = useI18n()
  const selectedRowRef = useRef<HTMLTableRowElement | null>(null)

  useEffect(() => {
    if (selectedPath) selectedRowRef.current?.scrollIntoView({ block: 'nearest' })
  }, [selectedPath])

  const colCount = showPerms ? 4 : 3
  const renderSortIcon = (field: SortField) =>
    sortField !== field ? <ArrowUpDown className="w-2.5 h-2.5 opacity-40 shrink-0" />
      : sortAsc ? <ArrowUp className="w-2.5 h-2.5 text-indigo-500 shrink-0" />
      : <ArrowDown className="w-2.5 h-2.5 text-indigo-500 shrink-0" />

  return (
    <div className="flex-1 overflow-auto min-h-0">
      {error ? (
        <div className="p-6 text-center text-xs text-rose-500 space-y-2">
          <div>{error}</div>
          <button type="button" onClick={onRetry} className="rounded-lg border border-[#d8d5cd] dark:border-[#34343b] px-3 py-1 text-[#5c5b57] dark:text-[#c8c8cf] hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]">
            {t('common.retry')}
          </button>
        </div>
      ) : (
        <table className="w-full table-fixed text-left border-collapse text-xs">
          <thead className="sticky top-0 z-10 bg-[#eae8e2]/95 dark:bg-[#202024]/95 backdrop-blur border-b border-[#e0ddd6] dark:border-[#2e2e34] text-[10px] text-[#787671] dark:text-[#96969f]">
            <tr className="h-[24px]">
              <th className="pl-2.5 pr-2 font-medium whitespace-nowrap">
                <button type="button" onClick={() => onSort('name')} className="inline-flex items-center gap-1 hover:text-[#1d1d1f] dark:hover:text-white whitespace-nowrap">
                  {t('files.colName')}{renderSortIcon('name')}
                </button>
              </th>
              <th className="px-2 font-medium w-[58px] text-right whitespace-nowrap">
                <button type="button" onClick={() => onSort('size')} className={SORT_BTN}>{t('files.colSize')}{renderSortIcon('size')}</button>
              </th>
              {showPerms && <th className="px-2 font-medium w-[84px] whitespace-nowrap">{t('files.colPerms')}</th>}
              <th className="pl-2 pr-2.5 font-medium w-[88px] text-right whitespace-nowrap">
                <button type="button" onClick={() => onSort('mod_time')} className={SORT_BTN}>{t('files.colModTime')}{renderSortIcon('mod_time')}</button>
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100/80 dark:divide-[#2a2a30]/50">
            {loading && entries.length === 0 ? (
              <tr><td colSpan={colCount} className="py-10 text-center text-[#94928c] whitespace-nowrap"><Loader2 className="w-3.5 h-3.5 animate-spin inline mr-1.5" />{t('files.loadingDir')}</td></tr>
            ) : entries.length === 0 ? (
              <tr><td colSpan={colCount} className="py-10 text-center text-[#94928c] whitespace-nowrap">{t('files.emptyDir')}{!isReadOnly ? t('files.emptyDirDropHint') : ''}</td></tr>
            ) : (
              entries.map((entry) => {
                const isSelected = selectedPath === entry.path
                const exactSize = entry.is_dir ? '-' : `${formatBytes(entry.size)} (${entry.size.toLocaleString()} B)`
                return (
                  <tr
                    key={entry.path}
                    ref={isSelected ? selectedRowRef : undefined}
                    onClick={() => onSelectEntry(entry)}
                    onDoubleClick={() => onOpenEntry(entry)}
                    onContextMenu={(e) => { onSelectEntry(entry); onContextMenu(e, entry) }}
                    className={`group h-[26px] cursor-default transition-colors ${isSelected ? 'bg-indigo-500/15 dark:bg-indigo-500/20' : 'hover:bg-indigo-500/5 dark:hover:bg-indigo-500/10'}`}
                  >
                    <td title={entry.name} className="pl-2.5 pr-2 font-mono text-[11px] whitespace-nowrap overflow-hidden">
                      <div className="flex items-center gap-1.5 min-w-0">
                        {entry.is_dir ? <Folder className="w-3.5 h-3.5 text-amber-500 shrink-0" />
                          : entry.is_symlink ? <Link2 className="w-3.5 h-3.5 text-cyan-400 shrink-0" />
                          : <FileText className="w-3.5 h-3.5 text-[#94928c] shrink-0" />}
                        <span className="truncate text-slate-800 dark:text-[#dcdce1]">{entry.name}</span>
                      </div>
                    </td>
                    <td title={exactSize} className="px-2 text-right font-mono text-[11px] text-[#787671] dark:text-[#96969f] whitespace-nowrap">
                      {entry.is_dir ? '-' : formatCompactSize(entry.size)}
                    </td>
                    {showPerms && (
                      <td title={entry.mode} className="px-2 font-mono text-[10px] text-[#787671] dark:text-[#96969f] whitespace-nowrap">{entry.mode}</td>
                    )}
                    <td title={formatDateTime(entry.mod_time)} className="relative pl-2 pr-2.5 text-right font-mono text-[11px] text-[#787671] dark:text-[#96969f] whitespace-nowrap">
                      <span className={!entry.is_dir ? 'group-hover:opacity-0 transition-opacity' : undefined}>{formatCompactDateTime(entry.mod_time)}</span>
                      {!entry.is_dir && (
                        <div className="absolute inset-y-0 right-1.5 flex items-center gap-0.5 opacity-0 group-hover:opacity-100 pointer-events-none group-hover:pointer-events-auto transition-opacity" onClick={(e) => e.stopPropagation()} onDoubleClick={(e) => e.stopPropagation()}>
                          <button type="button" onClick={() => onOpenEntry(entry)} title={isReadOnly ? t('files.ctxPreview') : t('files.ctxPreviewEdit')} className={HOVER_BTN}><FileText className="w-3 h-3" /></button>
                          <button type="button" onClick={() => onDownload(entry)} title={t('files.download')} className={HOVER_BTN}><Download className="w-3 h-3" /></button>
                        </div>
                      )}
                    </td>
                  </tr>
                )
              })
            )}
          </tbody>
        </table>
      )}
    </div>
  )
}
