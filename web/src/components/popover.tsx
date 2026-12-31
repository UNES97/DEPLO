import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { useLocation } from 'react-router'

/** A panel opened by a button. It closes on Escape, on navigation, and when focus or a click leaves it. */
export function Popover({ label, className, trigger, children }: {
  label: string
  className?: string
  trigger: ReactNode
  children: (close: () => void) => ReactNode
}) {
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const { pathname } = useLocation()

  useEffect(() => setOpen(false), [pathname])

  // Keep the panel inside the window when its button sits near an edge.
  useLayoutEffect(() => {
    const el = panel.current
    if (!el) return
    const { left, right } = el.getBoundingClientRect()
    const width = document.documentElement.clientWidth
    const shift = left < 8 ? 8 - left : right > width - 8 ? width - 8 - right : 0
    el.style.marginLeft = `${shift}px`
    el.querySelector<HTMLElement>('a, button')?.focus()
  }, [open])

  useEffect(() => {
    if (!open) return
    const outside = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [open])

  return (
    <div
      className="popover"
      ref={root}
      onBlur={(e) => e.relatedTarget && !e.currentTarget.contains(e.relatedTarget) && setOpen(false)}
      onKeyDown={(e) => {
        if (e.key !== 'Escape' || !open) return
        setOpen(false)
        button.current?.focus()
      }}
    >
      <button ref={button} type="button" className={className} aria-label={label} title={label} aria-expanded={open} onClick={() => setOpen(!open)}>
        {trigger}
      </button>
      {open && (
        <div className="popover-panel" ref={panel}>
          {children(() => setOpen(false))}
        </div>
      )}
    </div>
  )
}
