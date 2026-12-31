import { Link } from 'react-router'
import {
  ArrowUpRight, Database, GitCommitHorizontal, History, KeyRound, PackagePlus, Play, Rocket, RotateCcw, Settings2, Trash2, Activity as Pulse,
  type LucideIcon,
} from 'lucide-react'
import type { App, Deployment, Event } from '../api'
import { deploymentLabel, duration, Empty, isActive, StatusBadge, statusLabel, Time, toneOf, useData, useDeploy } from '../ui'
import { GitHubIcon, RepoIcon, sourceName } from './icons'
import { AppMenu } from './menu'
import { Memory, type Usage } from './usage'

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

export function AppList({ apps }: { apps: App[] }) {
  const { busy, deploy } = useDeploy()
  const usage = useData<Usage[]>('/resources', 10000).data
  return (
    <div className="app-list">
      <div className="app-head" aria-hidden="true">
        <span />
        <span>Application</span>
        <span>Live version</span>
        <span className="app-memory">Memory</span>
        <span className="app-history">History</span>
        <span>Status</span>
        <span />
      </div>
      <ul className="rows app-rows">
        {apps.map((a) => (
          <li key={a.id}>
            <span className="tile"><RepoIcon url={a.repoUrl} image={a.image} size={18} /></span>
            <div className="app-name">
              <Link to={`/apps/${a.id}`} className="title stretched">{a.name}</Link>
              <span className="muted truncate">{sourceName(a)}</span>
            </div>
            <div className="app-live">
              {a.current ? (
                <>
                  <a href={a.url} target="_blank" rel="noreferrer" className="address">
                    {new URL(a.url).host}
                    <ArrowUpRight size={14} aria-hidden="true" />
                  </a>
                  <Commit d={a.current} />
                </>
              ) : (
                <span className="muted">No live version yet</span>
              )}
            </div>
            <span className="app-memory">
              <Memory usage={usage?.find((u) => new RegExp(`^deplo-${a.slug}-\\d+$`).test(u.name))} />
            </span>
            <span className="app-history"><HistoryBars items={a.history} /></span>
            <span className="app-status">
              <StatusBadge status={a.status} />
              {a.current && a.latest?.status === 'failed' && (
                <Link to={`/deployments/${a.latest.id}`} className="last-failed">Last deploy failed</Link>
              )}
            </span>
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
          </li>
        ))}
      </ul>
    </div>
  )
}

export function DeploymentList({ items, showApp }: { items: Deployment[]; showApp?: boolean }) {
  if (!items.length) return <Empty icon={History} title="No deployments yet">Deployments appear here once you start one.</Empty>
  return (
    <ul className="rows deploy-rows">
      {items.map((d) => (
        <li key={d.id} className="clickable">
          <StatusBadge status={d.status} label={deploymentLabel(d)} />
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
