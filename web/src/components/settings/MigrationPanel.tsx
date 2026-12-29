import React, { useRef, useState } from 'react'
import { Check, Copy, Download, Loader2, Lock, Upload } from 'lucide-react'
import { api, ApiError } from '../../api/client'
import { copyToClipboard } from '../../utils/format'
import { useI18n } from '../../i18n'
import { useToast } from '../Toast'
import { SecretInput } from '../SecretInput'
import { Button } from '../ui/button'
import { Switch } from '../ui/switch'
import { Textarea } from '../ui/textarea'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select'

const ENCRYPTED_PREFIX = 'TUNNO-MIGRATION-V1:'

export const MigrationPanel: React.FC<{ onImported: () => void }> = ({ onImported }) => {
  const { locale } = useI18n()
  const zh = locale === 'zh-CN'
  const toast = useToast()
  const [tab, setTab] = useState<'export' | 'import'>('export')
  const [includeSecrets, setIncludeSecrets] = useState(true)
  const [includeRules, setIncludeRules] = useState(true)
  const [includeSettings, setIncludeSettings] = useState(true)
  const [exportPassphrase, setExportPassphrase] = useState('')
  const [exporting, setExporting] = useState(false)
  const [exportedText, setExportedText] = useState('')
  const [exportSummary, setExportSummary] = useState('')
  const [copied, setCopied] = useState(false)
  const [importText, setImportText] = useState('')
  const [importPassphrase, setImportPassphrase] = useState('')
  const [conflictMode, setConflictMode] = useState<'skip' | 'overwrite'>('skip')
  const [importing, setImporting] = useState(false)
  const fileInputRef = useRef<HTMLInputElement | null>(null)

  const isImportEncrypted = importText.trim().startsWith(ENCRYPTED_PREFIX)

  const runExport = async (): Promise<string | null> => {
    setExporting(true)
    try {
      const res = await api.exportTransfer({
        include_secrets: includeSecrets, include_rules: includeRules,
        include_settings: includeSettings, passphrase: exportPassphrase.trim() || undefined,
      })
      setExportedText(res.text)
      setExportSummary(
        zh ? `${res.connection_count} 个连接 · ${res.group_count} 个分组 · ${res.rule_count} 条规则${res.encrypted ? '（已加密）' : ''}`
          : `${res.connection_count} connections · ${res.group_count} groups · ${res.rule_count} rules${res.encrypted ? ' (encrypted)' : ''}`
      )
      return res.text
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : zh ? '导出失败' : 'Export failed')
      return null
    } finally { setExporting(false) }
  }

  const copyText = async (text: string) => {
    await copyToClipboard(text)
    setCopied(true)
    setTimeout(() => setCopied(false), 1800)
    toast.success(zh ? '迁移文本已复制到剪贴板' : 'Migration text copied to clipboard')
  }

  const handleGenerateAndCopy = async () => {
    const text = await runExport()
    if (text) await copyText(text)
  }

  const handleDownloadFile = async () => {
    const text = exportedText || (await runExport())
    if (!text) return
    const url = URL.createObjectURL(new Blob([text], { type: 'text/plain;charset=utf-8' }))
    const a = document.createElement('a')
    a.href = url
    a.download = `tunno-migration-${new Date().toISOString().slice(0, 10)}.${text.startsWith(ENCRYPTED_PREFIX) ? 'txt' : 'json'}`
    a.click()
    URL.revokeObjectURL(url)
    toast.success(zh ? '已下载迁移文件' : 'Migration file downloaded')
  }

  const handleSelectFile = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    const reader = new FileReader()
    reader.onload = () => {
      if (typeof reader.result === 'string') {
        setImportText(reader.result)
        toast.info(zh ? `已载入文件：${file.name}` : `Loaded file: ${file.name}`)
      }
    }
    reader.readAsText(file)
  }

  const handleImport = async () => {
    if (!importText.trim()) { toast.error(zh ? '请先粘贴迁移文本或选择文件' : 'Paste migration text or choose a file first'); return }
    if (isImportEncrypted && !importPassphrase.trim()) { toast.error(zh ? '该迁移文本已加密，请输入迁移口令' : 'Passphrase is required for encrypted text'); return }
    setImporting(true)
    try {
      const res = await api.importTransfer({ text: importText.trim(), passphrase: importPassphrase.trim() || undefined, conflict: conflictMode })
      toast.success(
        zh ? `导入完成：新增 ${res.created_connections}，覆盖 ${res.updated_connections}，跳过 ${res.skipped_connections}，规则 +${res.imported_rules}`
          : `Imported: ${res.created_connections} created, ${res.updated_connections} updated, ${res.skipped_connections} skipped, ${res.imported_rules} rules`
      )
      setImportText(''); setImportPassphrase(''); onImported()
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : zh ? '导入失败' : 'Import failed')
    } finally { setImporting(false) }
  }

  const exportSwitches = [
    { checked: includeSecrets, set: setIncludeSecrets, title: zh ? '包含密码与私钥凭证' : 'Include passwords & private keys', desc: zh ? '跨设备迁移建议开启，可搭配下方临时口令加密保护' : 'Recommended for device migration; optionally encrypt below' },
    { checked: includeRules, set: setIncludeRules, title: zh ? '包含自定义风控规则' : 'Include custom guard rules' },
    { checked: includeSettings, set: setIncludeSettings, title: zh ? '包含代理、授权、分组与界面设置' : 'Include proxy, approval, groups & UI settings' },
  ]

  return (
    <div className="space-y-4">
      <div className="inline-flex rounded-lg border border-border bg-muted/60 p-0.5">
        {(['export', 'import'] as const).map((k) => (
          <button
            key={k}
            type="button"
            onClick={() => setTab(k)}
            className={`px-3 py-1 rounded-md text-xs font-medium transition-colors ${tab === k ? 'bg-card text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground'}`}
          >
            {k === 'export' ? (zh ? '导出 / 复制' : 'Export / Copy') : (zh ? '导入 / 粘贴' : 'Import / Paste')}
          </button>
        ))}
      </div>

      {tab === 'export' ? (
        <div className="space-y-3.5">
          <div className="rounded-lg border border-border bg-card divide-y divide-border/70">
            {exportSwitches.map((s) => (
              <div key={s.title} className="flex items-center justify-between gap-3 px-3.5 py-2.5">
                {s.desc ? (
                  <div>
                    <div className="text-xs font-medium text-foreground">{s.title}</div>
                    <div className="text-[11px] text-muted-foreground">{s.desc}</div>
                  </div>
                ) : <span className="text-xs text-foreground">{s.title}</span>}
                <Switch checked={s.checked} onCheckedChange={(v) => { s.set(v); setExportedText('') }} />
              </div>
            ))}
            <div className="px-3.5 py-2.5 space-y-1.5">
              <label className="block text-[11px] font-medium text-muted-foreground">
                {zh ? '临时加密口令（可选，留空则导出明文 JSON）' : 'Temporary passphrase (optional; leave blank for plain JSON)'}
              </label>
              <SecretInput
                value={exportPassphrase}
                onChange={(v) => { setExportPassphrase(v); setExportedText('') }}
                placeholder={zh ? '设置口令后使用 AES-256-GCM 加密打包' : 'Encrypts payload with AES-256-GCM'}
              />
            </div>
          </div>

          <div className="flex items-center gap-2 flex-wrap">
            <Button type="button" size="sm" onClick={() => void handleGenerateAndCopy()} disabled={exporting}>
              {exporting ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : copied ? <Check className="w-3.5 h-3.5" /> : <Copy className="w-3.5 h-3.5" />}
              {zh ? '生成并一键复制' : 'Generate & Copy'}
            </Button>
            <Button type="button" variant="outline" size="sm" onClick={() => void handleDownloadFile()} disabled={exporting}>
              <Download className="w-3.5 h-3.5" />{zh ? '下载迁移文件' : 'Download File'}
            </Button>
            {exportSummary && <span className="text-[11px] text-muted-foreground ml-auto">{exportSummary}</span>}
          </div>

          {exportedText && (
            <div className="space-y-1">
              <div className="flex items-center justify-between">
                <span className="text-[11px] text-muted-foreground">{zh ? '迁移文本预览' : 'Payload preview'}</span>
                <button type="button" onClick={() => void copyText(exportedText)} className="text-[11px] text-primary hover:underline inline-flex items-center gap-1">
                  <Copy className="w-3 h-3" />{zh ? '复制' : 'Copy'}
                </button>
              </div>
              <Textarea readOnly rows={6} value={exportedText} className="font-mono text-[11px] bg-muted/40" />
            </div>
          )}
        </div>
      ) : (
        <div className="space-y-3">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs text-muted-foreground">
              {zh ? '直接粘贴迁移文本（支持明文 JSON 或加密串），也可选择文件：' : 'Paste exported JSON or encrypted migration text, or choose a file:'}
            </span>
            <input ref={fileInputRef} type="file" accept=".json,.txt,text/plain,application/json" className="hidden" onChange={handleSelectFile} />
            <Button type="button" variant="outline" size="xs" onClick={() => fileInputRef.current?.click()}>
              <Upload className="w-3 h-3" />{zh ? '选择文件' : 'Choose File'}
            </Button>
          </div>
          <Textarea
            rows={6}
            value={importText}
            onChange={(e) => setImportText(e.target.value)}
            placeholder={zh ? '粘贴 TUNNO-MIGRATION-V1:... 或导出的 JSON 内容' : 'Paste TUNNO-MIGRATION-V1:... or exported JSON here'}
            className="font-mono text-[11px]"
          />
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[11px] font-medium text-muted-foreground mb-1">{zh ? '同名连接冲突处理' : 'On duplicate alias'}</label>
              <Select value={conflictMode} onValueChange={(v) => setConflictMode(v as 'skip' | 'overwrite')}>
                <SelectTrigger className="bg-card"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value="skip">{zh ? '跳过已存在的连接' : 'Skip existing connections'}</SelectItem>
                  <SelectItem value="overwrite">{zh ? '覆盖已存在的连接' : 'Overwrite existing connections'}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            {isImportEncrypted && (
              <div>
                <label className="block text-[11px] font-medium text-amber-600 dark:text-amber-400 mb-1 flex items-center gap-1">
                  <Lock className="w-3 h-3" />{zh ? '迁移口令' : 'Migration passphrase'}
                </label>
                <SecretInput value={importPassphrase} onChange={setImportPassphrase} placeholder={zh ? '输入导出时设置的口令' : 'Enter export passphrase'} />
              </div>
            )}
          </div>
          <div>
            <Button type="button" size="sm" onClick={() => void handleImport()} disabled={importing || !importText.trim()}>
              {importing && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              <Upload className="w-3.5 h-3.5" />{zh ? '立即导入' : 'Import Now'}
            </Button>
          </div>
        </div>
      )}
    </div>
  )
}
