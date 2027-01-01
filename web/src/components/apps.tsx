import type { CSSProperties } from 'react'
import { Link } from 'react-router'
import {
  ArrowUpRight, Database, GitCommitHorizontal, History, KeyRound, PackagePlus, Play, Plus, Rocket, RotateCcw, Settings2, Trash2, Activity as Pulse,
  type LucideIcon,
} from 'lucide-react'
import type { App, Deployment, Event } from '../api'
import { Avatar, colorOf } from '../identity'
import { deploymentLabel, duration, Empty, isActive, StatusBadge, statusLabel, Time, toneOf, useDeploy } from '../ui'
import { Sparkline } from './charts'
import { GitHubIcon, RepoIcon, sourceName } from './icons'
import { AppMenu } from './menu'
import { Memory, useResources } from './resources'

export function Commit({ d }: { d: Deployment }) {
  if (!d.commitSha)
    return (
      <span className="commit">
        {isActive(d.status) && !d.commitMessage ? 'Preparing…' : d.commitMessage || 'No commit'}
      </span>
    )
  return (
    <span className="commit" title={`${d.commitSha}\n${d.commitMessage}`}>
      <GitCommitHorizontal size={15} aria-hidden="true" />
      <code translate="no">{d.commitSha.slice(0, 7)}</code>
      <span className="truncate">{d.commitMessage}</span>
    </span>
  )
}

/** Recent deployment outcomes, oldest first. Empty slots keep every row's timeline the same width. */
export function HistoryBars({ items }: { items: App['history'] }) {
  const shown = items.slice(-slots)
  return (
    <span className="history">
      {Array.from({ length: slots - shown.length }, (_, i) => <i key={i} />)}
      {shown.map((h) => (
        <Link
          key={h.id}
          to={`/deployments/${h.id}`}
          className={`tone-${toneOf(h.status)}`}
          aria-label={`Deployment ${h.id}: ${statusLabel(h.status)}`}
          title={`#${h.id} ${statusLabel(h.status)}`}
        />
      ))}
    </span>
  )
}

const slots = 12

export function AppCards({ apps }: { apps: App[] }) {
  const { busy, deploy } = useDeploy()
  const resources = useResources()
  return (
    <ul className="app-cards">
      {apps.map((a) => {
        const containers = resources?.containers.filter((c) => c.appId === a.id) ?? []
        return (
          <li key={a.id} style={{ '--id': colorOf('app', a.id) } as CSSProperties}>
            <div className="app-card-top">
              <Avatar kind="app" id={a.id} name={a.name} />
              <div className="app-name grow">
                <Link to={`/apps/${a.id}`} className="title stretched truncate">{a.name}</Link>
                <span className="muted inline">
                  <RepoIcon url={a.repoUrl} image={a.image} size={13} /> <span className="truncate">{sourceName(a)}</span>
                </span>
              </div>
              <span className={`pill tone-${toneOf(a.status)}`}><StatusBadge status={a.status} /></span>
            </div>
            <div className="app-card-body">
              {a.current ? (
                <>
                  <a href={a.url} target="_blank" rel="noreferrer" className="address">
                    {new URL(a.url).host}
                    <ArrowUpRight size={14} aria-hidden="true" />
                  </a>
                  <Commit d={a.current} />
                </>
              ) : (
                <>
                  <strong className="muted">No live version yet</strong>
                  <span className="muted">Deploy to give it an address.</span>
                </>
              )}
              {a.current && a.latest?.status === 'failed' && (
                <Link to={`/deployments/${a.latest.id}`} className="last-failed">Last deploy failed</Link>
              )}
              <div className="app-card-usage">
                <Sparkline history={resources?.history ?? []} id={`a${a.id}`} color={colorOf('app', a.id)} />
                <Memory containers={containers} />
              </div>
            </div>
            <div className="app-card-foot">
              <HistoryBars items={a.history} />
              <span className="app-actions">
                {a.latest && isActive(a.latest.status) ? (
                  <Link className="button small" to={`/deployments/${a.latest.id}`}>Watch</Link>
                ) : (
                  <button className="small" disabled={busy} onClick={() => deploy(a.id)} aria-label={`Deploy ${a.name}`}>
                    <Play size={13} aria-hidden="true" /> Deploy
                  </button>
                )}
                <AppMenu app={a} />
              </span>
            </div>
          </li>
        )
      })}
      <li className="app-card-new">
        <Link to="/apps/new">
          <Plus size={22} aria-hidden="true" />
          <strong>New application</strong>
          <span>From Git, a Docker image or one click</span>
        </Link>
      </li>
    </ul>
  )
}

