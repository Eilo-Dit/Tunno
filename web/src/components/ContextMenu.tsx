import React, { useEffect, useRef } from 'react'

export interface ContextMenuItem {
  label?: string; icon?: React.ReactNode; shortcut?: string; danger?: boolean; disabled?: boolean; divider?: boolean; onClick?: () => void
}

interface ContextMenuProps { x: number; y: number; items: ContextMenuItem[]; onClose: () => void }

export const ContextMenu: React.FC<ContextMenuProps> = ({ x, y, items, onClose }) => {
  const menuRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    const onClick = (e: MouseEvent) => { if (menuRef.current && !menuRef.current.contains(e.target as Node)) onClose() }
    window.addEventListener('keydown', onKey)
    window.addEventListener('mousedown', onClick)
    window.addEventListener('scroll', onClose, true)
    return () => {
      window.removeEventListener('keydown', onKey)
      window.removeEventListener('mousedown', onClick)
      window.removeEventListener('scroll', onClose, true)
    }
  }, [onClose])

  const left = Math.max(8, Math.min(x, window.innerWidth - 210))
  const top = Math.max(8, Math.min(y, window.innerHeight - Math.min(items.length * 30 + 16, 360)))

  return (
    <div
      ref={menuRef}
      style={{ left, top }}
      className="fixed z-[100] min-w-[180px] max-w-[240px] rounded-lg border border-border bg-popover text-popover-foreground shadow-xl p-1 text-xs select-none"
      onContextMenu={(e) => e.preventDefault()}
    >
      {items.map((item, idx) =>
        item.divider ? (
          <div key={`div-${idx}`} className="my-1 -mx-1 border-t border-border" />
        ) : (
          <button
            key={`${item.label}-${idx}`}
            type="button"
            disabled={item.disabled}
            onClick={() => { if (!item.disabled && item.onClick) item.onClick(); onClose() }}
            className={`w-full flex items-center justify-between gap-2 rounded-md px-2.5 py-1.5 text-left transition-colors disabled:opacity-40 disabled:cursor-not-allowed ${
              item.danger ? 'text-destructive hover:bg-destructive/10' : 'text-popover-foreground hover:bg-accent hover:text-accent-foreground'
            }`}
          >
            <span className="flex items-center gap-2 min-w-0">
              {item.icon && <span className="shrink-0 opacity-80">{item.icon}</span>}
              <span className="truncate">{item.label}</span>
            </span>
            {item.shortcut && <span className="text-[10px] font-mono text-[#94928c] shrink-0">{item.shortcut}</span>}
          </button>
        )
      )}
    </div>
  )
}
