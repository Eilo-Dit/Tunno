import React, { useCallback, useEffect, useRef, useState } from 'react'
import { Sliders, ShieldCheck, ShieldAlert, KeyRound, ArrowLeftRight, Cpu, Save, Loader2, RefreshCw, Sun, Moon } from 'lucide-react'
import { api, ApiError } from '../api/client'
import type { ApprovalPolicy, Connection, DaemonStatus, GuardRule, GuardSettings, VaultStatus } from '../types/api'
import { useI18n, type LanguagePreference, type TranslationKey } from '../i18n'
import { useToast } from '../components/Toast'
import { Switch } from '../components/ui/switch'
import { Button } from '../components/ui/button'
import { Input } from '../components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../components/ui/select'
import { GuardRulesCard } from '../components/settings/GuardRulesCard'
import { VaultMasterPasswordCard } from '../components/settings/VaultMasterPasswordCard'
import { DaemonStatusCard } from '../components/settings/DaemonStatusCard'
import { MigrationPanel } from '../components/settings/MigrationPanel'

interface SettingsPageProps {
  refreshKey: number; onVaultLocked: () => void; theme: 'dark' | 'light'
  onThemeChange: (next: 'dark' | 'light') => void; onDataChanged: () => void
}

type SettingsSection = 'general' | 'approval' | 'guard' | 'vault' | 'migration' | 'daemon'
const SECTION_ORDER: SettingsSection[] = ['general', 'approval', 'guard', 'vault', 'migration', 'daemon']

const DEFAULT_SETTINGS: GuardSettings = {
  ssh_default_timeout_sec: 30, ssh_max_timeout_sec: 300, ssh_max_output_bytes: 32768,
  sql_max_rows: 200, sql_max_output_bytes: 65536, idle_timeout_min: 0, audit_retention_days: 7,
  default_proxy_enabled: false, default_proxy_url: '',
  default_approval_policy: 'read-only', approval_timeout_sec: 60, approval_auto_focus: true,
}

const normalizeSettings = (s: GuardSettings): GuardSettings => ({
  ...s,
  audit_retention_days: typeof s.audit_retention_days === 'number' && s.audit_retention_days >= 0 ? s.audit_retention_days : 7,
  default_approval_policy: s.default_approval_policy || 'read-only',
  approval_timeout_sec: s.approval_timeout_sec && s.approval_timeout_sec > 0 ? s.approval_timeout_sec : 60,
  approval_auto_focus: s.approval_auto_focus ?? true,
})

const LIMIT_FIELDS: Array<{ key: keyof Pick<GuardSettings, 'ssh_default_timeout_sec' | 'ssh_max_timeout_sec' | 'ssh_max_output_bytes' | 'sql_max_rows' | 'sql_max_output_bytes' | 'idle_timeout_min' | 'audit_retention_days'>; labelKey: TranslationKey; min: number }> = [
  { key: 'ssh_default_timeout_sec', labelKey: 'settings.sshDefaultTimeout', min: 1 },
  { key: 'ssh_max_timeout_sec', labelKey: 'settings.sshMaxTimeout', min: 1 },
  { key: 'ssh_max_output_bytes', labelKey: 'settings.sshMaxOutputBytes', min: 1024 },
  { key: 'sql_max_rows', labelKey: 'settings.sqlMaxRows', min: 1 },
  { key: 'sql_max_output_bytes', labelKey: 'settings.sqlMaxOutputBytes', min: 1024 },
  { key: 'idle_timeout_min', labelKey: 'settings.idleTimeoutMin', min: 0 },
  { key: 'audit_retention_days', labelKey: 'settings.auditRetentionDays', min: 0 },
]

