import React from 'react'
import {
  AlertCircle, ArrowUpRight, CheckCircle2, Copy, Files, Folder, GitBranch, Globe,
  Loader2, Pencil, PlugZap, ShieldAlert, ShieldCheck, Trash2,
} from 'lucide-react'
import type { Connection, TestConnectionResponse } from '../../types/api'
import { getGroupMeta, getPresetMeta } from '../../utils/format'
import { useI18n } from '../../i18n'
import { ConnectionIcon } from '../ConnectionIcon'
import type { ContextMenuItem } from '../ContextMenu'
import { getEnterActionMeta, type ProxyMode } from './types'

export interface ConnectionCardProps {
  conn: Connection; showGroupBadge: boolean; existingGroups: string[]; testRes?: TestConnectionResponse
  isTesting: boolean; isTogglingMode: boolean; isDragging: boolean; isDragTarget: boolean
  onDragStart: () => void; onDragOver: (e: React.DragEvent) => void; onDragLeave: () => void; onDrop: () => void; onDragEnd: () => void
  onOpenWorkbench: (conn: Connection) => void; onTest: (conn: Connection) => void; onEdit: (conn: Connection) => void
  onClone: (conn: Connection) => void; onCopyAlias: (alias: string, append: boolean) => void; onToggleAccessMode: (conn: Connection) => void
  onMoveToGroup: (conn: Connection, targetGroup: string) => void; onRequestDelete: (conn: Connection) => void
  onOpenContextMenu: (x: number, y: number, items: ContextMenuItem[]) => void
}

