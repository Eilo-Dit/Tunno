import React, { useCallback, useEffect, useRef, useState } from 'react'
import { ShieldAlert, Terminal, FolderOpen, Clock, Cpu, Check, CheckCheck, X, Server, Layers, Loader2, FileCode2 } from 'lucide-react'
import { api, ApiError, getSessionToken } from '../api/client'
import type { ApprovalDecision, PendingApproval } from '../types/api'
import { useI18n } from '../i18n'
import { useToast } from './Toast'
import { Button } from './ui/button'
import { Badge } from './ui/badge'
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter } from './ui/dialog'

const isApproval = (x: unknown): x is PendingApproval => x !== null && typeof x === 'object' && 'id' in x
const parsePendingList = (raw: unknown): PendingApproval[] => {
  const arr = Array.isArray(raw) ? raw : raw && typeof raw === 'object' && 'pending' in raw ? (raw as { pending?: unknown }).pending : null
  return Array.isArray(arr) ? arr.filter(isApproval) : []
}
const parseApprovalItem = (raw: unknown): PendingApproval | null => {
  if (!raw || typeof raw !== 'object') return null
  if ('id' in raw && 'command' in raw) return raw as PendingApproval
  const inner = 'approval' in raw ? (raw as { approval?: unknown }).approval : null
  return isApproval(inner) ? inner : null
}
const parseResolvedId = (raw: unknown): string | null => {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as { id?: unknown; approval_id?: unknown }
  return typeof r.id === 'string' ? r.id : typeof r.approval_id === 'string' ? r.approval_id : null
}
const computeRemainingSec = (expiresAt: string, nowMs: number) => {
  const ts = Date.parse(expiresAt)
  return Number.isNaN(ts) ? 0 : Math.max(0, Math.ceil((ts - nowMs) / 1000))
}