const SectionBlock: React.FC<{
  title: string; desc: string; sectionRef: (el: HTMLElement | null) => void; children: React.ReactNode
}> = ({ title, desc, sectionRef, children }) => (
  <section ref={sectionRef} className="scroll-mt-5 space-y-4">
    <div className="pb-2.5 border-b border-border/70">
      <h2 className="text-sm font-semibold text-foreground tracking-tight">{title}</h2>
      <p className="text-[11px] text-muted-foreground mt-0.5">{desc}</p>
    </div>
    {children}
  </section>
)

export const SettingsPage: React.FC<SettingsPageProps> = ({ refreshKey, onVaultLocked, theme, onThemeChange, onDataChanged }) => {
  const { t, locale, preference, setPreference } = useI18n()
  const zh = locale === 'zh-CN'
  const toast = useToast()
  const [section, setSection] = useState<SettingsSection>('general')
  const scrollPaneRef = useRef<HTMLDivElement | null>(null)
  const sectionRefs = useRef<Record<SettingsSection, HTMLElement | null>>({
    general: null, approval: null, guard: null, vault: null, migration: null, daemon: null,
  })
  const clickingNavRef = useRef(false)

  const [rules, setRules] = useState<GuardRule[]>([])
  const [connections, setConnections] = useState<Connection[]>([])
  const [settings, setSettings] = useState<GuardSettings>(DEFAULT_SETTINGS)
  const [savingSettings, setSavingSettings] = useState(false)
  const [vault, setVault] = useState<VaultStatus | null>(null)
  const [daemon, setDaemon] = useState<DaemonStatus | null>(null)
  const [loading, setLoading] = useState(true)

  const scrollToSection = (id: SettingsSection) => {
    setSection(id)
    const el = sectionRefs.current[id], container = scrollPaneRef.current
    if (el && container) {
      clickingNavRef.current = true
      const top = el.getBoundingClientRect().top - container.getBoundingClientRect().top + container.scrollTop - 16
      container.scrollTo({ top: Math.max(0, top), behavior: 'smooth' })
      window.setTimeout(() => { clickingNavRef.current = false }, 450)
    }
  }

  const handleRightScroll = () => {
    if (clickingNavRef.current) return
    const c = scrollPaneRef.current
    if (!c) return
    if (c.scrollTop + c.clientHeight >= c.scrollHeight - 24) { setSection('daemon'); return }
    const threshold = c.getBoundingClientRect().top + 96
    let cur: SettingsSection = 'general'
    for (const id of SECTION_ORDER) {
      const el = sectionRefs.current[id]
      if (el && el.getBoundingClientRect().top <= threshold) cur = id
    }
    setSection(cur)
  }

  const loadAll = useCallback(async () => {
    setLoading(true)
    try {
      const [rulesRes, settingsRes, vaultRes, daemonRes, connsRes] = await Promise.allSettled([
        api.listGuardRules(), api.getSettings(), api.getVaultStatus(), api.getDaemonStatus(), api.listConnections(),
      ])
      if (rulesRes.status === 'fulfilled') setRules(rulesRes.value || [])
      if (settingsRes.status === 'fulfilled' && settingsRes.value) setSettings(normalizeSettings(settingsRes.value))
      if (vaultRes.status === 'fulfilled') setVault(vaultRes.value)
      if (daemonRes.status === 'fulfilled') setDaemon(daemonRes.value)
      if (connsRes.status === 'fulfilled') setConnections(connsRes.value || [])
    } finally { setLoading(false) }
  }, [])

  useEffect(() => { void loadAll() }, [loadAll, refreshKey])

  const handleSaveSettings = async (e: React.FormEvent) => {
    e.preventDefault()
    setSavingSettings(true)
    try {
      setSettings(normalizeSettings(await api.updateSettings(settings)))
      toast.success(t('settings.policySaved'))
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t('settings.policySaveFailed'))
    } finally { setSavingSettings(false) }
  }

  const currentApprovalPolicy: ApprovalPolicy = settings.default_approval_policy || 'read-only'
  const approvalPolicyDesc = currentApprovalPolicy === 'always' ? t('approval.policyDescAlways')
    : currentApprovalPolicy === 'read-only' ? t('approval.policyDescReadOnly') : t('approval.policyDescAuto')

  const navItems: Array<{ id: SettingsSection; label: string; desc: string; icon: React.ReactNode }> = [
    { id: 'general', label: zh ? '通用' : 'General', desc: zh ? '显示语言、外观主题与全局默认网络代理' : 'Display language, appearance theme, and default network proxy', icon: <Sliders className="w-3.5 h-3.5 shrink-0" /> },
    { id: 'approval', label: zh ? '执行授权' : 'Execution Approval', desc: zh ? '控制 AI 工具调用命令或写入操作时的人工审批策略' : 'Control human-in-the-loop approval policies for AI agent actions', icon: <ShieldCheck className="w-3.5 h-3.5 shrink-0" /> },
    { id: 'guard', label: zh ? '风控与限流' : 'Guard & Limits', desc: zh ? 'SSH / SQL 超时、输出截断阈值与高危命令黑名单规则' : 'SSH/SQL timeouts, output truncation limits, and dangerous command blacklist rules', icon: <ShieldAlert className="w-3.5 h-3.5 shrink-0" /> },
    { id: 'vault', label: zh ? '保险库安全' : 'Vault Security', desc: zh ? '本地凭证加密模式与主密码锁定保护' : 'Local credential encryption mode and master password lock', icon: <KeyRound className="w-3.5 h-3.5 shrink-0" /> },
    { id: 'migration', label: zh ? '数据迁移' : 'Import / Export', desc: zh ? '跨设备快速迁移连接、分组、规则与设置，支持一键复制粘贴或文件导入导出' : 'Migrate connections, groups, rules, and settings across devices via copy/paste or file', icon: <ArrowLeftRight className="w-3.5 h-3.5 shrink-0" /> },
    { id: 'daemon', label: zh ? '服务状态' : 'Daemon Status', desc: zh ? '本地后台代理守护进程状态与生命周期管理' : 'Local background daemon runtime status and lifecycle controls', icon: <Cpu className="w-3.5 h-3.5 shrink-0" /> },
  ]
  const meta = Object.fromEntries(navItems.map((n) => [n.id, n])) as Record<SettingsSection, typeof navItems[number]>
  const saveIcon = savingSettings ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Save className="w-3.5 h-3.5" />

  return (
    <div className="fixed inset-x-0 top-11 bottom-0 flex overflow-hidden bg-background">
      <aside className="w-48 shrink-0 border-r border-border bg-muted/25 p-2.5 flex flex-col justify-between overflow-y-auto">
        <nav className="space-y-0.5">
          {navItems.map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => scrollToSection(item.id)}
              className={`w-full flex items-center gap-2.5 px-3 py-2 rounded-lg text-xs font-medium transition-colors text-left ${
                section === item.id ? 'bg-primary/12 text-primary dark:bg-primary/18 dark:text-primary' : 'text-muted-foreground hover:text-foreground hover:bg-accent/70'
              }`}
            >
              {item.icon}<span className="truncate">{item.label}</span>
            </button>
          ))}
        </nav>
        <div className="pt-3 border-t border-border/60">
          <Button variant="ghost" size="xs" onClick={loadAll} className="w-full justify-start text-muted-foreground hover:text-foreground">
            <RefreshCw className={`w-3 h-3 ${loading ? 'animate-spin' : ''}`} />{t('settings.refreshStatus')}
          </Button>
        </div>
      </aside>

      <div ref={scrollPaneRef} onScroll={handleRightScroll} className="flex-1 overflow-y-auto px-6 py-5 scroll-smooth">
        <div className="max-w-2xl space-y-8 pb-20">
          <SectionBlock title={meta.general.label} desc={meta.general.desc} sectionRef={(el) => { sectionRefs.current.general = el }}>
            <div className="space-y-4">
              <div className="space-y-1.5">
                <label className="block text-xs font-medium text-foreground">{zh ? '显示语言' : 'Display Language'}</label>
                <div className="max-w-sm">
                  <Select value={preference} onValueChange={(v) => setPreference(v as LanguagePreference)}>
                    <SelectTrigger className="bg-card"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      <SelectItem value="auto">{zh ? '跟随系统' : 'Follow System'}</SelectItem>
                      <SelectItem value="zh-CN">简体中文</SelectItem>
                      <SelectItem value="en-US">English</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <p className="text-[11px] text-muted-foreground">{zh ? '切换后立即生效，并同步更新系统托盘菜单语言' : 'Applies immediately and syncs the native system tray menu'}</p>
              </div>

              <div className="space-y-2">
                <label className="block text-xs font-medium text-foreground">{zh ? '外观主题' : 'Appearance'}</label>
                <div className="grid grid-cols-2 gap-3 max-w-sm">
                  {([
                    { id: 'dark' as const, label: zh ? '深色模式' : 'Dark', icon: <Moon className="w-3.5 h-3.5 text-muted-foreground" />, box: 'bg-[#18181b] border-[#2e2e34]', dot: 'bg-zinc-600', bar: 'bg-zinc-700', accent: 'bg-sky-500/60' },
                    { id: 'light' as const, label: zh ? '浅色模式' : 'Light', icon: <Sun className="w-3.5 h-3.5 text-muted-foreground" />, box: 'bg-[#f5f4f0] border-[#dfddd6]', dot: 'bg-stone-400', bar: 'bg-stone-300', accent: 'bg-sky-500/70' },
                  ]).map((opt) => (
                    <button
                      key={opt.id}
                      type="button"
                      onClick={() => onThemeChange(opt.id)}
                      className={`rounded-lg border p-2.5 text-left transition-all ${theme === opt.id ? 'border-primary ring-1 ring-primary/40 bg-primary/5' : 'border-border bg-card hover:border-foreground/25'}`}
                    >
                      <div className={`h-10 rounded border p-1.5 flex flex-col justify-between mb-2 ${opt.box}`}>
                        <div className="flex items-center gap-1"><span className={`w-1.5 h-1.5 rounded-full ${opt.dot}`} /><span className={`w-8 h-1.5 rounded ${opt.bar}`} /></div>
                        <div className={`w-14 h-1.5 rounded ${opt.accent}`} />
                      </div>
                      <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">{opt.icon}<span>{opt.label}</span></div>
                    </button>
                  ))}
                </div>
              </div>

              <form onSubmit={handleSaveSettings} className="pt-4 border-t border-border/70 space-y-3">
                <div className="flex items-center justify-between gap-3">
                  <div>
                    <div className="text-xs font-medium text-foreground">{t('settings.globalProxyTitle')}</div>
                    <div className="text-[11px] text-muted-foreground">{t('settings.globalProxyDesc')}</div>
                  </div>
                  <Switch checked={Boolean(settings.default_proxy_enabled)} onCheckedChange={(v) => setSettings({ ...settings, default_proxy_enabled: v })} />
                </div>
                {settings.default_proxy_enabled && (
                  <div className="max-w-md space-y-1">
                    <label className="block text-[11px] font-medium text-muted-foreground">{t('settings.defaultProxyUrlLabel')}</label>
                    <Input value={settings.default_proxy_url || ''} onChange={(e) => setSettings({ ...settings, default_proxy_url: e.target.value })} placeholder={t('settings.defaultProxyUrlPlaceholder')} className="font-mono bg-card" />
                  </div>
                )}
                <div><Button type="submit" size="sm" disabled={savingSettings}>{saveIcon}{t('common.save')}</Button></div>
              </form>
            </div>
          </SectionBlock>

          <SectionBlock title={meta.approval.label} desc={meta.approval.desc} sectionRef={(el) => { sectionRefs.current.approval = el }}>
            <form onSubmit={handleSaveSettings} className="space-y-4">
              <div className="space-y-1.5 max-w-md">
                <label className="block text-xs font-medium text-foreground">{zh ? '默认审批策略' : 'Default Approval Policy'}</label>
                <Select value={currentApprovalPolicy} onValueChange={(v) => setSettings({ ...settings, default_approval_policy: v as ApprovalPolicy })}>
                  <SelectTrigger className="bg-card"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem value="auto">{t('approval.autoPolicy')}</SelectItem>
                    <SelectItem value="read-only">{t('approval.readOnlyPolicy')}</SelectItem>
                    <SelectItem value="always">{t('approval.alwaysPolicy')}</SelectItem>
                  </SelectContent>
                </Select>
                <p className="text-[11px] text-muted-foreground">{approvalPolicyDesc}</p>
              </div>
              <div className="space-y-1.5 max-w-[200px]">
                <label className="block text-xs font-medium text-foreground">{t('approval.timeoutSec')}</label>
                <Input type="number" min={10} max={600} value={settings.approval_timeout_sec ?? 60} onChange={(e) => setSettings({ ...settings, approval_timeout_sec: Number(e.target.value) })} className="font-mono bg-card" />
              </div>
              <div className="flex items-center justify-between gap-4 rounded-lg border border-border bg-card px-3.5 py-2.5 max-w-lg">
                <div>
                  <div className="text-xs font-medium text-foreground">{t('approval.autoFocusTitle')}</div>
                  <div className="text-[11px] text-muted-foreground">{t('approval.autoFocusDesc')}</div>
                </div>
                <Switch checked={settings.approval_auto_focus ?? true} onCheckedChange={(v) => setSettings({ ...settings, approval_auto_focus: v })} />
              </div>
              <div><Button type="submit" size="sm" disabled={savingSettings}>{saveIcon}{t('settings.savePolicy')}</Button></div>
            </form>
          </SectionBlock>

          <SectionBlock title={meta.guard.label} desc={meta.guard.desc} sectionRef={(el) => { sectionRefs.current.guard = el }}>
            <div className="space-y-4">
              <form onSubmit={handleSaveSettings} className="rounded-lg border border-border bg-card p-3.5 space-y-3">
                <div className="text-xs font-medium text-foreground">{t('settings.limitsTitle')}</div>
                <div className="grid grid-cols-2 sm:grid-cols-3 gap-2.5">
                  {LIMIT_FIELDS.map((f) => (
                    <div key={f.key}>
                      <label className="block text-[11px] text-muted-foreground mb-1">{t(f.labelKey)}</label>
                      <Input type="number" min={f.min} value={settings[f.key]} onChange={(e) => setSettings({ ...settings, [f.key]: Number(e.target.value) })} className="font-mono" />
                    </div>
                  ))}
                </div>
                <div className="flex justify-end"><Button type="submit" size="sm" disabled={savingSettings}>{saveIcon}{t('settings.savePolicy')}</Button></div>
              </form>
              <GuardRulesCard rules={rules} connections={connections} onRulesChange={setRules} />
            </div>
          </SectionBlock>

          <SectionBlock title={meta.vault.label} desc={meta.vault.desc} sectionRef={(el) => { sectionRefs.current.vault = el }}>
            <VaultMasterPasswordCard vault={vault} onVaultChange={setVault} onVaultLocked={onVaultLocked} />
          </SectionBlock>

          <SectionBlock title={meta.migration.label} desc={meta.migration.desc} sectionRef={(el) => { sectionRefs.current.migration = el }}>
            <MigrationPanel onImported={() => { void loadAll(); onDataChanged() }} />
          </SectionBlock>

          <SectionBlock title={meta.daemon.label} desc={meta.daemon.desc} sectionRef={(el) => { sectionRefs.current.daemon = el }}>
            <DaemonStatusCard daemon={daemon} />
          </SectionBlock>
        </div>
      </div>
    </div>
  )
}
