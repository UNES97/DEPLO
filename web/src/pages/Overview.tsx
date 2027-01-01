import { useState } from 'react'
import { Link } from 'react-router'
import { ArrowRight, Check, CircleCheck, Container, LoaderCircle, Plus, Rocket, TriangleAlert } from 'lucide-react'
import type { App, Deployment, Event } from '../api'
import { AppCards, DeploymentList } from '../components/apps'
import { AreaChart, DeployChart, Gauge, MemoryMap, type Series } from '../components/charts'
import { GitHubIcon } from '../components/icons'
import { ServerMap, type Connection } from '../components/map'
import { cpu, formatMemory, total, used, useResources } from '../components/resources'
import { Avatar, colorOf } from '../identity'
import { Alert, isActive, Loaded, Time, useData, useTitle } from '../ui'

type Data = {
  apps: App[]
  deployments: Deployment[]
  activity: Event[]
  days: { day: string; healthy: number; failed: number }[]
  docker: string
  links: Connection[]
  databases: { id: number; name: string; engine: string }[]
}
type Item = { id: number; name: string; engine: string; state: 'ready' | 'starting' | 'stopped' }

export const needsAttention = (a: App) => a.status === 'down' || a.latest?.status === 'failed'

/** The most important thing about the server right now, in one sentence. */
function headline(apps: App[]) {
  const attention = apps.filter(needsAttention).length
  const running = apps.filter((a) => a.latest && isActive(a.latest.status)).length
  if (!apps.length) return { icon: Rocket, tone: 'idle', text: 'Ready for your first deployment' }
  if (attention) return { icon: TriangleAlert, tone: 'bad', text: attention === 1 ? '1 application needs attention' : `${attention} applications need attention` }
  if (running) return { icon: LoaderCircle, tone: 'info', text: running === 1 ? '1 deployment in progress' : `${running} deployments in progress` }
  if (!apps.some((a) => a.current)) return { icon: Rocket, tone: 'idle', text: 'Nothing is live yet' }
  return { icon: CircleCheck, tone: 'ok', text: 'Everything is running' }
}

