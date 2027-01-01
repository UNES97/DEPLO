import { Link } from 'react-router'
import {
  ArrowRight, Boxes, Check, CircleCheck, Container, Cpu, Database, LoaderCircle, MemoryStick, Plus, Rocket, TriangleAlert, type LucideIcon,
} from 'lucide-react'
import type { App, Deployment, Event } from '../api'
import { AppList, DeploymentList } from '../components/apps'
import { GitHubIcon } from '../components/icons'
import { ContainerUsage, cpu, formatMemory, total, used, useResources } from '../components/resources'
import { Alert, isActive, Loaded, Time, useData, useTitle } from '../ui'

type Data = { apps: App[]; deployments: Deployment[]; activity: Event[]; week: { total: number; failed: number }; docker: string }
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
  useTitle('Overview')
  return (
    <Loaded state={state}>
      {({ apps, deployments, activity, week, docker }) => {
        const status = headline(apps)
        const live = apps.filter((a) => a.status === 'healthy').length
        const containers = resources?.containers ?? []
        const memory = total(containers, used)
        const hostMemory = (resources?.memory ?? 0) / 1024 ** 2
        // docker stats reports one full core as 100%.
        const load = resources ? total(containers, cpu) / resources.cpus : 0
        const ready = databases?.filter((d) => d.state === 'ready').length ?? 0
        return (
          <>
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

            <ul className="stats">
              <Stat icon={Boxes} label="Applications live" to="/apps" value={`${live} of ${apps.length}`}
                note={apps.some(needsAttention) ? `${apps.filter(needsAttention).length} need attention` : 'No problems'} />
              <Stat icon={Database} label="Databases ready" to="/databases" value={databases ? `${ready} of ${databases.length}` : '…'}
                note={databases?.length ? 'PostgreSQL, MySQL, Redis' : 'None yet'} />
              <Stat icon={MemoryStick} label="Memory used" value={resources ? formatMemory(memory) : '…'}
                note={resources ? `of ${formatMemory(hostMemory)} on this server` : 'Measuring'} percent={resources ? (memory / hostMemory) * 100 : 0} />
              <Stat icon={Cpu} label="CPU used" value={resources ? `${load.toFixed(1)}%` : '…'}
                note="By your apps and databases" percent={load} />
              <Stat icon={Rocket} label="Deployments, 7 days" to="/activity" value={String(week.total)}
                note={week.failed ? `${week.failed} failed` : 'None failed'} />
            </ul>

            <div className="dashboard">
              <div>
                {apps.length > 0 && (
                  <section aria-labelledby="apps-title">
                    <div className="section-head">
                      <h2 id="apps-title">Applications</h2>
                      <Link to="/apps">View all <ArrowRight size={14} aria-hidden="true" /></Link>
                    </div>
                    <AppList apps={apps.slice(0, 8)} />
                  </section>
                )}
                <section aria-labelledby="deploys-title">
                  <div className="section-head">
                    <h2 id="deploys-title">Recent deployments</h2>
                  </div>
                  <DeploymentList items={deployments} showApp />
                </section>
              </div>
              <aside aria-label="Server">
                <section className="panel">
                  <h2>Resource usage</h2>
                  {containers.length ? (
                    <ContainerUsage containers={containers} name={(c) => (c.service ? `${c.owner} · ${c.service}` : c.owner)} />
                  ) : (
                    <p className="muted">{resources ? 'Nothing is running yet.' : 'Measuring…'}</p>
                  )}
                </section>
                <section className="panel">
                  <div className="section-head">
                    <h2>Databases</h2>
                    <Link to="/databases">Manage <ArrowRight size={14} aria-hidden="true" /></Link>
                  </div>
                  {databases?.length ? (
                    <ul className="mini-list">
                      {databases.map((d) => (
                        <li key={d.id}>
                          <span className={`dot tone-${d.state === 'ready' ? 'ok' : d.state === 'starting' ? 'info' : 'bad'}`} title={d.state} />
                          <Link className="truncate grow" to={`/databases/${d.id}`}>{d.name}</Link>
                          <span className="muted">{d.engine}</span>
                        </li>
                      ))}
                    </ul>
                  ) : (
                    <p className="muted">PostgreSQL, MySQL or Redis in one step.</p>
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
                        <span>{e.appName && <strong>{e.appName} </strong>}{e.message}</span>
                        <small><Time at={e.at} /></small>
                      </li>
                    ))}
                  </ul>
                </section>
              </aside>
            </div>
          </>
        )
      }}
    </Loaded>
  )
}

function Stat({ icon: Icon, label, value, note, percent, to }: {
  icon: LucideIcon
  label: string
  value: string
  note: string
  percent?: number
  to?: string
}) {
  return (
    <li>
      <span className="stat-label"><Icon size={14} aria-hidden="true" /> {to ? <Link className="stretched" to={to}>{label}</Link> : label}</span>
      <strong>{value}</strong>
      <small>{note}</small>
      {percent !== undefined && <meter min={0} max={100} high={85} value={Math.min(100, percent)} aria-label={label} />}
    </li>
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
