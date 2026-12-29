import React, { useEffect, useState } from 'react'
import { X, Zap, Copy, Check, Terminal, Cpu, FileCode2, FolderOutput, Loader2 } from 'lucide-react'
import { api, ApiError } from '../api/client'
import type { PromptsResponse } from '../types/api'
import { copyToClipboard } from '../utils/format'
import { useI18n } from '../i18n'
import { useToast } from './Toast'

type TabKey = 'prompts' | 'mcp' | 'rules'
const RULE_TARGET_FILES: Record<string, { name: string; file: string; descKey: 'connectAI.ruleClaudeDesc' | 'connectAI.ruleCursorDesc' | 'connectAI.ruleAgentsDesc' | 'connectAI.ruleSkillDesc' }> = {
  claude: { name: 'Claude Code', file: 'CLAUDE.md', descKey: 'connectAI.ruleClaudeDesc' },
  cursor: { name: 'Cursor', file: '.cursor/rules/tunno.mdc', descKey: 'connectAI.ruleCursorDesc' },
  agents: { name: 'Codex / AGENTS.md', file: 'AGENTS.md', descKey: 'connectAI.ruleAgentsDesc' },
  skill: { name: 'Agent Skill', file: '.agents/skills/tunno/SKILL.md', descKey: 'connectAI.ruleSkillDesc' },
}

