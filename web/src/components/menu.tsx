import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { Ellipsis, ExternalLink, History, KeyRound, ScrollText, Settings } from 'lucide-react'
import type { App } from '../api'

/** Shortcuts to everything about one application. */
export function AppMenu({ app }: { app: App }) {
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (!open) return
    root.current?.querySelector<HTMLElement>('a')?.focus()
    const outside = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [open])

  const to = (tab: string) => `/apps/${app.id}/${tab}`
  return (
    <div
      className="menu"
      ref={root}
      onBlur={(e) => !e.currentTarget.contains(e.relatedTarget) && setOpen(false)}
      onKeyDown={(e) => {
        if (e.key !== 'Escape') return
        setOpen(false)
        trigger.current?.focus()
      }}
    >
      <button ref={trigger} className="icon-button" aria-label={`More actions for ${app.name}`} aria-expanded={open} onClick={() => setOpen(!open)}>
        <Ellipsis size={17} aria-hidden="true" />
      </button>
      {open && (
        <ul>
          {app.current && (
            <li><a href={app.url} target="_blank" rel="noreferrer"><ExternalLink size={15} aria-hidden="true" /> Visit site</a></li>
          )}
          <li><Link to={to('logs')}><ScrollText size={15} aria-hidden="true" /> Logs</Link></li>
          <li><Link to={to('deployments')}><History size={15} aria-hidden="true" /> Deployments</Link></li>
          <li><Link to={to('environment')}><KeyRound size={15} aria-hidden="true" /> Environment</Link></li>
          <li><Link to={to('settings')}><Settings size={15} aria-hidden="true" /> Settings</Link></li>
        </ul>
      )}
    </div>
  )
}
