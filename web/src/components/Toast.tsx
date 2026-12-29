import React, { createContext, useCallback, useContext, useMemo, useState } from 'react'
import { CheckCircle2, AlertCircle, Info, X } from 'lucide-react'

export type ToastKind = 'success' | 'error' | 'info'
interface ToastItem { id: number; kind: ToastKind; message: string }
interface ToastContextValue {
  toast: (message: string, kind?: ToastKind) => void
  success: (message: string) => void
  error: (message: string) => void
  info: (message: string) => void
}

const ToastContext = createContext<ToastContextValue | null>(null)
let nextId = 1

const KIND_STYLE: Record<ToastKind, string> = {
  success: 'bg-emerald-950/90 border-emerald-500/40 text-emerald-100',
  error: 'bg-rose-950/90 border-rose-500/40 text-rose-100',
  info: 'bg-slate-900/95 border-slate-700 text-slate-100',
}
const KIND_ICON: Record<ToastKind, React.ReactNode> = {
  success: <CheckCircle2 className="w-4 h-4 text-emerald-400 shrink-0 mt-0.5" />,
  error: <AlertCircle className="w-4 h-4 text-rose-400 shrink-0 mt-0.5" />,
  info: <Info className="w-4 h-4 text-sky-400 shrink-0 mt-0.5" />,
}

export const ToastProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [items, setItems] = useState<ToastItem[]>([])
  const remove = useCallback((id: number) => setItems((prev) => prev.filter((i) => i.id !== id)), [])
  const toast = useCallback((message: string, kind: ToastKind = 'info') => {
    const id = nextId++
    setItems((prev) => [...prev.slice(-4), { id, kind, message }])
    window.setTimeout(() => remove(id), kind === 'error' ? 5000 : 3200)
  }, [remove])
  const success = useCallback((m: string) => toast(m, 'success'), [toast])
  const error = useCallback((m: string) => toast(m, 'error'), [toast])
  const info = useCallback((m: string) => toast(m, 'info'), [toast])
  const value = useMemo<ToastContextValue>(() => ({ toast, success, error, info }), [toast, success, error, info])

  return (
    <ToastContext.Provider value={value}>
      {children}
      <div className="fixed bottom-4 right-4 z-[100] flex flex-col gap-2 max-w-sm pointer-events-none">
        {items.map((item) => (
          <div key={item.id} className={`pointer-events-auto flex items-start gap-2.5 rounded-lg border px-3.5 py-2.5 text-sm shadow-xl backdrop-blur-md transition-all ${KIND_STYLE[item.kind]}`}>
            {KIND_ICON[item.kind]}
            <span className="flex-1 leading-snug break-words">{item.message}</span>
            <button onClick={() => remove(item.id)} className="text-[#94928c] hover:text-white shrink-0" aria-label="Close notification">
              <X className="w-3.5 h-3.5" />
            </button>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  )
}

export function useToast(): ToastContextValue {
  const ctx = useContext(ToastContext)
  if (!ctx) throw new Error('useToast must be used within ToastProvider')
  return ctx
}
