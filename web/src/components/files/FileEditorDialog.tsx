import React from 'react'
import { Download, Loader2, Save, X } from 'lucide-react'
import { buildFileDownloadUrl } from '../../api/client'
import { formatBytes } from '../../utils/format'
import { useI18n } from '../../i18n'
import type { FileEditorState } from './types'

interface FileEditorDialogProps {
  editorState: FileEditorState | null
  connectionId: string
  isReadOnly: boolean
  onChangeContent: (content: string) => void
  onSave: () => void
  onClose: () => void
}

export const FileEditorDialog: React.FC<FileEditorDialogProps> = ({
  editorState, connectionId, isReadOnly, onChangeContent, onSave, onClose,
}) => {
  const { t } = useI18n()
  if (!editorState) return null

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 backdrop-blur-sm p-4">
      <div className="w-full max-w-4xl h-[82vh] flex flex-col rounded-2xl border border-[#e0ddd6] dark:border-[#2e2e34] bg-[#faf9f6] dark:bg-[#202024] shadow-2xl overflow-hidden">
        <div className="flex items-center justify-between px-5 py-3 border-b border-[#e0ddd6] dark:border-[#2e2e34]">
          <div className="min-w-0">
            <div className="text-sm font-mono font-medium text-[#1d1d1f] dark:text-white truncate">{editorState.path}</div>
            <div className="text-[11px] text-[#787671] dark:text-[#96969f]">
              {t('files.editorSizeInfo', { size: formatBytes(editorState.size) })} · {isReadOnly ? t('files.editorReadOnly') : t('files.editorEditable')}
            </div>
          </div>
          <div className="flex items-center gap-2">
            {!isReadOnly && !editorState.tooLarge && !editorState.loading && (
              <button
                onClick={onSave}
                disabled={editorState.saving || editorState.content === editorState.original}
                className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 px-3 py-1.5 text-xs font-medium text-white"
              >
                {editorState.saving ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Save className="w-3.5 h-3.5" />}
                {t('files.saveChanges')}
              </button>
            )}
            <button onClick={onClose} className="p-1.5 rounded-lg text-[#94928c] hover:text-[#3f3e3b] dark:hover:text-white hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30]">
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        <div className="flex-1 min-h-0 bg-[#f1f0ec] dark:bg-[#141416]">
          {editorState.loading ? (
            <div className="h-full flex items-center justify-center text-[#94928c] text-xs gap-2">
              <Loader2 className="w-4 h-4 animate-spin" />{t('files.loadingFileContent')}
            </div>
          ) : editorState.tooLarge ? (
            <div className="h-full flex flex-col items-center justify-center text-center p-6 space-y-3">
              <p className="text-sm text-[#3f3e3b] dark:text-[#c8c8cf]">{t('files.fileTooLarge', { size: formatBytes(editorState.size) })}</p>
              <button
                onClick={() => window.open(buildFileDownloadUrl(connectionId, editorState.path), '_blank')}
                className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-4 py-2 text-xs font-medium text-white"
              >
                <Download className="w-4 h-4" />{t('files.downloadToView')}
              </button>
            </div>
          ) : (
            <textarea
              value={editorState.content} readOnly={isReadOnly} spellCheck={false}
              onChange={(e) => onChangeContent(e.target.value)}
              className="w-full h-full resize-none bg-transparent p-4 font-mono text-xs leading-relaxed text-slate-800 dark:text-[#dcdce1] focus:outline-none"
            />
          )}
        </div>
      </div>
    </div>
  )
}
