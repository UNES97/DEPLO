import { useState } from 'react'
import { Link } from 'react-router'
import { Globe } from 'lucide-react'
import type { App } from '../api'
import { Avatar, colorOf } from '../identity'
import { statusLabel, toneOf } from '../ui'

export type Connection = { appId: number; databaseId: number }
type Database = { id: number; name: string; engine: string; state?: 'ready' | 'starting' | 'stopped' }

const health = { ready: 'ok', starting: 'info', stopped: 'bad' }

// Every node has this height and gap (see .map-column in the styles), so lines can be drawn by row number.
const row = 60
const gap = 12
const middle = (index: number) => index * (row + gap) + row / 2

type Line = { from: number; to: number; appId: number; broken?: boolean }

function Wires({ lines, height, focus }: { lines: Line[]; height: number; focus?: number }) {
  return (
    <svg className="map-wires" viewBox={`0 0 100 ${height}`} preserveAspectRatio="none" style={{ height }} aria-hidden="true">
      {lines.map((l, i) => (
        <path
          key={i}
          d={`M0,${l.from} C50,${l.from} 50,${l.to} 100,${l.to}`}
          className={[l.broken ? 'broken' : '', focus !== undefined && focus !== l.appId ? 'faded' : ''].join(' ')}
          style={{ stroke: l.broken ? 'var(--bad)' : colorOf('app', l.appId) }}
        />
      ))}
    </svg>
  )
}

/** Who reaches what: visitors, the applications that serve them, and the databases those use. */
export function ServerMap({ apps, databases, links }: { apps: App[]; databases: Database[]; links: Connection[] }) {
  const [focus, setFocus] = useState<number>()
  const height = Math.max(apps.length, databases.length, 1) * (row + gap) - gap
  // The shorter columns are centred on the tallest one.
  const offset = (count: number) => (height - (count * (row + gap) - gap)) / 2
  const appY = (i: number) => offset(apps.length) + middle(i)
  const uses = (appId: number) => links.filter((l) => l.appId === appId)

  const traffic: Line[] = apps.flatMap((a, i) =>
    a.current && a.status !== 'stopped' ? [{ from: height / 2, to: appY(i), appId: a.id, broken: a.status === 'down' }] : [],
  )
  const data: Line[] = links.flatMap((l) => {
    const a = apps.findIndex((x) => x.id === l.appId)
    const d = databases.findIndex((x) => x.id === l.databaseId)
    return a < 0 || d < 0 ? [] : [{ from: appY(a), to: offset(databases.length) + middle(d), appId: l.appId }]
  })
  const dimmed = (appIds: number[]) => (focus !== undefined && !appIds.includes(focus) ? ' faded' : '')

  return (
    <div className={databases.length ? 'server-map' : 'server-map no-data'} onMouseLeave={() => setFocus(undefined)}>
      <div className="map-column map-visitors" style={{ height }}>
        <div className="map-node">
          <Globe size={22} aria-hidden="true" />
          <strong>Visitors</strong>
        </div>
      </div>
      <Wires lines={traffic} height={height} focus={focus} />
      <ul className="map-column" aria-label="Applications">
        {apps.map((a) => (
          <li key={a.id} className={`map-node${dimmed([a.id])}`} onMouseEnter={() => setFocus(a.id)} onFocus={() => setFocus(a.id)}
            onBlur={() => setFocus(undefined)}>
            <Avatar kind="app" id={a.id} name={a.name} />
            <span className="grow">
              <Link to={`/apps/${a.id}`} className="title stretched truncate">{a.name}</Link>
              <small className="truncate">
                {a.services.length > 0 ? a.services.join(' · ') : a.current ? new URL(a.url).host : 'Not live yet'}
              </small>
              <span className="map-uses">
                {uses(a.id).map((l) => databases.find((d) => d.id === l.databaseId)?.name).filter(Boolean).join(', ')}
              </span>
            </span>
            <span className={`dot tone-${toneOf(a.status)}`} title={statusLabel(a.status)} />
            <span className="visually-hidden">{statusLabel(a.status)}</span>
          </li>
        ))}
      </ul>
      {databases.length > 0 && (
        <>
          <Wires lines={data} height={height} focus={focus} />
          <ul className="map-column map-databases" aria-label="Databases" style={{ paddingTop: offset(databases.length) }}>
            {databases.map((d) => {
              const users = links.filter((l) => l.databaseId === d.id).map((l) => l.appId)
              return (
                <li key={d.id} className={`map-node${dimmed(users)}`}>
                  <Avatar kind="database" id={d.id} name={d.name} />
                  <span className="grow">
                    <Link to={`/databases/${d.id}`} className="title stretched truncate">{d.name}</Link>
                    <small>{users.length ? `${d.engine} · used by ${users.length}` : `${d.engine} · not connected`}</small>
                  </span>
                  <span className={`dot tone-${d.state ? health[d.state] : 'idle'}`} title={d.state ?? 'Checking'} />
                </li>
              )
            })}
          </ul>
        </>
      )}
    </div>
  )
}
