import React from 'react'
import { Copy, Download, FileText, Pencil, Shield, Trash2 } from 'lucide-react'
import type { FileEntry } from '../../types/api'
import { useI18n } from '../../i18n'
import type { FileContextMenuState } from './types'

interface FileContextMenuProps {
  ctxMenu: FileContextMenuState | null
  isReadOnly: boolean
  isSsh: boolean
  onClose: () => void
  onPreviewOrEdit: (entry: FileEntry) => void
  onDownload: (entry: FileEntry) => void
  onCopyAbsPath: (path: string) => void
  onRename: (entry: FileEntry) => void
  onChmod: (entry: FileEntry) => void
  onDelete: (entry: FileEntry) => void
}

const ITEM_CLS = 'w-full flex items-center gap-2 px-3 py-1.5 text-left text-[#3f3e3b] dark:text-[#dcdce1] hover:bg-indigo-500/10'

export const FileContextMenu: React.FC<FileContextMenuProps> = ({
  ctxMenu, isReadOnly, isSsh, onClose, onPreviewOrEdit, onDownload, onCopyAbsPath, onRename, onChmod, onDelete,
}) => {
  const { t } = useI18n()
  if (!ctxMenu) return null
  const { entry } = ctxMenu
  const run = (fn: () => void) => () => { onClose(); fn() }

  return (
    <div
      style={{ top: Math.min(ctxMenu.y, window.innerHeight - 240), left: Math.min(ctxMenu.x, window.innerWidth - 190) }}
      className="fixed z-50 w-44 rounded-xl border border-[#e0ddd6] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#27272c] shadow-2xl py-1 text-xs"
      onClick={(e) => e.stopPropagation()}
    >
      {!entry.is_dir && (
        <>
          <button onClick={run(() => onPreviewOrEdit(entry))} className={ITEM_CLS}>
            <FileText className="w-3.5 h-3.5" />{isReadOnly ? t('files.ctxPreview') : t('files.ctxPreviewEdit')}
          </button>
          <button onClick={run(() => onDownload(entry))} className={ITEM_CLS}>
            <Download className="w-3.5 h-3.5" />{t('files.ctxDownload')}
          </button>
        </>
      )}
      <button onClick={run(() => onCopyAbsPath(entry.path))} className={ITEM_CLS}>
        <Copy className="w-3.5 h-3.5" />{t('files.ctxCopyAbsPath')}
      </button>

      {!isReadOnly && (
        <>
          <div className="my-1 border-t border-[#e0ddd6] dark:border-[#2e2e34]" />
          <button onClick={run(() => onRename(entry))} className={ITEM_CLS}>
            <Pencil className="w-3.5 h-3.5" />{t('files.rename')}
          </button>
          {isSsh && (
            <button onClick={run(() => onChmod(entry))} className={ITEM_CLS}>
              <Shield className="w-3.5 h-3.5" />{t('files.ctxChmod')}
            </button>
          )}
          <button onClick={run(() => onDelete(entry))} className="w-full flex items-center gap-2 px-3 py-1.5 text-left text-rose-500 hover:bg-rose-500/10">
            <Trash2 className="w-3.5 h-3.5" />{t('common.delete')}
          </button>
        </>
      )}
    </div>
  )
}
