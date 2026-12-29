import React, { useState } from 'react'
import { Lock, Unlock, AlertCircle, ShieldAlert } from 'lucide-react'
import { api, ApiError } from '../api/client'
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from './ui/dialog'
import { Button } from './ui/button'
import { SecretInput } from './SecretInput'
import { useI18n } from '../i18n'
import { useToast } from './Toast'

export const VaultUnlockModal: React.FC<{ open: boolean; onUnlocked: () => void }> = ({ open, onUnlocked }) => {
  const toast = useToast()
  const { t } = useI18n()
  const [password, setPassword] = useState('')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  const handleSubmit = async () => {
    if (!password.trim()) { setError(t('vault.enterPasswordError')); return }
    setLoading(true); setError('')
    try {
      await api.unlockVault(password)
      setPassword('')
      toast.success(t('vault.unlockSuccess'))
      onUnlocked()
    } catch (err) {
      setError(err instanceof ApiError ? err.message || t('vault.unlockFailedCheck') : t('vault.unlockFailedRetry'))
    } finally { setLoading(false) }
  }

  return (
    <Dialog open={open}>
      <DialogContent hideClose className="max-w-sm p-0 overflow-hidden">
        <DialogHeader className="flex-row items-center gap-2.5 space-y-0">
          <div className="w-8 h-8 rounded-lg bg-amber-500/15 border border-amber-500/30 flex items-center justify-center text-amber-500 shrink-0">
            <Lock className="w-4 h-4" />
          </div>
          <div>
            <DialogTitle>{t('vault.title')}</DialogTitle>
            <DialogDescription>{t('vault.subtitle')}</DialogDescription>
          </div>
        </DialogHeader>
        <div className="p-4 space-y-3">
          <div className="flex items-start gap-2 rounded-lg bg-muted/60 border border-border p-2.5 text-[11px] text-muted-foreground">
            <ShieldAlert className="w-3.5 h-3.5 text-amber-500 shrink-0 mt-0.5" />
            <span>{t('vault.encryptionNotice')}</span>
          </div>
          <div>
            <label className="block text-[11px] font-medium text-muted-foreground mb-1">{t('vault.masterPasswordLabel')}</label>
            <SecretInput autoFocus value={password} onChange={setPassword} onEnter={handleSubmit} placeholder={t('vault.masterPasswordPlaceholder')} />
          </div>
          {error && (
            <div className="flex items-center gap-1.5 text-xs text-destructive bg-destructive/10 border border-destructive/20 rounded-md px-2.5 py-1.5">
              <AlertCircle className="w-3.5 h-3.5 shrink-0" />
              <span>{error}</span>
            </div>
          )}
          <Button type="button" onClick={handleSubmit} disabled={loading} className="w-full">
            <Unlock className="w-3.5 h-3.5" />
            {loading ? t('vault.unlocking') : t('vault.unlockBtn')}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
