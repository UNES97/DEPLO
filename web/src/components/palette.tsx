import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router'
import { Activity, Boxes, Database, ExternalLink, LayoutDashboard, Play, Plus, Search, Settings, SunMoon } from 'lucide-react'
import { api, type App } from '../api'
import { useDeploy } from '../ui'
import { Avatar } from '../identity'

type Command = { group: string; label: string; icon: ReactNode; run: () => void }

export function Palette({ open, onClose, onToggleTheme }: { open: boolean; onClose: () => void; onToggleTheme: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const navigate = useNavigate()
  const { deploy } = useDeploy()
  const [apps, setApps] = useState<App[]>([])
  const [query, setQuery] = useState('')
  const [index, setIndex] = useState(0)

  useEffect(() => {
    if (!open) return dialog.current?.close()
    setQuery('')
    setIndex(0)
    dialog.current?.showModal()
    api<App[]>('/apps').then(setApps, () => setApps([]))
  }, [open])

  const go = (path: string) => () => navigate(path)
  const icon = { size: 16, 'aria-hidden': true } as const
  const commands: Command[] = [
    ...apps.map((a) => ({ group: 'Applications', label: a.name, icon: <Avatar kind="app" id={a.id} name={a.name} size="small" />, run: go(`/apps/${a.id}`) })),
    ...apps.map((a) => ({ group: 'Actions', label: `Deploy ${a.name}`, icon: <Play {...icon} />, run: () => void deploy(a.id) })),
    ...apps.filter((a) => a.current).map((a) => ({
      group: 'Actions', label: `Visit ${a.name}`, icon: <ExternalLink {...icon} />, run: () => void window.open(a.url, '_blank', 'noreferrer'),
    })),
    { group: 'Actions', label: 'New application', icon: <Plus {...icon} />, run: go('/apps/new') },
    { group: 'Actions', label: 'Switch theme', icon: <SunMoon {...icon} />, run: onToggleTheme },
    { group: 'Go to', label: 'Overview', icon: <LayoutDashboard {...icon} />, run: go('/') },
    { group: 'Go to', label: 'Applications list', icon: <Boxes {...icon} />, run: go('/apps') },
    { group: 'Go to', label: 'Databases', icon: <Database {...icon} />, run: go('/databases') },
    { group: 'Go to', label: 'Activity', icon: <Activity {...icon} />, run: go('/activity') },
    { group: 'Go to', label: 'Settings', icon: <Settings {...icon} />, run: go('/settings') },
  ]
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  const matches = commands.filter((c) => words.every((w) => `${c.group} ${c.label}`.toLowerCase().includes(w)))

  const choose = (c?: Command) => {
    if (!c) return
    onClose()
    c.run()
  }

  useEffect(() => {
    document.getElementById(`command-${index}`)?.scrollIntoView({ block: 'nearest' })
  }, [index])

  return (
    <dialog ref={dialog} className="palette" onClose={onClose} onClick={(e) => e.target === dialog.current && onClose()} aria-label="Command menu">
      <label className="palette-input">
        <Search size={17} aria-hidden="true" />
        <input
          role="combobox"
          aria-label="Search commands"
          aria-expanded="true"
          aria-controls="commands"
          aria-activedescendant={matches.length ? `command-${index}` : undefined}
          placeholder="Search applications and actions…"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value)
            setIndex(0)
          }}
          onKeyDown={(e) => {
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
              e.preventDefault()
              setIndex((i) => (i + (e.key === 'ArrowDown' ? 1 : -1) + matches.length) % Math.max(matches.length, 1))
            } else if (e.key === 'Enter') {
              e.preventDefault()
              choose(matches[index])
            }
          }}
        />
        <kbd>Esc</kbd>
      </label>
      <ul id="commands" role="listbox" aria-label="Commands">
        {matches.map((c, i) => (
          <li key={c.group + c.label} role="presentation">
            {matches[i - 1]?.group !== c.group && <div className="palette-group">{c.group}</div>}
            <div id={`command-${i}`} role="option" aria-selected={i === index} onMouseMove={() => setIndex(i)} onClick={() => choose(c)}>
              {c.icon}
              {c.label}
            </div>
          </li>
        ))}
        {!matches.length && <li className="palette-group">Nothing matches “{query}”.</li>}
      </ul>
    </dialog>
  )
}
