import React, { useState } from 'react'
import { Lock, Unlock, KeyRound, AlertTriangle } from 'lucide-react'
import { api, ApiError } from '../../api/client'
import type { VaultStatus } from '../../types/api'
import { useI18n } from '../../i18n'
import { useToast } from '../Toast'
import { SecretInput } from '../SecretInput'
import { Button } from '../ui/button'

interface VaultMasterPasswordCardProps {
  vault: VaultStatus | null
  onVaultChange: (vault: VaultStatus) => void
  onVaultLocked: () => void
}

export const VaultMasterPasswordCard: React.FC<VaultMasterPasswordCardProps> = ({ vault, onVaultChange, onVaultLocked }) => {
  const { t } = useI18n()
  const toast = useToast()
  const [masterPwd, setMasterPwd] = useState('')
  const [masterPwdConfirm, setMasterPwdConfirm] = useState('')
  const [busy, setBusy] = useState(false)

  const handleEnable = async () => {
    if (masterPwd.length < 6) { toast.error(t('settings.masterPwdMinLen')); return }
    if (masterPwd !== masterPwdConfirm) { toast.error(t('settings.masterPwdMismatch')); return }
    setBusy(true)
    try {
      onVaultChange(await api.enableMasterPassword(masterPwd))
      setMasterPwd(''); setMasterPwdConfirm('')
      toast.success(t('settings.masterPwdEnabled'))
    } catch (err) { toast.error(err instanceof ApiError ? err.message : t('settings.masterPwdEnableFailed')) }
    finally { setBusy(false) }
  }

  const handleDisable = async () => {
    if (!masterPwd) { toast.error(t('settings.enterCurrentMasterPwd')); return }
    setBusy(true)
    try {
      onVaultChange(await api.disableMasterPassword(masterPwd))
      setMasterPwd('')
      toast.success(t('settings.masterPwdDisabled'))
    } catch (err) { toast.error(err instanceof ApiError ? err.message : t('settings.masterPwdDisableFailed')) }
    finally { setBusy(false) }
  }

  const handleLock = async () => {
    setBusy(true)
    try {
      onVaultChange(await api.lockVault())
      toast.info(t('settings.vaultLockedToast'))
      onVaultLocked()
    } catch (err) { toast.error(err instanceof ApiError ? err.message : t('settings.vaultLockFailed')) }
    finally { setBusy(false) }
  }

  return (
    <section className="rounded-2xl border border-border bg-card overflow-hidden shadow-sm flex flex-col">
      <div className="px-5 py-4 border-b border-border flex items-center justify-between">
        <div className="flex items-center gap-2.5">
          <KeyRound className="w-5 h-5 text-amber-500 shrink-0" />
          <div>
            <h2 className="text-sm font-semibold text-foreground">{t('settings.vaultTitle')}</h2>
            <p className="text-xs text-muted-foreground">{t('settings.vaultDesc')}</p>
          </div>
        </div>
        {vault && (
          <span className={`inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11px] font-mono border ${
            vault.locked ? 'border-rose-500/30 bg-rose-500/10 text-rose-500' : 'border-emerald-500/30 bg-emerald-500/10 text-emerald-500'
          }`}>
            {vault.locked ? <><Lock className="w-3 h-3" /> {t('settings.vaultLocked')}</> : <><Unlock className="w-3 h-3" /> {t('settings.vaultUnlocked')}</>}
          </span>
        )}
      </div>

      <div className="p-5 space-y-4 flex-1">
        <div className="flex items-center justify-between rounded-xl border border-border bg-muted/50 px-3.5 py-2.5 text-xs">
          <span className="text-muted-foreground">{t('settings.currentKeyMode')}</span>
          <span className="font-mono font-semibold text-foreground">
            {vault?.mode === 'master_password' ? t('settings.modeMasterPassword') : vault?.mode === 'keyfile' ? t('settings.modeKeyfile') : t('settings.modeKeyring')}
          </span>
        </div>

        {vault?.key_warning && (
          <div className="flex items-start gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-600 dark:text-amber-300">
            <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
            <span>{vault.key_warning}</span>
          </div>
        )}

        {vault?.mode === 'master_password' ? (
          <div className="space-y-3">
            <button onClick={() => void handleLock()} disabled={busy} className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/10 hover:bg-amber-500/20 px-4 py-2 text-xs font-medium text-amber-600 dark:text-amber-300">
              <Lock className="w-3.5 h-3.5" />{t('settings.lockVaultNow')}
            </button>
            <div className="pt-2.5 border-t border-border space-y-2">
              <div className="text-xs font-medium text-foreground/85">{t('settings.disableMasterPwdTitle')}</div>
              <div className="flex gap-2">
                <div className="flex-1"><SecretInput value={masterPwd} onChange={setMasterPwd} placeholder={t('settings.currentMasterPwdPlaceholder')} /></div>
                <Button type="button" variant="outline" size="sm" onClick={() => void handleDisable()} disabled={busy}>{t('settings.disableMasterPwdBtn')}</Button>
              </div>
            </div>
          </div>
        ) : (
          <div className="space-y-2">
            <div className="text-xs font-medium text-foreground/85">{t('settings.enableMasterPwdTitle')}</div>
            <SecretInput value={masterPwd} onChange={setMasterPwd} placeholder={t('settings.setMasterPwdPlaceholder')} />
            <SecretInput value={masterPwdConfirm} onChange={setMasterPwdConfirm} placeholder={t('settings.confirmMasterPwdPlaceholder')} />
            <Button type="button" size="sm" onClick={() => void handleEnable()} disabled={busy} className="w-full">
              <Lock className="w-3.5 h-3.5" />{t('settings.enableMasterPwdBtn')}
            </Button>
          </div>
        )}
      </div>
    </section>
  )
}