export function DeploymentList({ items, showApp }: { items: Deployment[]; showApp?: boolean }) {
  if (!items.length) return <Empty icon={History} title="No deployments yet">Deployments appear here once you start one.</Empty>
  return (
    <ul className="rows deploy-rows">
      {items.map((d) => (
        <li key={d.id} className="clickable">
          {showApp && <Avatar kind="app" id={d.appId} name={d.appName} size="small" />}
          <div className="deploy-main">
            <Link to={`/deployments/${d.id}`} className="title stretched">
              {showApp ? `${d.appName} #${d.id}` : `Deployment #${d.id}`}
            </Link>
            <Commit d={d} />
          </div>
          {d.trigger === 'rollback' && <span className="tag"><RotateCcw size={12} aria-hidden="true" /> Rollback</span>}
          <span className="deploy-when muted">
            <Time at={d.createdAt} />
            <span>took {duration(d)}</span>
          </span>
          <span className={`pill tone-${toneOf(d.status)}`}><StatusBadge status={d.status} label={deploymentLabel(d)} /></span>
        </li>
      ))}
    </ul>
  )
}
function eventIcon(message: string): LucideIcon | typeof GitHubIcon {
  if (message.startsWith('GitHub')) return GitHubIcon
  if (message.startsWith('Database') || message.includes('connected to')) return Database
  if (message.startsWith('Rollback')) return RotateCcw
  if (message.includes('is live')) return Rocket
  if (message.includes('failed') || message.includes('cancelled')) return Pulse
  if (message.includes('queued')) return History
  if (message.includes('created')) return PackagePlus
  if (message.includes('deleted')) return Trash2
  if (message.includes('variables')) return KeyRound
  return Settings2
}

const day = new Intl.DateTimeFormat(undefined, { weekday: 'long', month: 'long', day: 'numeric' })

function dayLabel(at: string) {
  const date = new Date(at).toDateString()
  if (date === new Date().toDateString()) return 'Today'
  if (date === new Date(Date.now() - 86_400_000).toDateString()) return 'Yesterday'
  return day.format(new Date(at))
}

export function ActivityFeed({ events }: { events: Event[] }) {
  if (!events.length) return <Empty icon={Pulse} title="Nothing to show">Deployments and changes appear here.</Empty>
  const days = new Map<string, Event[]>()
  for (const e of events) days.set(dayLabel(e.at), [...(days.get(dayLabel(e.at)) ?? []), e])

  return [...days].map(([label, items]) => (
    <section key={label} className="feed-day">
      <h2>{label}</h2>
      <ol className="feed">
        {items.map((e) => {
          const Icon = eventIcon(e.message)
          const tone = e.message.includes('failed') ? 'bad' : e.message.includes('is live') ? 'ok' : 'idle'
          return (
            <li key={e.id}>
              <span className={`feed-icon tone-${tone}`}><Icon size={14} /></span>
              <span className="grow">
                {e.appId ? <Link to={`/apps/${e.appId}`}>{e.appName}</Link> : <strong>{e.appName}</strong>} {e.message}
              </span>
              <span className="muted nowrap"><Time at={e.at} /></span>
            </li>
          )
        })}
      </ol>
    </section>
  ))
}
