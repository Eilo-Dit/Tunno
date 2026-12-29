import React, { useState } from 'react'
import { Shield, Plus, Trash2, Loader2 } from 'lucide-react'
import { api, ApiError } from '../../api/client'
import type { Connection, GuardRule } from '../../types/api'
import { useI18n } from '../../i18n'
import { useToast } from '../Toast'
import { Switch } from '../ui/switch'
import { Button } from '../ui/button'
import { Input } from '../ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select'

interface GuardRulesCardProps {
  rules: GuardRule[]
  connections: Connection[]
  onRulesChange: React.Dispatch<React.SetStateAction<GuardRule[]>>
}

export const GuardRulesCard: React.FC<GuardRulesCardProps> = ({ rules, connections, onRulesChange }) => {
  const { t } = useI18n()
  const toast = useToast()
  const [scope, setScope] = useState('global')
  const [target, setTarget] = useState('ssh')
  const [pattern, setPattern] = useState('')
  const [desc, setDesc] = useState('')
  const [adding, setAdding] = useState(false)

  const handleToggle = async (rule: GuardRule) => {
    try {
      const updated = await api.patchGuardRule(rule.id, { enabled: !rule.enabled })
      onRulesChange((prev) => prev.map((r) => (r.id === rule.id ? updated : r)))
      toast.success(updated.enabled ? t('settings.ruleEnabled') : t('settings.ruleDisabled'))
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t('settings.ruleUpdateFailed'))
    }
  }

  const handleAdd = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!pattern.trim()) { toast.error(t('settings.patternRequired')); return }
    setAdding(true)
    try {
      const created = await api.createGuardRule({ scope, target_type: target, pattern: pattern.trim(), description: desc.trim() })
      onRulesChange((prev) => [created, ...prev])
      setPattern(''); setDesc('')
      toast.success(t('settings.ruleAdded'))
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t('settings.ruleAddFailed'))
    } finally { setAdding(false) }
  }

  const handleDelete = async (rule: GuardRule) => {
    try {
      await api.deleteGuardRule(rule.id)
      onRulesChange((prev) => prev.filter((r) => r.id !== rule.id))
      toast.success(t('settings.ruleDeleted'))
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t('settings.ruleDeleteFailed'))
    }
  }

  const scopeLabel = (s: string) => {
    if (s === 'global') return t('settings.scopeGlobalLabel')
    const found = connections.find((c) => c.id === s)
    return found ? t('settings.scopeConnLabel', { alias: found.alias }) : s
  }

  return (
    <section className="rounded-2xl border border-border bg-card overflow-hidden shadow-sm">
      <div className="px-5 py-4 border-b border-border flex items-center gap-2.5">
        <Shield className="w-5 h-5 text-indigo-500 shrink-0" />
        <div>
          <h2 className="text-sm font-semibold text-foreground">{t('settings.guardRulesTitle')}</h2>
          <p className="text-xs text-muted-foreground">{t('settings.guardRulesDesc')}</p>
        </div>
      </div>

      <form onSubmit={handleAdd} className="p-4 border-b border-border bg-muted/40 grid grid-cols-1 sm:grid-cols-12 gap-2.5 items-center">
        <div className="sm:col-span-2">
          <Select value={scope} onValueChange={setScope}>
            <SelectTrigger><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="global">{t('settings.scopeGlobal')}</SelectItem>
              {connections.map((c) => <SelectItem key={c.id} value={c.id}>{t('settings.scopeOnlyConn', { alias: c.alias })}</SelectItem>)}
            </SelectContent>
          </Select>
        </div>
        <div className="sm:col-span-2">
          <Select value={target} onValueChange={setTarget}>
            <SelectTrigger><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="ssh">SSH</SelectItem>
              <SelectItem value="sql">SQL</SelectItem>
              <SelectItem value="redis">Redis</SelectItem>
              <SelectItem value="all">{t('settings.targetAll')}</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div className="sm:col-span-4">
          <Input type="text" value={pattern} onChange={(e) => setPattern(e.target.value)} placeholder={t('settings.patternPlaceholder')} className="font-mono" />
        </div>
        <div className="sm:col-span-2">
          <Input type="text" value={desc} onChange={(e) => setDesc(e.target.value)} placeholder={t('settings.descPlaceholder')} />
        </div>
        <Button type="submit" disabled={adding} size="sm" className="sm:col-span-2 w-full">
          {adding ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Plus className="w-3.5 h-3.5" />}
          {t('settings.addRule')}
        </Button>
      </form>

      <div className="overflow-x-auto">
        <table className="w-full text-left border-collapse text-xs">
          <thead className="bg-muted/50 border-b border-border text-[11px] text-muted-foreground">
            <tr>
              <th className="py-2.5 px-4 w-16">{t('settings.colStatus')}</th>
              <th className="py-2.5 px-3 w-28">{t('settings.colScope')}</th>
              <th className="py-2.5 px-3 w-20">{t('settings.colTargetType')}</th>
              <th className="py-2.5 px-3">{t('settings.colPattern')}</th>
              <th className="py-2.5 px-3">{t('settings.colDesc')}</th>
              <th className="py-2.5 px-4 w-20 text-right">{t('settings.colActions')}</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border/70">
            {rules.map((rule) => (
              <tr key={rule.id} className="hover:bg-muted/40">
                <td className="py-2.5 px-4">
                  <Switch checked={rule.enabled} onCheckedChange={() => void handleToggle(rule)} title={rule.enabled ? t('settings.clickDisable') : t('settings.clickEnable')} />
                </td>
                <td className="py-2.5 px-3 text-foreground/85">{scopeLabel(rule.scope)}</td>
                <td className="py-2.5 px-3">
                  <span className="font-mono uppercase px-1.5 py-0.5 rounded bg-muted text-[11px] text-foreground/80">{rule.target_type}</span>
                </td>
                <td className="py-2.5 px-3 font-mono text-rose-600 dark:text-rose-400 break-all">{rule.pattern}</td>
                <td className="py-2.5 px-3 text-muted-foreground">
                  {rule.description || '-'}
                  {rule.is_builtin && <span className="ml-1.5 text-[10px] px-1.5 py-0.5 rounded bg-indigo-500/10 text-indigo-500">{t('settings.builtinBadge')}</span>}
                </td>
                <td className="py-2.5 px-4 text-right">
                  {!rule.is_builtin ? (
                    <button onClick={() => void handleDelete(rule)} title={t('settings.deleteCustomRuleTitle')} className="p-1 rounded text-muted-foreground hover:text-destructive hover:bg-destructive/10">
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  ) : <span className="text-[10px] text-muted-foreground">-</span>}
                </td>
              </tr>
            ))}
            {rules.length === 0 && (
              <tr><td colSpan={6} className="py-8 text-center text-muted-foreground">{t('settings.noRules')}</td></tr>
            )}
          </tbody>
        </table>
      </div>
    </section>
  )
}