export function Overview() {
  const state = useData<Data>('/overview')
  const resources = useResources()
  const databases = useData<Item[]>('/databases', 15000).data
  const [metric, setMetric] = useState<'memory' | 'cpu'>('memory')
  useTitle('Overview')
  return (
    <Loaded state={state}>
      {({ apps, deployments, activity, days, links, databases: mapped, docker }) => {
        const status = headline(apps)
        const live = apps.filter((a) => a.status === 'healthy').length
        const containers = resources?.containers ?? []
        const memory = total(containers, used)
        const hostMemory = (resources?.memory ?? 0) / 1024 ** 2
        // docker stats reports one full core as 100%.
        const load = resources ? total(containers, cpu) / resources.cpus : 0
        const owners = new Map<string, Series & { memory: number }>()
        for (const c of containers) {
          const kind = c.databaseId ? 'database' : 'app'
          const id = c.databaseId || c.appId
          const key = `${kind[0]}${id}`
          owners.set(key, { key, kind, id, name: c.owner, memory: (owners.get(key)?.memory ?? 0) + used(c) })
        }
        const series = [...owners.values()].sort((a, b) => a.key.localeCompare(b.key))
        const deployed = days.reduce((n, d) => n + d.healthy + d.failed, 0)
        const failed = days.reduce((n, d) => n + d.failed, 0)
        return (
          <div className="overview">
            <header className="page-header">
              <span className={`tile large tone-${status.tone}`}>
                <status.icon size={22} className={status.tone === 'info' ? 'spin' : ''} aria-hidden="true" />
              </span>
              <div className="grow">
                <h1>{status.text}</h1>
                <div className="meta">
                  <span className="inline">
                    <Container size={15} aria-hidden="true" /> {docker ? `Docker ${docker}` : 'Docker offline'}
                  </span>
                  {resources && <span>{resources.cpus} CPUs · {formatMemory(hostMemory)} memory</span>}
                </div>
              </div>
              <Link className="button primary" to="/apps/new"><Plus size={16} aria-hidden="true" /> New application</Link>
            </header>
            {!docker && <Alert title="Docker is unreachable" detail="Nothing can be deployed until it runs. Start Docker on the server and this page will update." />}
            {!apps.some((a) => a.current) && <Onboarding apps={apps} />}

            <div className="hero">
              <section className="panel" aria-labelledby="usage-title">
                <div className="section-head">
                  <h2 id="usage-title">{metric === 'memory' ? 'Memory' : 'CPU'}, last hour</h2>
                  <div className="segmented" role="group" aria-label="Measure">
                    <button aria-pressed={metric === 'memory'} onClick={() => setMetric('memory')}>Memory</button>
                    <button aria-pressed={metric === 'cpu'} onClick={() => setMetric('cpu')}>CPU</button>
                  </div>
                </div>
                <AreaChart history={resources?.history ?? []} series={series} metric={metric}
                  format={metric === 'memory' ? formatMemory : (v) => `${v.toFixed(1)}%`} />
                <MemoryMap items={series} />
              </section>
              <section className="panel gauges" aria-label="Server">
                <Gauge label="Server memory in use by DEPLO" value={resources ? `${formatMemory(memory)} of ${formatMemory(hostMemory)}` : 'Measuring…'}
                  percent={hostMemory ? (memory / hostMemory) * 100 : 0} />
                <Gauge label="Server CPU in use by DEPLO" value={resources ? `${resources.cpus} CPUs` : 'Measuring…'} percent={load} />
                <Gauge goal label="Applications live" value={`${live} of ${apps.length}`} percent={apps.length ? (live / apps.length) * 100 : 0} />
              </section>
            </div>

            {apps.length > 0 && (
              <section className="panel" aria-labelledby="map-title">
                <div className="section-head">
                  <h2 id="map-title">Your server</h2>
                  <span className="muted map-hint">Point at an app to follow its connections</span>
                </div>
                <ServerMap apps={apps} links={links}
                  databases={mapped.map((d) => ({ ...d, state: databases?.find((x) => x.id === d.id)?.state }))} />
              </section>
            )}

            {apps.length > 0 && (
              <section aria-labelledby="apps-title">
                <div className="section-head">
                  <h2 id="apps-title">Applications</h2>
                  <Link to="/apps">View all <ArrowRight size={14} aria-hidden="true" /></Link>
                </div>
                <AppCards apps={apps.slice(0, 7)} />
              </section>
            )}

            <div className="dashboard">
              <div>
                <section className="panel" aria-labelledby="deploys-title">
                  <div className="section-head">
                    <h2 id="deploys-title">Deployments, last 14 days</h2>
                    <span className="muted">{deployed} total, {failed} failed</span>
                  </div>
                  <DeployChart days={days} />
                </section>
                <section aria-label="Recent deployments">
                  <DeploymentList items={deployments.slice(0, 6)} showApp />
                </section>
              </div>
              <aside aria-label="Databases and activity">
                <section className="panel">
                  <div className="section-head">
                    <h2>Databases</h2>
                    <Link to="/databases">Manage <ArrowRight size={14} aria-hidden="true" /></Link>
                  </div>
                  {databases?.length ? (
                    <ul className="mini-list">
                      {databases.map((d) => (
                        <li key={d.id}>
                          <Avatar kind="database" id={d.id} name={d.name} size="small" />
                          <Link className="truncate grow" to={`/databases/${d.id}`}>{d.name}</Link>
                          <span className={`badge tone-${d.state === 'ready' ? 'ok' : d.state === 'starting' ? 'info' : 'bad'}`}>
                            <span className="dot" /> {d.state}
                          </span>
                        </li>
                      ))}
                    </ul>
                  ) : (
                    <p className="muted">{databases ? 'PostgreSQL, MySQL or Redis in one step.' : 'Loading…'}</p>
                  )}
                </section>
                <section className="panel">
                  <div className="section-head">
                    <h2>Activity</h2>
                    <Link to="/activity">All <ArrowRight size={14} aria-hidden="true" /></Link>
                  </div>
                  <ul className="mini-list">
                    {activity.map((e) => (
                      <li key={e.id} className="stacked">
                        <span>
                          {e.appId && <i className="key" style={{ background: colorOf('app', e.appId) }} />}
                          {e.appName && <strong>{e.appName} </strong>}{e.message}
                        </span>
                        <small><Time at={e.at} /></small>
                      </li>
                    ))}
                  </ul>
                </section>
              </aside>
            </div>
          </div>
        )
      }}
    </Loaded>
  )
}

function Onboarding({ apps }: { apps: App[] }) {
  const { data: github } = useData<{ login: string }>('/github', 0)
  const app = apps[0]
  const steps = [
    { done: true, title: 'Create your account', help: 'Your server is secured.' },
    { done: Boolean(github?.login), title: 'Connect GitHub', help: 'Optional. Needed for private repositories.', to: '/settings', action: 'Connect GitHub' },
    { done: Boolean(app), title: 'Add an application', help: 'Any repository with a Dockerfile.', to: '/apps/new', action: 'Add application' },
    { done: false, title: 'Go live', help: 'Traffic moves once your app responds.', to: app && `/apps/${app.id}`, action: 'Open application' },
  ]
  const next = steps.findIndex((s) => !s.done && s.title !== 'Connect GitHub')
  return (
    <section aria-labelledby="start-title">
      <div className="section-head">
        <h2 id="start-title">Get to your first deployment</h2>
        <span className="muted">{steps.filter((s) => s.done).length} of {steps.length} done</span>
      </div>
      <ol className="onboarding">
        {steps.map((s, i) => (
          <li key={s.title} className={s.done ? 'done' : i === next ? 'next' : ''}>
            <span className="step-mark">{s.done ? <Check size={15} aria-label="Done" /> : i === 1 ? <GitHubIcon size={15} /> : i + 1}</span>
            <strong>{s.title}</strong>
            <p>{s.help}</p>
            {!s.done && s.to && <Link className={i === next ? 'button primary small' : 'button small'} to={s.to}>{s.action}</Link>}
          </li>
        ))}
      </ol>
    </section>
  )
}
