import React, { useEffect, useMemo, useRef, useState } from 'react'
import { AlertCircle, CheckCircle2, KeyRound, Loader2, Lock, PlugZap } from 'lucide-react'
import type { AccessMode, ApprovalPolicy, Connection, TestConnectionResponse } from '../../types/api'
import { DATA_SOURCE_PRESETS, copyToClipboard, getGroupMeta, getPresetMeta, type DataSourcePreset } from '../../utils/format'
import { useI18n } from '../../i18n'
import { useToast } from '../Toast'
import { ConnectionIcon } from '../ConnectionIcon'
import { SecretInput } from '../SecretInput'
import { Button } from '../ui/button'
import { Input } from '../ui/input'
import { Textarea } from '../ui/textarea'
import { Switch } from '../ui/switch'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '../ui/dialog'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select'
import { DIRECT_BASTION_SENTINEL, FOLLOW_GLOBAL_APPROVAL_SENTINEL, FORM_LABEL_CLS, type ConnectionFormState, type ProxyMode } from './types'

export interface ConnectionFormDialogProps {
  open: boolean; onOpenChange: (open: boolean) => void; editingConn: Connection | null
  form: ConnectionFormState; setForm: React.Dispatch<React.SetStateAction<ConnectionFormState>>
  groupSuggestions: string[]; sshConnections: Connection[]
  saving: boolean; draftTesting: boolean; draftTestResult: TestConnectionResponse | null
  onTestDraft: () => void; onSave: () => void
}

type PresetCategoryFilter = 'all' | DataSourcePreset['category']

const SelectField: React.FC<{
  label: string; value: string; onValueChange: (v: string) => void; placeholder?: string
  options: Array<{ value: string; label: string }>
}> = ({ label, value, onValueChange, placeholder, options }) => (
  <div>
    <label className={FORM_LABEL_CLS}>{label}</label>
    <Select value={value} onValueChange={onValueChange}>
      <SelectTrigger><SelectValue placeholder={placeholder} /></SelectTrigger>
      <SelectContent>
        {options.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}
      </SelectContent>
    </Select>
  </div>
)

const isByteHouseHost = (host: string) => /[^.\s]\.bytehouse\.[^.\s]/i.test(host.trim())
const isClickHouseAutoTLSPort = (port: number) => port === 8443 || port === 19000

