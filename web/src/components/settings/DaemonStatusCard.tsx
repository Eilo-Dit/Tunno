import React, { useState } from 'react'
import { Server, Power, CheckCircle2 } from 'lucide-react'
import { api, ApiError } from '../../api/client'
import type { DaemonStatus } from '../../types/api'
import { formatUptime } from '../../utils/format'
import { useI18n } from '../../i18n'
import { useToast } from '../Toast'

export const DaemonStatusCard: React.FC<{ daemon: DaemonStatus | null }> = ({ daemon }) => {
  const { t } = useI18n()
  const toast = useToast()
  const [stopping, setStopping] = useState(false)

  const handleStop = async () => {
    if (!window.confirm(t('settings.stopDaemonConfirm'))) return
    setStopping(true)
    try {
      await api.stopDaemon()
      toast.info(t('settings.daemonStoppingToast'))
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t('settings.stopDaemonFailed'))
    } finally { setStopping(false) }
  }

  const stats = [
    { label: t('settings.daemonPid'), value: daemon?.pid ?? '-' },
    { label: t('settings.daemonListenPort'), value: `127.0.0.1:${daemon?.port ?? '-'}` },
    { label: t('settings.daemonUptime'), value: daemon ? formatUptime(daemon.uptime_sec) : '-' },
    { label: t('settings.daemonActiveTunnels'), value: daemon?.active_tunnels ?? 0, accent: true },
  ]

  return (
    <section className="rounded-2xl border border-border bg-card overflow-hidden shadow-sm flex flex-col">
      <div className="px-5 py-4 border-b border-border flex items-center justify-between">
        <div className="flex items-center gap-2.5">
          <Server className="w-5 h-5 text-emerald-500 shrink-0" />
          <div>
            <h2 className="text-sm font-semibold text-foreground">{t('settings.daemonTitle')}</h2>
            <p className="text-xs text-muted-foreground">{t('settings.daemonDesc')}</p>
          </div>
        </div>
        {daemon && (
          <span className="inline-flex items-center gap-1 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 text-[11px] text-emerald-500">
            <CheckCircle2 className="w-3 h-3" />{t('settings.daemonRunning')}
          </span>
        )}
      </div>
      <div className="p-5 flex-1 flex flex-col justify-between space-y-4">
        <div className="grid grid-cols-2 gap-3 text-xs">
          {stats.map((s) => (
            <div key={s.label} className="rounded-xl border border-border bg-muted/50 p-3">
              <div className="text-muted-foreground mb-0.5">{s.label}</div>
              <div className={`font-mono font-semibold ${s.accent ? 'text-indigo-500' : 'text-foreground'}`}>{s.value}</div>
            </div>
          ))}
        </div>
        {daemon && (
          <div className="text-[11px] font-mono text-muted-foreground flex items-center justify-between gap-2">
            <span className="truncate">{t('settings.daemonDataDir')} {daemon.data_dir}</span>
            <span className="shrink-0">v{daemon.version}</span>
          </div>
        )}
        <button
          onClick={() => void handleStop()}
          disabled={stopping}
          className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg border border-rose-500/30 bg-rose-500/10 hover:bg-rose-500/20 disabled:opacity-50 px-4 py-2 text-xs font-medium text-rose-500 transition-colors"
        >
          <Power className="w-3.5 h-3.5" />
          {stopping ? t('settings.stoppingDaemon') : t('settings.stopDaemon')}
        </button>
      </div>
    </section>
  )
}