export const ApprovalModal: React.FC<{ onPendingCountChange?: (count: number) => void }> = ({ onPendingCountChange }) => {
  const { t } = useI18n()
  const toast = useToast()
  const [queue, setQueue] = useState<PendingApproval[]>([])
  const [nowMs, setNowMs] = useState<number>(() => Date.now())
  const [submitting, setSubmitting] = useState<ApprovalDecision | null>(null)
  const reconnectRef = useRef<number | null>(null)

  const upsertApproval = useCallback((item: PendingApproval) => {
    setQueue((prev) => {
      const idx = prev.findIndex((p) => p.id === item.id)
      return idx >= 0 ? prev.map((p, i) => (i === idx ? item : p)) : [...prev, item]
    })
  }, [])
  const removeApproval = useCallback((id: string) => setQueue((prev) => prev.filter((p) => p.id !== id)), [])
  const fetchPending = useCallback(async () => {
    try {
      const list = await api.listApprovals()
      if (Array.isArray(list)) setQueue(list)
    } catch { /* ignore transient errors */ }
  }, [])

  useEffect(() => { onPendingCountChange?.(queue.length) }, [queue.length, onPendingCountChange])

  useEffect(() => {
    let closed = false
    let es: EventSource | null = null
    void fetchPending()
    const scheduleReconnect = () => {
      if (closed) return
      if (reconnectRef.current !== null) window.clearTimeout(reconnectRef.current)
      reconnectRef.current = window.setTimeout(() => { reconnectRef.current = null; void fetchPending(); connect() }, 3000)
    }
    const connect = () => {
      if (closed) return
      try {
        const token = getSessionToken()
        es = new EventSource(token ? `/api/events?token=${encodeURIComponent(token)}` : '/api/events', { withCredentials: true })
      } catch { scheduleReconnect(); return }
      es.addEventListener('connected', (ev: MessageEvent) => { try { setQueue(parsePendingList(JSON.parse(ev.data))) } catch { /* ignore */ } })
      es.addEventListener('approval_requested', (ev: MessageEvent) => {
        try {
          const item = parseApprovalItem(JSON.parse(ev.data))
          if (item) { upsertApproval(item); setNowMs(Date.now()) }
        } catch { /* ignore */ }
      })
      es.addEventListener('approval_resolved', (ev: MessageEvent) => {
        try {
          const id = parseResolvedId(JSON.parse(ev.data))
          if (id) removeApproval(id)
        } catch { /* ignore */ }
      })
      es.onerror = () => { es?.close(); es = null; scheduleReconnect() }
    }
    connect()
    return () => {
      closed = true
      if (reconnectRef.current !== null) { window.clearTimeout(reconnectRef.current); reconnectRef.current = null }
      es?.close()
    }
  }, [fetchPending, upsertApproval, removeApproval])

  useEffect(() => {
    if (queue.length === 0) return
    setNowMs(Date.now())
    const timer = window.setInterval(() => {
      const now = Date.now()
      setNowMs(now)
      setQueue((prev) => prev.filter((item) => { const ts = Date.parse(item.expires_at); return Number.isNaN(ts) || ts + 2000 > now }))
    }, 1000)
    return () => window.clearInterval(timer)
  }, [queue.length])

  const current = queue[0] ?? null
  const remainingSec = current ? computeRemainingSec(current.expires_at, nowMs) : 0

  const handleDecision = async (decision: ApprovalDecision) => {
    if (!current || submitting) return
    setSubmitting(decision)
    try {
      await api.resolveApproval(current.id, decision)
      removeApproval(current.id)
      if (decision === 'approve_once') toast.success(t('approval.approvedOnce'))
      else if (decision === 'approve_session') toast.success(t('approval.approvedSession'))
      else toast.info(t('approval.denied'))
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t('common.unknownError'))
      void fetchPending()
    } finally { setSubmitting(null) }
  }

  if (!current) return null
  const extraCount = queue.length - 1
  const isUrgent = remainingSec > 0 && remainingSec <= 10

  const renderBtn = (decision: ApprovalDecision, variant: 'destructive' | 'secondary' | 'default', icon: React.ReactNode, label: string) => (
    <Button type="button" variant={variant} size="sm" disabled={submitting !== null} onClick={() => void handleDecision(decision)}>
      {submitting === decision ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : icon}
      {label}
    </Button>
  )

  return (
    <Dialog open={Boolean(current)} onOpenChange={() => {}}>
      <DialogContent
        hideClose
        onEscapeKeyDown={(e) => e.preventDefault()}
        onPointerDownOutside={(e) => e.preventDefault()}
        onInteractOutside={(e) => e.preventDefault()}
        className="max-w-xl p-0 overflow-hidden border-amber-500/40"
      >
        <DialogHeader className="bg-amber-500/10 border-b border-amber-500/20 px-4 py-3">
          <div className="flex items-start justify-between gap-3">
            <div className="flex items-center gap-2.5 min-w-0">
              <div className="w-8 h-8 rounded-lg bg-amber-500/20 text-amber-600 dark:text-amber-400 flex items-center justify-center shrink-0">
                <ShieldAlert className="w-4 h-4" />
              </div>
              <div className="min-w-0">
                <div className="flex items-center gap-2 flex-wrap">
                  <DialogTitle className="text-sm font-semibold">{t('approval.title')}</DialogTitle>
                  {extraCount > 0 && (
                    <Badge variant="outline" className="border-amber-500/40 bg-amber-500/15 text-amber-700 dark:text-amber-300 text-[10px]">
                      {t('approval.queueCount', { count: extraCount })}
                    </Badge>
                  )}
                </div>
                <DialogDescription className="mt-0.5">{t('approval.subtitle')}</DialogDescription>
              </div>
            </div>
            <div className={`inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[11px] font-mono font-medium shrink-0 ${
              isUrgent ? 'border-destructive/40 bg-destructive/10 text-destructive animate-pulse' : 'border-border bg-background/80 text-muted-foreground'
            }`}>
              <Clock className="w-3 h-3" />
              <span>{t('approval.expiresIn', { sec: remainingSec })}</span>
            </div>
          </div>
        </DialogHeader>

        <div className="p-4 space-y-3 text-xs">
          <div className="rounded-lg border border-border bg-muted/40 p-3 space-y-2">
            <div className="flex items-center justify-between gap-2 flex-wrap">
              <div className="flex items-center gap-1.5">
                <span className="text-[11px] font-medium text-muted-foreground">{t('approval.callerApp')}:</span>
                <Badge variant="secondary" className="font-mono text-[11px] px-2 py-0.5 bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 border-indigo-500/30">
                  <Cpu className="w-3 h-3" />
                  {current.caller_app || current.source || 'Unknown'}
                </Badge>
                {current.caller_pid > 0 && <Badge variant="outline" className="font-mono text-[10px]">PID {current.caller_pid}</Badge>}
              </div>
              {current.source && <Badge variant="outline" className="font-mono uppercase text-[10px]">{current.source}</Badge>}
            </div>
            {current.caller_path && (
              <div className="flex items-start gap-2 text-[11px]">
                <FileCode2 className="w-3.5 h-3.5 text-muted-foreground shrink-0 mt-0.5" />
                <span className="text-muted-foreground shrink-0">{t('approval.callerPath')}:</span>
                <span className="font-mono text-foreground/90 break-all">{current.caller_path}</span>
              </div>
            )}
            {current.caller_cwd && (
              <div className="flex items-start gap-2 text-[11px]">
                <FolderOpen className="w-3.5 h-3.5 text-muted-foreground shrink-0 mt-0.5" />
                <span className="text-muted-foreground shrink-0">{t('approval.callerCwd')}:</span>
                <span className="font-mono text-foreground/90 break-all">{current.caller_cwd}</span>
              </div>
            )}
          </div>

          <div className="flex items-center justify-between gap-2 flex-wrap rounded-lg border border-border bg-card px-3 py-2">
            <div className="flex items-center gap-2 flex-wrap min-w-0">
              <Server className="w-3.5 h-3.5 text-muted-foreground shrink-0" />
              <span className="text-[11px] text-muted-foreground">{t('approval.target')}:</span>
              <span className="font-mono font-semibold text-foreground">{current.connection_alias}</span>
              <Badge variant="outline" className="font-mono uppercase text-[10px]">{current.connection_type}</Badge>
              {(current.connection_env || current.env) && (
                <Badge variant="secondary" className="text-[10px]"><Layers className="w-2.5 h-2.5" />{current.connection_env || current.env}</Badge>
              )}
              {current.action && <Badge variant="outline" className="font-mono text-[10px]">{current.action}</Badge>}
            </div>
            <Badge
              variant={current.is_write ? 'destructive' : 'secondary'}
              className={current.is_write ? 'text-[10px] font-medium' : 'text-[10px] font-medium border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'}
            >
              {current.is_write ? t('approval.writeOp') : t('approval.readOp')}
            </Badge>
          </div>

          <div>
            <div className="flex items-center gap-1.5 text-[11px] font-medium text-muted-foreground mb-1.5">
              <Terminal className="w-3.5 h-3.5" />
              <span>{t('approval.command')}</span>
            </div>
            <pre className="rounded-lg border border-border bg-muted/60 p-3 text-xs font-mono text-foreground whitespace-pre-wrap break-all max-h-48 overflow-y-auto leading-relaxed">
              {current.command}
            </pre>
          </div>
        </div>

        <DialogFooter className="flex-wrap sm:flex-nowrap justify-between gap-2 px-4 py-3">
          {renderBtn('deny', 'destructive', <X className="w-3.5 h-3.5" />, t('approval.deny'))}
          <div className="flex items-center gap-2">
            {renderBtn('approve_once', 'secondary', <Check className="w-3.5 h-3.5" />, t('approval.approveOnce'))}
            {renderBtn('approve_session', 'default', <CheckCheck className="w-3.5 h-3.5" />, t('approval.approveSession'))}
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
