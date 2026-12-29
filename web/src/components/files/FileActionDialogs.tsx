import React from 'react'
import type { FileEntry } from '../../types/api'
import { useI18n } from '../../i18n'
import type { PromptModalState } from './types'

interface FileActionDialogsProps {
  promptModal: PromptModalState | null
  onChangePromptValue: (value: string) => void
  onSubmitPrompt: (e: React.FormEvent) => void
  onClosePrompt: () => void
  deleteTarget: FileEntry | null
  onConfirmDelete: () => void
  onCloseDelete: () => void
}

const MODAL_CLS = 'w-full max-w-sm rounded-2xl border border-[#e0ddd6] dark:border-[#2e2e34] bg-[#faf9f6] dark:bg-[#202024] p-5 shadow-2xl space-y-4'
const CANCEL_CLS = 'rounded-lg border border-[#e0ddd6] dark:border-[#34343b] px-3.5 py-1.5 text-xs text-[#5c5b57] dark:text-[#c8c8cf]'

export const FileActionDialogs: React.FC<FileActionDialogsProps> = ({
  promptModal, onChangePromptValue, onSubmitPrompt, onClosePrompt,
  deleteTarget, onConfirmDelete, onCloseDelete,
}) => {
  const { t } = useI18n()

  return (
    <>
      {promptModal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-sm p-4">
          <form onSubmit={onSubmitPrompt} className={MODAL_CLS}>
            <h3 className="text-sm font-semibold text-[#1d1d1f] dark:text-white">{promptModal.title}</h3>
            <div>
              <label className="block text-xs text-[#787671] dark:text-[#96969f] mb-1.5">{promptModal.label}</label>
              <input
                type="text" autoFocus value={promptModal.value}
                onChange={(e) => onChangePromptValue(e.target.value)}
                className="w-full rounded-lg border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#19191c] px-3 py-2 text-sm font-mono text-[#1d1d1f] dark:text-[#ececef] focus:outline-none focus:ring-2 focus:ring-indigo-500"
              />
            </div>
            <div className="flex justify-end gap-2">
              <button type="button" onClick={onClosePrompt} className={CANCEL_CLS}>{t('common.cancel')}</button>
              <button type="submit" className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3.5 py-1.5 text-xs font-medium text-white">{t('common.confirm')}</button>
            </div>
          </form>
        </div>
      )}

      {deleteTarget && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-sm p-4">
          <div className={MODAL_CLS}>
            <h3 className="text-sm font-semibold text-[#1d1d1f] dark:text-white">
              {deleteTarget.is_dir ? t('files.deleteConfirmDirTitle') : t('files.deleteConfirmFileTitle')}
            </h3>
            <p className="text-xs text-[#5c5b57] dark:text-[#96969f] break-all">
              {t('files.deleteConfirmPrefix')} <code className="font-mono text-rose-500">{deleteTarget.path}</code>{t('files.deleteConfirmSuffix')}
            </p>
            <div className="flex justify-end gap-2">
              <button onClick={onCloseDelete} className={CANCEL_CLS}>{t('common.cancel')}</button>
              <button onClick={onConfirmDelete} className="rounded-lg bg-rose-600 hover:bg-rose-500 px-3.5 py-1.5 text-xs font-medium text-white">{t('common.confirmDelete')}</button>
            </div>
          </div>
        </div>
      )}
    </>
  )
}
