import React from 'react'

interface SplitResizerProps {
  direction: 'vertical' | 'horizontal'
  onDrag: (delta: number) => void
  onDragEnd?: () => void
  className?: string
}

/**
 * Draggable divider handle for resizing adjacent panes.
 * direction="vertical" resizes left/right panes (col-resize).
 * direction="horizontal" resizes top/bottom panes (row-resize).
 */
export const SplitResizer: React.FC<SplitResizerProps> = ({
  direction,
  onDrag,
  onDragEnd,
  className = '',
}) => {
  const handleMouseDown = (e: React.MouseEvent) => {
    e.preventDefault()
    let lastPos = direction === 'vertical' ? e.clientX : e.clientY

    document.body.style.cursor =
      direction === 'vertical' ? 'col-resize' : 'row-resize'
    document.body.style.userSelect = 'none'

    const handleMove = (ev: MouseEvent) => {
      const curr = direction === 'vertical' ? ev.clientX : ev.clientY
      const delta = curr - lastPos
      if (delta !== 0) {
        lastPos = curr
        onDrag(delta)
      }
    }

    const handleUp = () => {
      document.body.style.cursor = ''
      document.body.style.userSelect = ''
      window.removeEventListener('mousemove', handleMove)
      window.removeEventListener('mouseup', handleUp)
      onDragEnd?.()
    }

    window.addEventListener('mousemove', handleMove)
    window.addEventListener('mouseup', handleUp)
  }

  return (
    <div
      onMouseDown={handleMouseDown}
      title="拖拽调整大小"
      className={
        direction === 'vertical'
          ? `w-1 shrink-0 cursor-col-resize bg-slate-200 dark:bg-[#28282e] hover:bg-indigo-500 active:bg-indigo-500 transition-colors ${className}`
          : `h-1 shrink-0 cursor-row-resize bg-slate-200 dark:bg-[#28282e] hover:bg-indigo-500 active:bg-indigo-500 transition-colors ${className}`
      }
    />
  )
}
