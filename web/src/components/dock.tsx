import { useContext, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Link, NavLink, useLocation } from 'react-router'
import {
  Activity, Boxes, ChevronUp, CircleUser, Database, Keyboard, LayoutDashboard, LoaderCircle, LogOut, Monitor, Moon, Play, Plus, Search,
  Settings, Sun,
} from 'lucide-react'
import type { App, Status } from '../api'
import { duration, isActive, NotifyContext, statusLabel, toneOf, useData, useDeploy } from '../ui'
import { needsAttention } from '../pages/Overview'
import { useTheme } from '../theme'
import { Avatar } from '../identity'
import { Logo } from './icons'
import { Popover } from './popover'

const step: Partial<Record<Status, number>> = { queued: 1, building: 2, deploying: 3 }

const themes = [
  { value: 'system', label: 'Auto', icon: Monitor },
  { value: 'light', label: 'Light', icon: Sun },
  { value: 'dark', label: 'Dark', icon: Moon },
] as const

/** Announces deployments as they finish, wherever the user is. */
function useOutcomes(apps?: App[]) {
  const notify = useContext(NotifyContext)
  const watching = useRef(new Map<number, number>())

  useEffect(() => {
    for (const app of apps ?? []) {
      const { latest } = app
      if (!latest) continue
      if (isActive(latest.status)) watching.current.set(app.id, latest.id)
      else if (watching.current.get(app.id) === latest.id) {
        watching.current.delete(app.id)
        if (latest.status === 'healthy') notify(`${app.name} is live.`)
        if (latest.status === 'failed') notify(`${app.name} failed to deploy: ${latest.error}`, true)
      }
    }
  }, [apps, notify])
}

