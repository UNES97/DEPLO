import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { colorOf, type Kind } from '../identity'
import { formatMemory, type Sample } from './resources'

export type Series = { key: string; kind: Kind; id: number; name: string }

const time = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit' })

/** Stacked areas over time, one per application or database, in its own colour. */
export function AreaChart({ history, series, metric, format }: {
  history: Sample[]
  series: Series[]
  metric: 'memory' | 'cpu'
  format: (v: number) => string
}) {
  if (history.length < 2)
    return <p className="chart-waiting">Collecting measurements. The chart starts in under a minute.</p>
  const totals = history.map((s) => series.reduce((sum, x) => sum + (s.values[x.key]?.[metric] ?? 0), 0))
  const peak = Math.max(...totals, metric === 'cpu' ? 1 : 16) * 1.15
  const first = history[0].at
  const span = history[history.length - 1].at - first || 1
  const x = (at: number) => ((at - first) / span) * 100
  const y = (v: number) => 100 - (v / peak) * 100

  let below = history.map(() => 0)
  const areas = series.map((s) => {
    const above = below.map((base, i) => base + (history[i].values[s.key]?.[metric] ?? 0))
    const top = history.map((h, i) => `${x(h.at)},${y(above[i])}`)
    const bottom = history.map((h, i) => `${x(h.at)},${y(below[i])}`).reverse()
    below = above
    return { ...s, top: top.join(' '), shape: [...top, ...bottom].join(' ') }
  })

  return (
    <figure className="chart">
      <span className="chart-peak">{format(peak)}</span>
      <svg viewBox="0 0 100 100" preserveAspectRatio="none" role="img"
        aria-label={`${metric === 'cpu' ? 'CPU' : 'Memory'} over time. Now ${format(totals[totals.length - 1])}.`}>
        {[25, 50, 75].map((line) => <line key={line} x1="0" x2="100" y1={line} y2={line} />)}
        {areas.map((a) => (
          <g key={a.key} style={{ color: colorOf(a.kind, a.id) }}>
            <polygon points={a.shape} />
            <polyline points={a.top} />
          </g>
        ))}
      </svg>
      <figcaption>
        <span>{time.format(first * 1000)}</span>
        <span>{time.format((first + span) * 1000)}</span>
      </figcaption>
    </figure>
  )
}

/** One application's recent use as a small line. */
export function Sparkline({ history, id, color }: { history: Sample[]; id: string; color: string }) {
  const points = history.slice(-45).map((s) => s.values[id]?.memory ?? 0)
  if (points.length < 2) return <svg className="sparkline" aria-hidden="true" />
  const peak = Math.max(...points) * 1.25 || 1
  const line = points.map((v, i) => `${(i / (points.length - 1)) * 100},${30 - (v / peak) * 28}`).join(' ')
  return (
    <svg className="sparkline" viewBox="0 0 100 30" preserveAspectRatio="none" aria-hidden="true" style={{ color }}>
      <polygon points={`0,30 ${line} 100,30`} />
      <polyline points={line} />
    </svg>
  )
}

/** Blocks sized by the memory each one holds. */
export function MemoryMap({ items }: { items: (Series & { memory: number })[] }) {
  return (
    <ul className="memory-map">
      {[...items].sort((a, b) => b.memory - a.memory).map((i) => (
        <li key={i.key} style={{ flexGrow: Math.max(i.memory, 1), background: colorOf(i.kind, i.id) }}>
          <Link to={`/${i.kind}s/${i.id}`} title={`${i.name}: ${formatMemory(i.memory)}`}>
            <strong>{i.name}</strong>
            <span>{formatMemory(i.memory)}</span>
          </Link>
        </li>
      ))}
    </ul>
  )
}

/** A ring for a share of something. With goal set, full is good; otherwise nearly full is a warning. */
export function Gauge({ percent, label, value, goal, children }: { percent: number; label: string; value: string; goal?: boolean; children?: ReactNode }) {
  const filled = Math.min(100, Math.max(0, percent))
  const tone = goal ? (filled === 100 ? 'ok' : 'warn') : filled > 85 ? 'warn' : 'plain'
  return (
    <div className="gauge">
      <svg viewBox="0 0 36 36" role="img" aria-label={`${label}: ${Math.round(filled)}%`}>
        <circle cx="18" cy="18" r="15.9" />
        <circle className={tone} cx="18" cy="18" r="15.9" pathLength="100" strokeDasharray={`${Math.max(filled, 1)} 100`} />
        <text x="18" y="20.5">{filled < 10 ? filled.toFixed(1) : Math.round(filled)}%</text>
      </svg>
      <div>
        <strong>{value}</strong>
        <span>{label}</span>
        {children}
      </div>
    </div>
  )
}

const dayName = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', timeZone: 'UTC' })

/** Deployments per day: successful in green, failed in red. */
export function DeployChart({ days }: { days: { day: string; healthy: number; failed: number }[] }) {
  const peak = Math.max(...days.map((d) => d.healthy + d.failed), 3)
  return (
    <figure className="bars">
      <ol>
        {days.map((d) => {
          const label = `${dayName.format(new Date(d.day))}: ${d.healthy} successful, ${d.failed} failed`
          return (
            <li key={d.day} title={label}>
              <span className="visually-hidden">{label}</span>
              <i className="tone-bad" style={{ height: `${(d.failed / peak) * 100}%` }} />
              <i className="tone-ok" style={{ height: `${(d.healthy / peak) * 100}%` }} />
            </li>
          )
        })}
      </ol>
      <figcaption>
        <span>{dayName.format(new Date(days[0].day))}</span>
        <span>Today</span>
      </figcaption>
    </figure>
  )
}