export const ConnectionCard: React.FC<ConnectionCardProps> = ({
  conn, showGroupBadge, existingGroups, testRes, isTesting, isTogglingMode, isDragging, isDragTarget,
  onDragStart, onDragOver, onDragLeave, onDrop, onDragEnd, onOpenWorkbench, onTest, onEdit,
  onClone, onCopyAlias, onToggleAccessMode, onMoveToGroup, onRequestDelete, onOpenContextMenu,
}) => {
  const { t } = useI18n()
  const presetMeta = getPresetMeta(conn)
  const groupMeta = getGroupMeta(conn.env)
  const enterMeta = getEnterActionMeta(conn.type, t)
  const isReadOnly = conn.access_mode === 'read-only'
  const proxyMode: ProxyMode = (conn.options?.proxy_mode as ProxyMode | undefined) ||
    (conn.options?.use_proxy === true ? 'custom' : conn.options?.use_proxy === false ? 'direct' : 'inherit')

  const handleContextMenu = (e: React.MouseEvent) => {
    e.preventDefault()
    const otherGroups = existingGroups.filter((g) => g !== ((conn.env || '').trim() || '默认'))
    const items: ContextMenuItem[] = [
      { label: enterMeta.label, icon: enterMeta.icon, shortcut: t('workbench.doubleClickShortcut'), onClick: () => onOpenWorkbench(conn) },
      { label: t('connections.testConnectivity'), icon: <PlugZap className="w-3.5 h-3.5" />, onClick: () => onTest(conn) },
      { divider: true },
      { label: t('connections.editConnection'), icon: <Pencil className="w-3.5 h-3.5" />, onClick: () => onEdit(conn) },
      { label: t('connections.cloneConnection'), icon: <Files className="w-3.5 h-3.5" />, onClick: () => onClone(conn) },
      {
        label: t('connections.copyAlias', { alias: conn.alias }),
        icon: <Copy className="w-3.5 h-3.5" />,
        onClick: () => onCopyAlias(conn.alias, false),
      },
      {
        label: isReadOnly ? t('connections.switchToReadWrite') : t('connections.switchToReadOnly'),
        icon: isReadOnly ? <ShieldAlert className="w-3.5 h-3.5" /> : <ShieldCheck className="w-3.5 h-3.5" />,
        onClick: () => onToggleAccessMode(conn),
      },
      ...(otherGroups.length > 0 ? [
        { divider: true },
        ...otherGroups.slice(0, 5).map((g) => ({
          label: t('connections.moveToGroup', { group: getGroupMeta(g).label }),
          icon: <Folder className="w-3.5 h-3.5" />,
          onClick: () => onMoveToGroup(conn, g),
        })),
      ] : []),
      { divider: true },
      { label: t('connections.deleteConnection'), icon: <Trash2 className="w-3.5 h-3.5" />, danger: true, onClick: () => onRequestDelete(conn) },
    ]
    onOpenContextMenu(e.clientX, e.clientY, items)
  }

  return (
    <div
      draggable
      onDragStart={(e) => { onDragStart(); e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', conn.id) }}
      onDragOver={(e) => { e.preventDefault(); e.stopPropagation(); onDragOver(e) }}
      onDragLeave={onDragLeave}
      onDrop={(e) => { e.preventDefault(); e.stopPropagation(); onDrop() }}
      onDragEnd={onDragEnd}
      onDoubleClick={() => onOpenWorkbench(conn)}
      onContextMenu={handleContextMenu}
      title={t('connections.cardTitleHint', { action: enterMeta.label })}
      className={`group relative rounded-xl border bg-card text-card-foreground transition-all duration-150 px-3 py-2.5 flex flex-col gap-2 select-none cursor-pointer ${
        isDragging ? 'opacity-40 border-primary scale-[0.98]'
          : isDragTarget ? 'border-primary ring-2 ring-ring/30'
            : 'border-border/90 hover:border-foreground/25 hover:bg-card/95 hover:shadow-[0_4px_16px_-6px_rgba(0,0,0,0.12)] dark:hover:shadow-[0_8px_24px_-10px_rgba(0,0,0,0.55)]'
      }`}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2 min-w-0">
          <div className="relative w-6 h-6 rounded-md bg-muted/80 border border-border/70 flex items-center justify-center shrink-0 text-foreground/80">
            <ConnectionIcon type={conn.type} className="w-3.5 h-3.5" />
            <span className={`absolute -top-0.5 -right-0.5 w-2 h-2 rounded-full ring-2 ring-card ${presetMeta.dotClass}`} />
          </div>
          <button
            type="button"
            onClick={(e) => { e.stopPropagation(); onCopyAlias(conn.alias, e.metaKey || e.ctrlKey) }}
            onDoubleClick={(e) => e.stopPropagation()}
            title={t('connections.aliasCopyHint')}
            className="group/alias inline-flex items-center gap-1 min-w-0 max-w-full rounded px-1 -mx-1 py-0.5 hover:bg-accent/80 transition-colors text-left"
          >
            <h3 className="text-[13.5px] font-semibold text-foreground font-mono tracking-tight truncate leading-tight">{conn.alias}</h3>
            <Copy className="w-3 h-3 shrink-0 text-muted-foreground opacity-0 group-hover/alias:opacity-80 transition-opacity" />
          </button>
        </div>
        <div className="flex items-center gap-0.5 shrink-0" onDoubleClick={(e) => e.stopPropagation()}>
          <button onClick={(e) => { e.stopPropagation(); onTest(conn) }} disabled={isTesting} title={t('connections.testConnectivity')} className="p-1 rounded-md text-muted-foreground hover:text-foreground hover:bg-accent transition-colors disabled:opacity-50">
            {isTesting ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <PlugZap className="w-3.5 h-3.5" />}
          </button>
          <button onClick={(e) => { e.stopPropagation(); onEdit(conn) }} title={t('connections.editConnection')} className="p-1 rounded-md text-muted-foreground hover:text-foreground hover:bg-accent transition-colors">
            <Pencil className="w-3.5 h-3.5" />
          </button>
          <button onClick={(e) => { e.stopPropagation(); onOpenWorkbench(conn) }} title={enterMeta.label} className="p-1 rounded-md bg-primary/90 text-primary-foreground hover:bg-primary transition-colors">
            <ArrowUpRight className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>

      <div className="text-[11px] font-mono text-muted-foreground break-all leading-snug">
        {conn.type === 'sqlite' ? (conn.database_name || conn.host || '-') : (
          <>{conn.username ? `${conn.username}@` : ''}{conn.host}:{conn.port}{conn.database_name ? `/${conn.database_name}` : ''}</>
        )}
      </div>

      <div className="flex items-center justify-between gap-2 text-[11px] text-muted-foreground pt-0.5" onDoubleClick={(e) => e.stopPropagation()}>
        <div className="flex items-center gap-1.5 min-w-0 flex-wrap">
          <span className="font-medium text-foreground/75">{presetMeta.shortLabel}</span>
          {showGroupBadge && <><span className="opacity-30">·</span><span className="truncate max-w-[72px]">{groupMeta.label}</span></>}
          {conn.bastion_id && (
            <>
              <span className="opacity-30">·</span>
              <span className="inline-flex items-center gap-0.5 font-mono text-foreground/75 truncate max-w-[96px]" title={t('connections.bastionTitle', { bastion: conn.bastion_alias || conn.bastion_id })}>
                <GitBranch className="w-2.5 h-2.5 opacity-70 shrink-0" />
                {conn.bastion_alias || conn.bastion_id.slice(0, 6)}
              </span>
            </>
          )}
          {proxyMode === 'custom' && (
            <><span className="opacity-30">·</span><span className="inline-flex items-center gap-0.5"><Globe className="w-2.5 h-2.5 opacity-70" />{t('connections.proxyTag')}</span></>
          )}
        </div>
        <div className="flex items-center gap-1.5 shrink-0">
          {testRes?.ok && (
            <span className="inline-flex items-center gap-0.5 text-[10px] font-mono text-emerald-600 dark:text-emerald-400">
              <CheckCircle2 className="w-2.5 h-2.5" />{testRes.latency_ms ?? 0}ms
            </span>
          )}
          <button
            onClick={(e) => { e.stopPropagation(); onToggleAccessMode(conn) }}
            disabled={isTogglingMode}
            title={t('connections.toggleAccessTitle')}
            className={`inline-flex items-center gap-0.5 rounded px-1 py-px text-[10px] transition-colors hover:bg-accent ${
              isReadOnly ? 'text-emerald-600 dark:text-emerald-400/90' : 'text-amber-600 dark:text-amber-400/85'
            }`}
          >
            {isReadOnly ? <ShieldCheck className="w-2.5 h-2.5" /> : <ShieldAlert className="w-2.5 h-2.5" />}
            {isReadOnly ? t('common.readOnly') : t('common.readWrite')}
          </button>
        </div>
      </div>

      {testRes && !testRes.ok && (
        <div className="flex items-center gap-1 text-[11px] rounded-md px-2 py-1 bg-destructive/10 text-destructive">
          <AlertCircle className="w-3 h-3 shrink-0" />
          <span className="truncate" title={testRes.error}>{testRes.error || t('connections.testFailed')}</span>
        </div>
      )}
    </div>
  )
}