export const ConnectionFormDialog: React.FC<ConnectionFormDialogProps> = ({
  open, onOpenChange, editingConn, form, setForm, groupSuggestions, sshConnections,
  saving, draftTesting, draftTestResult, onTestDraft, onSave,
}) => {
  const { t, locale } = useI18n()
  const toast = useToast()
  const isZh = locale === 'zh-CN'
  const [categoryFilter, setCategoryFilter] = useState<PresetCategoryFilter>('all')
  const tlsManualRef = useRef(false)

  useEffect(() => {
    if (open) {
      setCategoryFilter('all')
      tlsManualRef.current = false
    }
  }, [open])

  const selectedGroup = (form.group || '').trim() || '默认'
  const groupOptions = useMemo(() => [...new Set([...groupSuggestions, selectedGroup])], [groupSuggestions, selectedGroup])
  const isSQLite = form.type === 'sqlite'
  const selectedPreset = useMemo(() => getPresetMeta(form.type, form.dialect), [form.type, form.dialect])
  const categoryTabs: Array<{ id: PresetCategoryFilter; label: string }> = useMemo(() => [
    { id: 'all', label: isZh ? '全部' : 'All' },
    { id: 'server', label: isZh ? '服务器与文件' : 'Server & Files' },
    { id: 'sql', label: isZh ? '数据库' : 'Databases' },
    { id: 'kv', label: isZh ? '缓存' : 'KV' },
  ], [isZh])
  const visiblePresets = useMemo(
    () => (categoryFilter === 'all' ? DATA_SOURCE_PRESETS : DATA_SOURCE_PRESETS.filter((p) => p.category === categoryFilter)),
    [categoryFilter]
  )

  const patch = (partial: Partial<ConnectionFormState>) => setForm((prev) => ({ ...prev, ...partial }))

  const handleHostChange = (host: string) => {
    setForm((prev) => {
      const next: ConnectionFormState = { ...prev, host }
      if (prev.type === 'clickhouse' && !tlsManualRef.current && isByteHouseHost(host)) {
        next.tls = true
      }
      return next
    })
  }

  const handlePortChange = (port: number) => {
    setForm((prev) => {
      const next: ConnectionFormState = { ...prev, port }
      if (prev.type === 'clickhouse' && !tlsManualRef.current && isClickHouseAutoTLSPort(port)) {
        next.tls = true
      }
      return next
    })
  }

  const handleSelectPreset = (preset: DataSourcePreset) => {
    setForm((prev) => {
      const prevDefault = getPresetMeta(prev.type, prev.dialect).defaultPort
      const updatePort = !editingConn || prev.port === prevDefault || preset.baseType === 'sqlite' || prev.type === 'sqlite'
      const nextPort = updatePort ? preset.defaultPort : prev.port
      const autoTLS = preset.baseType === 'clickhouse' && !tlsManualRef.current && (isByteHouseHost(prev.host) || isClickHouseAutoTLSPort(nextPort))
      return { ...prev, type: preset.baseType, dialect: preset.dialect || '', port: nextPort, tls: autoTLS ? true : prev.tls }
    })
  }

  const draftTestText = draftTestResult
    ? draftTestResult.ok
      ? `${t('connections.draftTestOk', { latency: draftTestResult.latency_ms ?? 0 })}${draftTestResult.message ? ` — ${draftTestResult.message}` : ''}`
      : t('connections.draftTestFailed', { error: draftTestResult.error || t('common.unknownError') })
    : ''

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-xl max-h-[92vh] p-0 flex flex-col overflow-hidden">
        <DialogHeader className="flex-row items-center gap-2.5 space-y-0">
          <div className="w-7 h-7 rounded-md bg-muted text-foreground flex items-center justify-center shrink-0"><KeyRound className="w-3.5 h-3.5" /></div>
          <div>
            <DialogTitle>{editingConn ? t('connections.editTitle', { alias: editingConn.alias }) : t('connections.createTitle')}</DialogTitle>
            <DialogDescription>{t('connections.dialogSubtitle')}</DialogDescription>
          </div>
        </DialogHeader>

        <div className="flex-1 overflow-y-auto p-4 space-y-3">
          <div className="space-y-2">
            <div className="flex flex-wrap items-center justify-between gap-1.5">
              <div className="flex items-center gap-1.5">
                <label className="text-[11px] font-medium text-muted-foreground">{t('connections.connectionType')}</label>
                <span className="inline-flex items-center gap-1 rounded bg-muted px-1.5 py-0.5 text-[10px] font-medium text-foreground">
                  <ConnectionIcon type={selectedPreset.baseType} className="w-3 h-3 shrink-0" />
                  {selectedPreset.label}
                </span>
              </div>
              <div className="inline-flex items-center rounded-md border border-border bg-muted/60 p-0.5">
                {categoryTabs.map((tab) => (
                  <button
                    type="button"
                    key={tab.id}
                    onClick={() => setCategoryFilter(tab.id)}
                    className={`px-2 py-0.5 rounded text-[11px] font-medium transition-colors ${
                      categoryFilter === tab.id ? 'bg-card text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground'
                    }`}
                  >
                    {tab.label}
                  </button>
                ))}
              </div>
            </div>

            <div className="grid grid-cols-2 sm:grid-cols-4 gap-1.5">
              {visiblePresets.map((preset) => (
                <button
                  type="button"
                  key={preset.id}
                  onClick={() => handleSelectPreset(preset)}
                  title={preset.defaultPort ? `${preset.label} (:${preset.defaultPort})` : preset.label}
                  className={`flex items-center gap-1.5 rounded-md border py-1.5 px-2 text-[11px] font-medium leading-none transition-all ${
                    selectedPreset.id === preset.id
                      ? 'border-primary bg-primary text-primary-foreground shadow-sm'
                      : 'border-border bg-background text-muted-foreground hover:text-foreground hover:bg-accent'
                  }`}
                >
                  <ConnectionIcon type={preset.baseType} className="w-3.5 h-3.5 shrink-0" />
                  <span className="truncate">{preset.label}</span>
                </button>
              ))}
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
            <div>
              <label className={FORM_LABEL_CLS}>{t('connections.aliasLabel')}</label>
              <Input autoFocus autoComplete="off" value={form.alias} onChange={(e) => patch({ alias: e.target.value })} placeholder={t('connections.aliasPlaceholder')} className="font-mono" />
            </div>
            <SelectField
              label={t('connections.groupLabel')}
              value={selectedGroup}
              onValueChange={(v) => patch({ group: v })}
              placeholder={t('connections.groupPlaceholder')}
              options={groupOptions.map((g) => ({ value: g, label: getGroupMeta(g).label }))}
            />
            <SelectField
              label={t('connections.accessModeLabel')}
              value={form.access_mode}
              onValueChange={(v) => patch({ access_mode: v as AccessMode })}
              options={[
                { value: 'read-only', label: t('connections.accessReadOnly') },
                { value: 'read-write', label: t('connections.accessReadWrite') },
              ]}
            />
          </div>

          {isSQLite ? (
            <div>
              <label className={FORM_LABEL_CLS}>{t('connections.sqlitePathLabel')}</label>
              <Input autoComplete="off" value={form.database_name} onChange={(e) => patch({ database_name: e.target.value })} placeholder={t('connections.sqlitePathPlaceholder')} className="font-mono" />
            </div>
          ) : (
            <>
              <div className="grid grid-cols-1 sm:grid-cols-4 gap-2.5">
                <div className="sm:col-span-3">
                  <label className={FORM_LABEL_CLS}>{t('connections.hostLabel')}</label>
                  <Input autoComplete="off" value={form.host} onChange={(e) => handleHostChange(e.target.value)} placeholder={t('connections.hostPlaceholder')} className="font-mono" />
                </div>
                <div>
                  <label className={FORM_LABEL_CLS}>{t('connections.portLabel')}</label>
                  <Input type="number" min={1} max={65535} value={form.port} onChange={(e) => handlePortChange(Number(e.target.value))} className="font-mono" />
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                <div>
                  <label className={FORM_LABEL_CLS}>{form.type === 'redis' ? t('connections.redisAclUserLabel') : t('connections.usernameLabel')}</label>
                  <Input
                    autoComplete="off"
                    value={form.username}
                    onChange={(e) => patch({ username: e.target.value })}
                    placeholder={form.type === 'ssh' ? 'root' : form.type === 'redis' ? t('connections.redisAclUserPlaceholder') : 'username'}
                    className="font-mono"
                  />
                </div>
                {form.type !== 'ssh' && form.type !== 'ftp' && (
                  <div>
                    <label className={FORM_LABEL_CLS}>{form.type === 'redis' ? t('connections.redisDbLabel') : t('connections.databaseLabel')}</label>
                    <Input
                      autoComplete="off"
                      value={form.database_name}
                      onChange={(e) => patch({ database_name: e.target.value })}
                      placeholder={form.type === 'redis' ? '0' : form.type === 'clickhouse' ? 'default' : 'postgres / app_db'}
                      className="font-mono"
                    />
                  </div>
                )}
              </div>

              {form.type === 'ssh' ? (
                <div className="space-y-2.5 rounded-lg border border-border bg-muted/40 p-3">
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                    <SelectField
                      label={t('connections.sshAuthTypeLabel')}
                      value={form.ssh_auth_type}
                      onValueChange={(v) => patch({ ssh_auth_type: v as ConnectionFormState['ssh_auth_type'] })}
                      options={[
                        { value: 'password', label: t('connections.sshAuthPassword') },
                        { value: 'private_key', label: t('connections.sshAuthPrivateKey') },
                        { value: 'private_key_path', label: t('connections.sshAuthPrivateKeyPath') },
                        { value: 'ssh_agent', label: t('connections.sshAuthAgent') },
                      ]}
                    />
                    {form.ssh_auth_type === 'password' && (
                      <div>
                        <label className={FORM_LABEL_CLS}>
                          {t('connections.sshPasswordLabel')}
                          {editingConn?.has_secret && <span className="opacity-70 font-normal ml-1">{t('connections.clickEyeHint')}</span>}
                        </label>
                        <SecretInput value={form.password} onChange={(val) => patch({ password: val })} />
                      </div>
                    )}
                  </div>
                  {form.ssh_auth_type === 'private_key' && (
                    <>
                      <div>
                        <label className={FORM_LABEL_CLS}>{t('connections.privateKeyLabel')}</label>
                        <Textarea rows={3} value={form.private_key} onChange={(e) => patch({ private_key: e.target.value })} placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" className="font-mono" />
                      </div>
                      <div>
                        <label className={FORM_LABEL_CLS}>{t('connections.passphraseLabel')}</label>
                        <SecretInput value={form.passphrase} onChange={(val) => patch({ passphrase: val })} placeholder={t('connections.passphrasePlaceholder')} />
                      </div>
                    </>
                  )}
                  {form.ssh_auth_type === 'private_key_path' && (
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                      <div>
                        <label className={FORM_LABEL_CLS}>{t('connections.privateKeyPathLabel')}</label>
                        <Input value={form.private_key_path} onChange={(e) => patch({ private_key_path: e.target.value })} placeholder="~/.ssh/id_ed25519" className="font-mono" />
                      </div>
                      <div>
                        <label className={FORM_LABEL_CLS}>{t('connections.passphraseShortLabel')}</label>
                        <SecretInput value={form.passphrase} onChange={(val) => patch({ passphrase: val })} placeholder={t('connections.passphrasePlaceholder')} />
                      </div>
                    </div>
                  )}
                  {form.ssh_auth_type === 'ssh_agent' && <p className="text-[11px] text-muted-foreground">{t('connections.sshAgentHint')}</p>}
                </div>
              ) : (
                <div className="space-y-2.5 rounded-lg border border-border bg-muted/40 p-3">
                  <div>
                    <label className={FORM_LABEL_CLS}>
                      {t('connections.passwordLabel')}
                      {editingConn?.has_secret && <span className="opacity-70 font-normal ml-1">{t('connections.clickEyeHint')}</span>}
                    </label>
                    <SecretInput value={form.password} onChange={(val) => patch({ password: val })} />
                  </div>
                  {form.type === 'ftp' && (
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 items-center">
                      <SelectField
                        label={t('connections.ftpTlsModeLabel')}
                        value={form.ftp_tls_mode}
                        onValueChange={(v) => patch({ ftp_tls_mode: v as ConnectionFormState['ftp_tls_mode'] })}
                        options={[
                          { value: 'none', label: t('connections.ftpTlsNone') },
                          { value: 'explicit', label: t('connections.ftpTlsExplicit') },
                          { value: 'implicit', label: t('connections.ftpTlsImplicit') },
                        ]}
                      />
                      <div className="flex items-center gap-2 mt-4">
                        <Switch checked={form.ftp_passive} onCheckedChange={(v) => patch({ ftp_passive: v })} />
                        <span className="text-xs text-foreground">{t('connections.ftpPassiveLabel')}</span>
                      </div>
                    </div>
                  )}
                  {form.type === 'clickhouse' && (
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 items-center">
                      <SelectField
                        label={t('connections.chProtocolLabel')}
                        value={form.ch_protocol}
                        onValueChange={(v) => {
                          const proto = v as ConnectionFormState['ch_protocol']
                          patch({
                            ch_protocol: proto,
                            port: proto === 'http' && form.port === 9000 ? 8123 : proto === 'native' && form.port === 8123 ? 9000 : form.port,
                          })
                        }}
                        options={[
                          { value: 'native', label: t('connections.chNativeTcp') },
                          { value: 'http', label: t('connections.chHttpProtocol') },
                        ]}
                      />
                      <div className="flex items-center gap-2 mt-4">
                        <Switch checked={form.tls} onCheckedChange={(v) => { tlsManualRef.current = true; patch({ tls: v }) }} />
                        <span className="text-xs text-foreground">{t('connections.tlsEncryptLabel')}</span>
                      </div>
                    </div>
                  )}
                  {(form.type === 'mysql' || form.type === 'redis') && (
                    <div className="flex items-center gap-2">
                      <Switch checked={form.tls} onCheckedChange={(v) => patch({ tls: v })} />
                      <span className="text-xs text-foreground">{t('connections.enableTlsSslLabel')}</span>
                    </div>
                  )}
                  {form.type === 'postgres' && (
                    <SelectField
                      label={t('connections.pgSslModeLabel')}
                      value={form.pg_sslmode}
                      onValueChange={(v) => patch({ pg_sslmode: v as ConnectionFormState['pg_sslmode'] })}
                      options={['disable', 'require', 'verify-ca', 'verify-full'].map((v) => ({ value: v, label: v }))}
                    />
                  )}
                </div>
              )}
            </>
          )}

          <div className="space-y-2.5 rounded-lg border border-border bg-muted/40 p-3">
            {!isSQLite && (
              <>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                  <SelectField
                    label={t('connections.bastionLabel')}
                    value={form.bastion_id || DIRECT_BASTION_SENTINEL}
                    onValueChange={(v) => patch({ bastion_id: v === DIRECT_BASTION_SENTINEL ? '' : v })}
                    options={[
                      { value: DIRECT_BASTION_SENTINEL, label: t('connections.bastionDirect') },
                      ...sshConnections.map((b) => ({ value: b.id, label: `${b.alias} (${b.username}@${b.host}:${b.port})` })),
                    ]}
                  />
                  <SelectField
                    label={t('connections.proxyPolicyLabel')}
                    value={form.proxy_mode}
                    onValueChange={(v) => patch({ proxy_mode: v as ProxyMode })}
                    options={[
                      { value: 'inherit', label: t('connections.proxyInherit') },
                      { value: 'direct', label: t('connections.proxyDirect') },
                      { value: 'custom', label: t('connections.proxyCustom') },
                    ]}
                  />
                </div>
                {form.proxy_mode === 'custom' && (
                  <div>
                    <label className={FORM_LABEL_CLS}>{t('connections.customProxyUrlLabel')}</label>
                    <Input autoComplete="off" value={form.proxy_url} onChange={(e) => patch({ proxy_url: e.target.value })} placeholder={t('connections.customProxyUrlPlaceholder')} className="font-mono" />
                  </div>
                )}
              </>
            )}
            <SelectField
              label={t('connections.approvalPolicyLabel')}
              value={form.approval_policy || FOLLOW_GLOBAL_APPROVAL_SENTINEL}
              onValueChange={(v) => patch({ approval_policy: v === FOLLOW_GLOBAL_APPROVAL_SENTINEL ? '' : (v as ApprovalPolicy) })}
              options={[
                { value: FOLLOW_GLOBAL_APPROVAL_SENTINEL, label: t('approval.followGlobal') },
                { value: 'auto', label: t('approval.autoPolicy') },
                { value: 'read-only', label: t('approval.readOnlyPolicy') },
                { value: 'always', label: t('approval.alwaysPolicy') },
              ]}
            />
          </div>

          <div>
            <label className={FORM_LABEL_CLS}>{t('connections.descriptionLabel')}</label>
            <Input autoComplete="off" value={form.description} onChange={(e) => patch({ description: e.target.value })} placeholder={t('connections.descriptionPlaceholder')} />
          </div>
        </div>

        <DialogFooter className="justify-between gap-2">
          <div className="flex items-center gap-2 min-w-0 flex-1">
            <Button type="button" variant="outline" size="sm" className="shrink-0" onClick={onTestDraft} disabled={draftTesting}>
              {draftTesting ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <PlugZap className="w-3.5 h-3.5" />}
              {t('connections.testConnectivity')}
            </Button>
            {draftTestResult && (
              <button
                type="button"
                title={draftTestText}
                onClick={async () => {
                  if (await copyToClipboard(draftTestText)) {
                    toast.success(isZh ? '已复制检测结果' : 'Test result copied')
                  }
                }}
                className={`group relative flex items-center gap-1.5 min-w-0 rounded-md border px-2 py-1 text-[11px] leading-tight cursor-pointer text-left transition-opacity hover:opacity-90 ${
                  draftTestResult.ok
                    ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-700 dark:text-emerald-400'
                    : 'bg-destructive/10 border-destructive/30 text-destructive'
                }`}
              >
                {draftTestResult.ok ? <CheckCircle2 className="w-3.5 h-3.5 shrink-0" /> : <AlertCircle className="w-3.5 h-3.5 shrink-0" />}
                <span className="truncate">{draftTestText}</span>
                <div className="pointer-events-none opacity-0 group-hover:opacity-100 transition-opacity duration-150 absolute left-0 bottom-full mb-1.5 z-50 w-max max-w-[380px] rounded-md border border-border bg-popover px-2.5 py-1.5 text-[11px] leading-relaxed text-popover-foreground shadow-lg break-all whitespace-pre-wrap">
                  {draftTestText}
                </div>
              </button>
            )}
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <Button type="button" variant="outline" size="sm" onClick={() => onOpenChange(false)}>{t('common.cancel')}</Button>
            <Button type="button" size="sm" onClick={onSave} disabled={saving}>
              {saving && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              <Lock className="w-3 h-3" />
              {editingConn ? t('connections.saveChanges') : t('connections.encryptAndSave')}
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