export const ConnectAIModal: React.FC<{ open: boolean; onClose: () => void }> = ({ open, onClose }) => {
  const toast = useToast()
  const { locale, t } = useI18n()
  const [tab, setTab] = useState<TabKey>('prompts')
  const [loading, setLoading] = useState(false)
  const [prompts, setPrompts] = useState<PromptsResponse | null>(null)
  const [copiedKey, setCopiedKey] = useState<string | null>(null)
  const [mcpMode, setMcpMode] = useState<'stdio' | 'http'>('stdio')
  const [ruleTarget, setRuleTarget] = useState('claude')
  const [ruleDir, setRuleDir] = useState('.')
  const [generating, setGenerating] = useState(false)
  const [generatedRule, setGeneratedRule] = useState<{ path: string; content: string } | null>(null)

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  useEffect(() => {
    if (!open) return
    let active = true
    setLoading(true)
    api.getPrompts().then((r) => active && setPrompts(r)).catch(() => {}).finally(() => active && setLoading(false))
    return () => { active = false }
  }, [open])

  if (!open) return null

  const cliPrompt = locale === 'en-US' ? t('connectAI.fallbackCliPrompt') : prompts?.cli_prompt || t('connectAI.fallbackCliPrompt')
  const mcpPrompt = locale === 'en-US' ? t('connectAI.fallbackMcpPrompt') : prompts?.mcp_prompt || t('connectAI.fallbackMcpPrompt')
  const mcpStdioJson = JSON.stringify(prompts?.mcp_config_stdio || { mcpServers: { tunno: { command: 'tun', args: ['mcp'] } } }, null, 2)
  const mcpHttpJson = JSON.stringify(prompts?.mcp_config_http || { mcpServers: { tunno: { url: 'http://127.0.0.1:45678/mcp' } } }, null, 2)
  const ruleTargets = prompts?.rule_targets?.length ? prompts.rule_targets : ['claude', 'cursor', 'agents', 'skill']

  const handleCopy = async (key: string, text: string) => {
    if (await copyToClipboard(text)) {
      setCopiedKey(key)
      toast.success(t('common.copied'))
      window.setTimeout(() => setCopiedKey(null), 1800)
    } else toast.error(t('common.copyFailed'))
  }

  const handleGenerateRule = async () => {
    setGenerating(true)
    try {
      const res = await api.generateRule(ruleTarget, ruleDir.trim() || '.')
      setGeneratedRule(res)
      toast.success(t('connectAI.ruleGenerated', { path: res.path }))
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t('connectAI.ruleGenerateFailed'))
    } finally { setGenerating(false) }
  }

  const tabs: Array<{ key: TabKey; icon: React.ReactNode; label: string }> = [
    { key: 'prompts', icon: <Terminal className="w-4 h-4" />, label: t('connectAI.tabPrompts') },
    { key: 'mcp', icon: <Cpu className="w-4 h-4" />, label: t('connectAI.tabMcp') },
    { key: 'rules', icon: <FileCode2 className="w-4 h-4" />, label: t('connectAI.tabRules') },
  ]

  const promptCards = [
    { key: 'cli', title: t('connectAI.templateATitle'), desc: t('connectAI.templateADesc'), text: cliPrompt, primary: true, btnLabel: t('connectAI.copyOneClick') },
    { key: 'mcp-prompt', title: t('connectAI.templateBTitle'), desc: t('connectAI.templateBDesc'), text: mcpPrompt, primary: false, btnLabel: t('connectAI.copyPrompt') },
  ]

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-sm p-4">
      <div className="w-full max-w-3xl max-h-[88vh] flex flex-col rounded-2xl border border-[#e0ddd6] dark:border-[#2e2e34] bg-[#faf9f6] dark:bg-[#202024] shadow-2xl overflow-hidden">
        <div className="flex items-center justify-between px-6 py-4 border-b border-[#e0ddd6] dark:border-[#2e2e34]">
          <div className="flex items-center gap-3">
            <div className="w-9 h-9 rounded-xl bg-gradient-to-br from-indigo-500 to-cyan-500 flex items-center justify-center text-white shadow-lg shadow-indigo-500/20">
              <Zap className="w-5 h-5" />
            </div>
            <div>
              <h2 className="text-base font-semibold text-[#1d1d1f] dark:text-white">{t('connectAI.title')}</h2>
              <p className="text-xs text-[#787671] dark:text-[#96969f]">{t('connectAI.subtitle')}</p>
            </div>
          </div>
          <button onClick={onClose} className="p-1.5 rounded-lg text-[#94928c] hover:text-[#3f3e3b] dark:hover:text-slate-200 hover:bg-[#eae8e2] dark:hover:bg-[#2a2a30] transition-colors">
            <X className="w-5 h-5" />
          </button>
        </div>

        <div className="flex gap-1 px-6 pt-3 border-b border-[#e0ddd6] dark:border-[#2e2e34] bg-[#ebe9e4]/85 dark:bg-[#161618]/60">
          {tabs.map((x) => (
            <button
              key={x.key}
              onClick={() => setTab(x.key)}
              className={`inline-flex items-center gap-2 px-4 py-2.5 text-sm font-medium border-b-2 transition-colors ${
                tab === x.key ? 'border-indigo-500 text-indigo-600 dark:text-indigo-400' : 'border-transparent text-[#787671] hover:text-slate-800 dark:text-[#96969f] dark:hover:text-slate-200'
              }`}
            >
              {x.icon}{x.label}
            </button>
          ))}
        </div>

        <div className="flex-1 overflow-y-auto p-6 space-y-5">
          {loading ? (
            <div className="flex items-center justify-center py-12 text-[#94928c] gap-2 text-sm">
              <Loader2 className="w-4 h-4 animate-spin" />{t('connectAI.loadingTemplates')}
            </div>
          ) : tab === 'prompts' ? (
            promptCards.map((c) => (
              <div key={c.key} className="rounded-xl border border-[#e0ddd6] dark:border-[#2e2e34] bg-[#f1f0ec] dark:bg-[#161618] overflow-hidden">
                <div className="flex items-center justify-between px-4 py-3 border-b border-[#e0ddd6] dark:border-[#2e2e34]">
                  <div>
                    <h3 className="text-sm font-medium text-[#1d1d1f] dark:text-white">{c.title}</h3>
                    <p className="text-xs text-[#787671] dark:text-[#96969f]">{c.desc}</p>
                  </div>
                  <button
                    onClick={() => handleCopy(c.key, c.text)}
                    className={c.primary
                      ? 'inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 text-xs font-medium text-white transition-colors'
                      : 'inline-flex items-center gap-1.5 rounded-lg border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#28282e] hover:bg-[#eae8e2] dark:hover:bg-slate-700 px-3 py-1.5 text-xs font-medium text-[#3f3e3b] dark:text-[#dcdce1] transition-colors'}
                  >
                    {copiedKey === c.key ? <><Check className={`w-3.5 h-3.5 ${c.primary ? '' : 'text-emerald-500'}`} />{t('common.copied')}</> : <><Copy className="w-3.5 h-3.5" />{c.btnLabel}</>}
                  </button>
                </div>
                <pre className="p-4 text-xs font-mono leading-relaxed text-[#3f3e3b] dark:text-[#c8c8cf] whitespace-pre-wrap overflow-x-auto">{c.text}</pre>
              </div>
            ))
          ) : tab === 'mcp' ? (
            <div className="space-y-4">
              <div className="flex items-center justify-between">
                <div className="inline-flex rounded-lg border border-[#e0ddd6] dark:border-[#2e2e34] bg-[#eae8e2] dark:bg-[#19191c] p-1">
                  {(['stdio', 'http'] as const).map((m) => (
                    <button
                      key={m}
                      onClick={() => setMcpMode(m)}
                      className={`px-3 py-1.5 rounded-md text-xs font-medium transition-colors ${
                        mcpMode === m ? 'bg-[#faf9f6] dark:bg-[#28282e] text-[#1d1d1f] dark:text-white shadow-sm' : 'text-[#787671] hover:text-slate-800 dark:text-[#96969f]'
                      }`}
                    >
                      {m === 'stdio' ? t('connectAI.mcpStdioMode') : t('connectAI.mcpHttpMode')}
                    </button>
                  ))}
                </div>
                <button
                  onClick={() => handleCopy(`mcp-${mcpMode}`, mcpMode === 'stdio' ? mcpStdioJson : mcpHttpJson)}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 text-xs font-medium text-white transition-colors"
                >
                  {copiedKey === `mcp-${mcpMode}` ? <><Check className="w-3.5 h-3.5" />{t('connectAI.copiedJson')}</> : <><Copy className="w-3.5 h-3.5" />{t('connectAI.copyConfigJson')}</>}
                </button>
              </div>
              <p className="text-xs text-[#787671] dark:text-[#96969f]">{mcpMode === 'stdio' ? t('connectAI.mcpStdioDesc') : t('connectAI.mcpHttpDesc')}</p>
              <pre className="rounded-xl border border-[#e0ddd6] dark:border-[#2e2e34] bg-[#f1f0ec] dark:bg-[#161618] p-4 text-xs font-mono leading-relaxed text-emerald-700 dark:text-emerald-300 overflow-x-auto">
                {mcpMode === 'stdio' ? mcpStdioJson : mcpHttpJson}
              </pre>
            </div>
          ) : (
            <div className="space-y-4">
              <div>
                <label className="block text-xs font-medium text-[#5c5b57] dark:text-[#c8c8cf] mb-2">{t('connectAI.selectRuleTarget')}</label>
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
                  {ruleTargets.map((targetKey) => {
                    const meta = RULE_TARGET_FILES[targetKey]
                    const selected = ruleTarget === targetKey
                    return (
                      <button
                        key={targetKey}
                        onClick={() => setRuleTarget(targetKey)}
                        title={meta ? t(meta.descKey) : ''}
                        className={`text-left rounded-xl border p-3 transition-all ${
                          selected ? 'border-indigo-500 bg-indigo-500/10 ring-1 ring-indigo-500/40' : 'border-[#e0ddd6] dark:border-[#2e2e34] hover:border-[#d8d5cd] dark:hover:border-slate-700 bg-[#ebe9e4]/75 dark:bg-[#161618]'
                        }`}
                      >
                        <div className="text-sm font-medium text-[#1d1d1f] dark:text-white">{meta?.name || targetKey}</div>
                        <div className="text-[11px] font-mono text-indigo-600 dark:text-indigo-400 mt-0.5 truncate">{meta?.file || targetKey}</div>
                      </button>
                    )
                  })}
                </div>
              </div>
              <div>
                <label className="block text-xs font-medium text-[#5c5b57] dark:text-[#c8c8cf] mb-1.5">{t('connectAI.targetDirLabel')}</label>
                <div className="flex gap-2">
                  <input
                    type="text"
                    value={ruleDir}
                    onChange={(e) => setRuleDir(e.target.value)}
                    placeholder="/path/to/your/project"
                    className="flex-1 rounded-lg border border-[#d8d5cd] dark:border-[#34343b] bg-[#faf9f6] dark:bg-[#19191c] px-3 py-2 text-sm font-mono text-[#1d1d1f] dark:text-[#ececef] focus:outline-none focus:ring-2 focus:ring-indigo-500"
                  />
                  <button
                    onClick={handleGenerateRule}
                    disabled={generating}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-4 py-2 text-sm font-medium text-white transition-colors shrink-0"
                  >
                    {generating ? <Loader2 className="w-4 h-4 animate-spin" /> : <FolderOutput className="w-4 h-4" />}
                    {t('connectAI.generateRule')}
                  </button>
                </div>
              </div>
              {generatedRule && (
                <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/5 overflow-hidden">
                  <div className="flex items-center justify-between px-4 py-2.5 border-b border-emerald-500/20">
                    <span className="text-xs font-mono text-emerald-600 dark:text-emerald-400 truncate">{t('connectAI.writtenTo', { path: generatedRule.path })}</span>
                    <button onClick={() => handleCopy('gen-rule', generatedRule.content)} className="inline-flex items-center gap-1 text-xs text-emerald-600 dark:text-emerald-400 hover:underline">
                      <Copy className="w-3.5 h-3.5" />{t('connectAI.copyContent')}
                    </button>
                  </div>
                  <pre className="p-4 text-xs font-mono text-[#3f3e3b] dark:text-[#c8c8cf] whitespace-pre-wrap max-h-60 overflow-y-auto">{generatedRule.content}</pre>
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