export function Dock({ onSearch, onSignOut }: { onSearch: () => void; onSignOut: () => void }) {
  const { pathname } = useLocation()
  const { data: apps } = useData<App[]>('/apps', 4000)
  const { busy, deploy } = useDeploy()
  const [theme, setTheme] = useTheme()
  const nav = useRef<HTMLElement>(null)
  const [indicator, setIndicator] = useState<{ left: number; width: number }>()
  useOutcomes(apps)

  const running = (apps ?? []).filter(
    (a) => a.latest && isActive(a.latest.status) && pathname !== `/deployments/${a.latest.id}`,
  )
  const attention = (apps ?? []).filter(needsAttention).length
  const inApps = pathname.startsWith('/apps') || pathname.startsWith('/deployments')

  // The highlight slides to whichever section is current.
  useLayoutEffect(() => {
    const element = nav.current!
    const measure = () => {
      const item = element.querySelector<HTMLElement>('.active')?.closest<HTMLElement>('.dock-item')
      setIndicator(item ? { left: item.offsetLeft, width: item.offsetWidth } : undefined)
    }
    measure()
    const observer = new ResizeObserver(measure)
    element.querySelectorAll('.dock-item').forEach((item) => observer.observe(item))
    return () => observer.disconnect()
  }, [pathname])

  return (
    <div className="dock-area">
      {running.length > 0 && (
        <ul className="tray" aria-label="Deployments in progress">
          {running.slice(0, 3).map((a) => (
            <li key={a.id}>
              <Link to={`/deployments/${a.latest!.id}`}>
                <LoaderCircle size={17} className="spin" aria-hidden="true" />
                <span className="grow truncate">
                  <strong>{a.name}</strong> {statusLabel(a.latest!.status)}
                </span>
                <span className="tabular">{duration(a.latest!)}</span>
                <span className="tray-progress" aria-hidden="true">
                  {[1, 2, 3].map((n) => (
                    <i key={n} className={n < step[a.latest!.status]! ? 'done' : n === step[a.latest!.status] ? 'current' : ''} />
                  ))}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
      <div className="dock">
        <Link to="/" className="dock-logo" aria-label="DEPLO home"><Logo size={30} /></Link>
        <nav aria-label="Main" ref={nav}>
          {indicator && <span className="dock-indicator" style={{ width: indicator.width, transform: `translateX(${indicator.left}px)` }} />}
          <div className="dock-item">
            <NavLink to="/" end title="Overview (G then O)"><LayoutDashboard size={18} aria-hidden="true" /><span>Overview</span></NavLink>
          </div>
          <div className="dock-item">
            <NavLink to="/apps" title="Applications (G then A)" className={inApps ? 'active' : ''}>
              <Boxes size={18} aria-hidden="true" /><span>Applications</span>
              {attention > 0 && <b className="count" aria-label={`${attention} need attention`}>{attention}</b>}
            </NavLink>
            <Popover label="Switch application" className="dock-switch" trigger={<ChevronUp size={15} aria-hidden="true" />}>
              {() => (
                <>
                  <p className="popover-title">Jump to an application</p>
                  <ul className="switcher">
                    {apps?.map((a) => (
                      <li key={a.id}>
                        <Link to={`/apps/${a.id}`}>
                          <Avatar kind="app" id={a.id} name={a.name} size="small" />
                          <span className="grow truncate">{a.name}</span>
                          <small className={`badge tone-${toneOf(a.status)}`}>{statusLabel(a.status)}</small>
                        </Link>
                        <button className="icon-button" aria-label={`Deploy ${a.name}`} title={`Deploy ${a.name}`}
                          disabled={busy || Boolean(a.latest && isActive(a.latest.status))} onClick={() => deploy(a.id)}>
                          <Play size={14} aria-hidden="true" />
                        </button>
                      </li>
                    ))}
                  </ul>
                  {!apps?.length && <p className="popover-empty">No applications yet.</p>}
                  <Link className="popover-row" to="/apps/new"><Plus size={16} aria-hidden="true" /> New application</Link>
                </>
              )}
            </Popover>
          </div>
          <div className="dock-item">
            <NavLink to="/databases" title="Databases (G then D)"><Database size={18} aria-hidden="true" /><span>Databases</span></NavLink>
          </div>
          <div className="dock-item">
            <NavLink to="/activity" title="Activity (G then V)"><Activity size={18} aria-hidden="true" /><span>Activity</span></NavLink>
          </div>
          <div className="dock-item">
            <NavLink to="/settings" title="Settings (G then S)"><Settings size={18} aria-hidden="true" /><span>Settings</span></NavLink>
          </div>
        </nav>
        <button className="dock-search" onClick={onSearch} aria-label="Search (Control K)">
          <Search size={16} aria-hidden="true" /><span>Search</span><kbd>Ctrl K</kbd>
        </button>
        <Link to="/apps/new" className="dock-new" title="New application (N)"><Plus size={17} aria-hidden="true" /> New</Link>
        <Popover label="Account and appearance" className="dock-account" trigger={<CircleUser size={20} aria-hidden="true" />}>
          {(close) => (
            <>
              <p className="popover-title">Appearance</p>
              <div className="segmented theme-choice" role="group" aria-label="Theme">
                {themes.map((t) => (
                  <button key={t.value} aria-pressed={theme === t.value} onClick={() => setTheme(t.value)}>
                    <t.icon size={15} aria-hidden="true" /> {t.label}
                  </button>
                ))}
              </div>
              <button className="popover-row phone-only" onClick={() => { close(); onSearch() }}><Search size={16} aria-hidden="true" /> Search</button>
              <Link className="popover-row phone-only" to="/apps/new"><Plus size={16} aria-hidden="true" /> New application</Link>
              <Link className="popover-row" to="/settings"><Keyboard size={16} aria-hidden="true" /> Keyboard shortcuts</Link>
              <button className="popover-row" onClick={onSignOut}><LogOut size={16} aria-hidden="true" /> Sign out</button>
            </>
          )}
        </Popover>
      </div>
    </div>
  )
}
