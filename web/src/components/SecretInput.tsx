import React, { useState } from 'react'
import { Eye, EyeOff } from 'lucide-react'
import { cn } from '../lib/utils'

interface SecretInputProps {
  value: string; onChange: (value: string) => void; placeholder?: string; className?: string; autoFocus?: boolean; onEnter?: () => void
}

/** Masked text input using CSS -webkit-text-security so browser password managers never prompt. */
export const SecretInput: React.FC<SecretInputProps> = ({
  value, onChange, placeholder = '••••••••', className = '', autoFocus = false, onEnter,
}) => {
  const [visible, setVisible] = useState(false)
  return (
    <div className="relative">
      <input
        type="text"
        value={value}
        autoFocus={autoFocus}
        autoComplete="off"
        autoCorrect="off"
        autoCapitalize="off"
        spellCheck={false}
        data-lpignore="true"
        data-1p-ignore="true"
        data-form-type="other"
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => { if (e.key === 'Enter' && onEnter) { e.preventDefault(); onEnter() } }}
        placeholder={placeholder}
        style={visible ? undefined : ({ WebkitTextSecurity: 'disc' } as React.CSSProperties)}
        className={cn(
          'flex h-8 w-full rounded-md border border-input bg-background pl-2.5 pr-8 py-1 text-xs font-mono text-foreground shadow-sm transition-colors placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring',
          className
        )}
      />
      <button
        type="button"
        tabIndex={-1}
        onClick={() => setVisible((v) => !v)}
        title={visible ? '隐藏' : '显示'}
        className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground p-0.5 transition-colors"
      >
        {visible ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
      </button>
    </div>
  )
}
