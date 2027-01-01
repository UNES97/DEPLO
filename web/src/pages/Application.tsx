import { lazy, Suspense, useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Link, NavLink, useNavigate, useParams } from 'react-router'
import {
  ArrowRight, ChevronRight, Container, DatabaseBackup, ExternalLink, Eye, GitBranch, Globe, History, KeyRound, LayoutDashboard, Play, Power, RotateCw,
  ScrollText, Settings, Square, SquareTerminal, Trash2,
} from 'lucide-react'
import { api, type App, type Deployment } from '../api'
import { Commit, DeploymentList } from '../components/apps'
import { BackupList, DailyToggle, OffServerNote, type Backup } from '../components/backups'
import { DomainFields, Previews, PushFields } from '../components/delivery'
import { BuildFields, EnvEditor, PortField, RuntimeFields, SaveBar, settingsOf, StorageFields, toEnv, toRows } from '../components/forms'
import { repoName, RepoIcon, sourceName } from '../components/icons'
import { Logs } from '../components/logs'
import { AreaChart } from '../components/charts'
import { ContainerUsage, formatMemory, useResources } from '../components/resources'
import { Avatar } from '../identity'
import { Alert, CopyButton, Empty, isActive, Loaded, PageHeader, StatusBadge, Time, useAction, useData, useDeploy, useTitle } from '../ui'

type Data = { app: App; deployments: Deployment[]; previews: App[] }

const tabs = [
  { key: 'overview', label: 'Overview', icon: LayoutDashboard },
  { key: 'deployments', label: 'Deployments', icon: History },
  { key: 'logs', label: 'Logs', icon: ScrollText },
  { key: 'terminal', label: 'Terminal', icon: SquareTerminal },
  { key: 'environment', label: 'Environment', icon: KeyRound },
  { key: 'backups', label: 'Backups', icon: DatabaseBackup },
  { key: 'settings', label: 'Settings', icon: Settings },
]

const Terminal = lazy(() => import('../components/terminal'))

export function Application() {
  const { id, tab = 'overview' } = useParams()
  const state = useData<Data>(`/apps/${id}`)
  return <Loaded state={state}>{(data) => <Detail key={data.app.id} {...data} tab={tab} reload={state.reload} />}</Loaded>
}

function Detail({ app, deployments, previews, tab, reload }: Data & { tab: string; reload: () => void }) {
  const { busy, deploy } = useDeploy()
  const control = useAction()
  const running = app.latest && isActive(app.latest.status)
  const tabBar = useRef<HTMLElement>(null)
  useTitle(app.name)

  const act = (action: 'restart' | 'stop' | 'start', done: string) =>
    control.run(async () => {
      await api(`/apps/${app.id}/${action}`, 'POST')
      reload()
    }, done)

  // On narrow screens the selected tab can start off screen.
  useEffect(() => {
    tabBar.current?.querySelector('.active')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [tab])

  return (
    <>
      <p className="crumbs"><Link to="/apps">Applications</Link> <ChevronRight size={13} aria-hidden="true" /> {app.name}</p>
      <PageHeader
        lead={<Avatar kind="app" id={app.id} name={app.name} size="large" />}
        title={<>{app.name} <StatusBadge status={app.status} /></>}
        meta={
          app.image ? (
            <code translate="no">{app.image}</code>
          ) : (
            <>
              <a href={app.repoUrl} target="_blank" rel="noreferrer">{repoName(app.repoUrl)}</a>
              <span className="inline"><GitBranch size={14} aria-hidden="true" /> {app.branch || 'Default branch'}</span>
            </>
          )
        }
      >
        {app.current && !running && app.status !== 'stopped' && (
          <>
            <button disabled={control.busy} onClick={() => act('restart', `${app.name} restarted.`)} title="Restart the running version without rebuilding">
              <RotateCw size={15} aria-hidden="true" /> Restart
            </button>
            <button disabled={control.busy} onClick={() => act('stop', `${app.name} stopped.`)} title="Take the application offline">
              <Square size={13} aria-hidden="true" /> Stop
            </button>
            <a className="button" href={app.url} target="_blank" rel="noreferrer"><ExternalLink size={15} aria-hidden="true" /> Visit</a>
          </>
        )}
        {app.status === 'stopped' && (
          <button disabled={control.busy} onClick={() => act('start', `${app.name} started.`)}><Power size={15} aria-hidden="true" /> Start</button>
        )}
        {running ? (
          <Link className="button primary" to={`/deployments/${app.latest!.id}`}><Eye size={15} aria-hidden="true" /> Watch deployment</Link>
        ) : (
          <button className="primary" disabled={busy} onClick={() => deploy(app.id)}>
            <Play size={15} aria-hidden="true" /> {busy ? 'Starting…' : app.image ? 'Pull and deploy' : 'Deploy latest commit'}
          </button>
        )}
      </PageHeader>
      <nav className="tabs" aria-label="Application" ref={tabBar}>
        {tabs.filter((t) => t.key !== 'backups' || app.dataServices.length > 0).map((t) => (
          <NavLink key={t.key} end to={t.key === 'overview' ? `/apps/${app.id}` : `/apps/${app.id}/${t.key}`}>
            <t.icon size={15} aria-hidden="true" /> {t.label}
          </NavLink>
        ))}
      </nav>
      {tab === 'overview' && <Summary app={app} deployments={deployments} previews={previews} />}
      {tab === 'deployments' && <Deployments items={deployments} />}
      {tab === 'logs' &&
        (app.current ? (
          <RuntimeLogs key={app.current.id} app={app} />
        ) : (
          <Empty icon={ScrollText} title="No runtime logs yet">
            <p>Logs appear after the first successful deployment. Build logs are on each deployment.</p>
          </Empty>
        ))}
      {tab === 'environment' && <Environment app={app} />}
      {tab === 'terminal' &&
        (app.current && app.status !== 'stopped' ? (
          <RuntimeTerminal key={app.current.id} app={app} />
        ) : (
          <Empty icon={SquareTerminal} title="The application is not running">
            <p>Deploy or start it, then open a terminal inside it.</p>
          </Empty>
        ))}
      {tab === 'backups' && <AppBackups app={app} />}
      {tab === 'settings' && <AppSettingsForm app={app} reload={reload} />}
    </>
  )
}

function ServicePicker({ services, value, onChange }: { services: string[]; value: string; onChange: (s: string) => void }) {
  if (!services.length) return null
  return (
    <div className="toolbar">
      <div className="segmented" role="group" aria-label="Service">
        {services.map((s) => (
          <button key={s} aria-pressed={value === s} onClick={() => onChange(s)}>{s}</button>
        ))}
      </div>
    </div>
  )
}

/** A Compose application has one log and one terminal per service; start with the public one. */
function useService(app: App) {
  const [picked, setPicked] = useState('')
  const service = app.services.includes(picked) ? picked : app.services.includes(app.service) ? app.service : (app.services[0] ?? '')
  return [service, setPicked] as const
}

const byService = (service: string) => (service ? `?service=${encodeURIComponent(service)}` : '')

function RuntimeLogs({ app }: { app: App }) {
  const [service, setService] = useService(app)
  return (
    <>
      <ServicePicker services={app.services} value={service} onChange={setService} />
      <Logs key={service} name={service ? `${app.slug}-${service}` : app.slug}
        path={`/apps/${app.id}/logs${byService(service)}`} empty="The application has not written any output." />
    </>
  )
}

function RuntimeTerminal({ app }: { app: App }) {
  const [service, setService] = useService(app)
  return (
    <>
      <ServicePicker services={app.services} value={service} onChange={setService} />
      <Suspense fallback={<p className="muted">Loading…</p>}>
        <Terminal key={service} path={`/apps/${app.id}/terminal${byService(service)}`} title={service || app.name}
          note="Changes to files outside its storage folders are lost on the next deployment." />
      </Suspense>
    </>
  )
}

type ServiceBackups = { name: string; engine: string; restorable: boolean; backups: Backup[] }

function AppBackups({ app }: { app: App }) {
  const state = useData<{ services: ServiceBackups[]; daily: boolean; offServer: boolean }>(`/apps/${app.id}/backups`, 5000)
  const { busy, run } = useAction()
  return (
    <Loaded state={state}>
      {({ services, daily, offServer }) => (
        <>
          <section className="panel">
            <OffServerNote connected={offServer} />
            <DailyToggle initial={daily} save={(next) => api(`/apps/${app.id}/backups`, 'PUT', { daily: next })} />
            <p className="muted">
              PostgreSQL backs up the database named in <code>POSTGRES_DB</code>, and MySQL or MariaDB the one in{' '}
              <code>MYSQL_DATABASE</code>. The newest 7 are kept.
            </p>
          </section>
          {services.map((s) => (
            <section className="panel" key={s.name}>
              <div className="section-head">
                <h2>{s.name} <span className="tag">{s.engine}</span></h2>
                <button className="small" disabled={busy} onClick={() => run(async () => {
                  await api(`/apps/${app.id}/backups/${encodeURIComponent(s.name)}`, 'POST')
                  await state.reload()
                }, `${s.name} backed up.`)}>
                  <History size={13} aria-hidden="true" /> {busy ? 'Working…' : 'Back up now'}
                </button>
              </div>
              <BackupList backups={s.backups} name={s.name} restorable={s.restorable} onRestored={state.reload} />
            </section>
          ))}
        </>
      )}
    </Loaded>
  )
}

function Deployments({ items }: { items: Deployment[] }) {
  const [failedOnly, setFailedOnly] = useState(false)
  const failed = items.filter((d) => d.status === 'failed')
  return (
    <>
      {failed.length > 0 && (
        <div className="toolbar">
          <div className="segmented" role="group" aria-label="Filter">
            <button aria-pressed={!failedOnly} onClick={() => setFailedOnly(false)}>All <span>{items.length}</span></button>
            <button aria-pressed={failedOnly} onClick={() => setFailedOnly(true)}>Failed <span>{failed.length}</span></button>
          </div>
        </div>
      )}
      <DeploymentList items={failedOnly ? failed : items} />
    </>
  )
}

/** How a request reaches the application, from source to public address. */
function ReleasePath({ app }: { app: App }) {
  const { current } = app
  const tone = app.status === 'healthy' ? 'ok' : app.status === 'down' ? 'bad' : 'idle'
  return (
    <ol className={`release-path tone-${tone}`} aria-label="Release path">
      <li>
        <span className="node"><RepoIcon url={app.repoUrl} image={app.image} size={18} /></span>
        <small>Source</small>
        <strong className="truncate">{app.image ? 'Docker image' : app.branch || 'Default branch'}</strong>
        <span className="muted wrap-anywhere">{sourceName(app)}</span>
      </li>
      <li>
        <span className="node"><History size={18} aria-hidden="true" /></span>
        <small>Live version</small>
        <strong>{current ? <Link to={`/deployments/${current.id}`}>Deployment #{current.id}</Link> : 'None'}</strong>
        {current ? <Commit d={current} /> : <span className="muted">Not deployed yet</span>}
      </li>
      <li>
        <span className="node"><Container size={18} aria-hidden="true" /></span>
        <small>{app.services.length > 0 ? 'Services' : 'Container'}</small>
        <strong>{app.services.length > 0 ? `${app.services.length} running together` : `Port ${app.port}`}</strong>
        <span className="muted wrap-anywhere">
          {app.services.length > 0 ? `${app.service} on port ${app.port}` : `${app.memoryMb} MB limit`}
        </span>
      </li>
      <li>
        <span className="node"><Globe size={18} aria-hidden="true" /></span>
        <small>Address</small>
        <span className="inline">
          <strong className="wrap-anywhere">{current ? <a href={app.url} target="_blank" rel="noreferrer">{new URL(app.url).host}</a> : new URL(app.url).host}</strong>
          <CopyButton text={app.url} label="Copy address" />
        </span>
        <span className="muted">
          {app.status === 'healthy' ? 'Serving traffic' : app.status === 'down' ? 'Not responding' : app.status === 'stopped' ? 'Offline until started'
            : current ? 'Previous version serving' : 'Waiting for a release'}
        </span>
      </li>
    </ol>
  )
}

function Summary({ app, deployments, previews }: Data) {
  const { current, latest } = app
  const resources = useResources()
  const containers = resources?.containers.filter((c) => c.appId === app.id) ?? []
  const series = [{ key: `a${app.id}`, kind: 'app' as const, id: app.id, name: app.name }]
  const facts: [string, ReactNode][] = [
    ['Source', sourceName(app)],
    ...(app.image ? [] : [['Branch', app.branch || 'Repository default'] as [string, ReactNode]]),
    ['Build', app.image ? 'Ready-made image' : app.composeFile || app.dockerfile],
    ['Port', app.port],
    ['Health check', `${app.healthPath} within ${app.healthTimeout}s`],
    ['Memory limit', `${app.memoryMb} MB${app.composeFile ? ' per service' : ''}`],
    ...(app.composeFile ? [] : [['Storage', app.volumes.join(', ') || 'None'] as [string, ReactNode]]),
    ['Domain', app.domain || 'Not set'],
    ['Deploy on push', app.autoDeploy ? 'On' : 'Off'],
  ]
  return (
    <>
      {latest?.status === 'failed' && (
        <Alert
          title={`Deployment #${latest.id} failed: ${latest.diagnosis?.title ?? latest.error}`}
          detail={<>{latest.diagnosis?.detail ?? latest.hint} {current && <span className="muted">Deployment #{current.id} is still serving traffic.</span>}</>}
        >
          <Link className="button" to={`/deployments/${latest.id}`}>{latest.diagnosis?.fix ? 'Fix it' : 'View build log'}</Link>
        </Alert>
      )}
      {app.status === 'down' && (
        <Alert title="The live container is not running" detail="Check the runtime logs, then deploy again or roll back.">
          <Link className="button" to={`/apps/${app.id}/logs`}>View logs</Link>
        </Alert>
      )}
      <ReleasePath app={app} />
      <p className="note">
        {current && <>Last released <Time at={current.finishedAt!} />. </>}
        {app.previewOf !== null ? <>This is a temporary preview of pull request #{app.previewPr}.</>
          : app.autoDeploy ? 'Pushing to the repository deploys automatically.'
          : app.image ? 'Deploy again to pull the newest version of the image.'
          : <>Deploy on push is off. <Link to={`/apps/${app.id}/settings`}>Turn it on in Settings.</Link></>}
      </p>
      <Previews items={previews} />
      <div className="dashboard">
        <div>
          <div className="chart-pair">
            <section className="panel" aria-label="Memory">
              <h2>Memory, last hour</h2>
              <AreaChart history={resources?.history ?? []} series={series} metric="memory" format={formatMemory} />
            </section>
            <section className="panel" aria-label="CPU">
              <h2>CPU, last hour</h2>
              <AreaChart history={resources?.history ?? []} series={series} metric="cpu" format={(v) => `${v.toFixed(1)}%`} />
            </section>
          </div>
          <section aria-labelledby="recent-title">
            <div className="section-head">
              <h2 id="recent-title">Recent deployments</h2>
              <Link to={`/apps/${app.id}/deployments`}>View all <ArrowRight size={14} aria-hidden="true" /></Link>
            </div>
            <DeploymentList items={deployments.slice(0, 8)} />
          </section>
        </div>
        <aside aria-label="Application details">
          {containers.length > 1 && (
            <section className="panel">
              <h2>Memory by service</h2>
              <ContainerUsage containers={containers} name={(c) => c.service || c.owner} />
            </section>
          )}
          <section className="panel">
            <div className="section-head">
              <h2>Configuration</h2>
              <Link to={`/apps/${app.id}/settings`}>Edit <ArrowRight size={14} aria-hidden="true" /></Link>
            </div>
            <dl className="facts">
              {facts.map(([label, value]) => (
                <div key={label}>
                  <dt>{label}</dt>
                  <dd>{value}</dd>
                </div>
              ))}
            </dl>
          </section>
        </aside>
      </div>
    </>
  )
}

/** Asks before the tab closes with unsaved edits. */
function useUnsaved(dirty: boolean) {
  useEffect(() => {
    if (!dirty) return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])
}

function Environment({ app }: { app: App }) {
  const state = useData<Record<string, string>>(`/apps/${app.id}/env`, 0)
  return <Loaded state={state}>{(env) => <EnvironmentForm app={app} initial={env} />}</Loaded>
}

function EnvironmentForm({ app, initial }: { app: App; initial: Record<string, string> }) {
  const [rows, setRows] = useState(() => toRows(initial))
  const [saved, setSaved] = useState(() => JSON.stringify(toRows(initial)))
  const { busy, run } = useAction()
  const dirty = JSON.stringify(rows) !== saved
  useUnsaved(dirty)

  const save = (e: FormEvent) => {
    e.preventDefault()
    run(async () => {
      await api(`/apps/${app.id}/env`, 'PUT', toEnv(rows))
      setSaved(JSON.stringify(rows))
    }, 'Variables saved. They apply from the next deployment.')
  }

  return (
    <form onSubmit={save}>
      <section className="panel">
        <h2>Environment variables</h2>
        <p className="muted">Encrypted at rest and given only to the running container. Changes apply on the next deployment or rollback.</p>
        <EnvEditor rows={rows} onChange={setRows} />
      </section>
      <SaveBar dirty={dirty} busy={busy} onDiscard={() => setRows(JSON.parse(saved))} />
    </form>
  )
}

function AppSettingsForm({ app, reload }: { app: App; reload: () => void }) {
  const navigate = useNavigate()
  const { busy, run } = useAction()
  const dialog = useRef<HTMLDialogElement>(null)
  const [confirm, setConfirm] = useState('')
  const initial = settingsOf(app)
  const [form, setForm] = useState(initial)
  const dirty = JSON.stringify(form) !== JSON.stringify(initial)
  useUnsaved(dirty)

  const save = (e: FormEvent) => {
    e.preventDefault()
    run(async () => {
      await api(`/apps/${app.id}`, 'PUT', form)
      reload()
    }, 'Settings saved. Deploy to apply them.')
  }
  const remove = (e: FormEvent) => {
    e.preventDefault()
    run(async () => {
      await api(`/apps/${app.id}`, 'DELETE')
      navigate('/apps')
    }, `${app.name} deleted.`)
  }

  return (
    <>
      <form onSubmit={save}>
        <SettingsGroup title="General" help="What this application is and where its code lives.">
          <label className="field">
            Name
            <input name="name" required maxLength={60} autoComplete="off" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
            <small>Renaming keeps the current address.</small>
          </label>
          {app.image ? (
            <label className="field">
              Docker image
              <span className="prefixed">
                <RepoIcon url="" image={form.image} />
                <input name="image" required autoComplete="off" spellCheck={false} value={form.image}
                  onChange={(e) => setForm({ ...form, image: e.target.value })} />
              </span>
              <small>Change the tag to upgrade, then deploy.</small>
            </label>
          ) : (
            <label className="field">
              Repository URL
              <span className="prefixed">
                <RepoIcon url={form.repoUrl} />
                <input name="repoUrl" type="url" required autoComplete="off" spellCheck={false} value={form.repoUrl}
                  onChange={(e) => setForm({ ...form, repoUrl: e.target.value })} />
              </span>
            </label>
          )}
        </SettingsGroup>
        {!app.image && (
          <SettingsGroup title="Build" help="Which code is built, and how.">
            <BuildFields value={form} onChange={setForm} services={app.services} />
          </SettingsGroup>
        )}
        <SettingsGroup title="Runtime" help="How the container runs and when it is considered healthy.">
          <PortField value={form} onChange={setForm} />
          <RuntimeFields value={form} onChange={setForm} />
        </SettingsGroup>
        {app.previewOf === null && (
          <>
            {!form.composeFile && (
              <SettingsGroup title="Storage" help="Keep uploads, SQLite files and other data between deployments.">
                <StorageFields value={form} onChange={setForm} />
              </SettingsGroup>
            )}
            <SettingsGroup title="Domain" help="Serve the application on your own domain.">
              <DomainFields app={app} value={form} onChange={setForm} />
            </SettingsGroup>
            {!app.image && (
              <SettingsGroup title="Automation" help="Let GitHub tell DEPLO when code changes.">
                <PushFields app={app} value={form} onChange={setForm} />
              </SettingsGroup>
            )}
          </>
        )}
        <SaveBar dirty={dirty} busy={busy} onDiscard={() => setForm(initial)} />
      </form>
      <section className="panel danger-zone">
        <div>
          <h2>Delete application</h2>
          <p className="muted">Removes the container, images, variables, stored files, previews and deployment history.</p>
        </div>
        <button className="danger" onClick={() => dialog.current?.showModal()}><Trash2 size={15} aria-hidden="true" /> Delete</button>
      </section>
      <dialog ref={dialog} onClose={() => setConfirm('')} aria-labelledby="delete-title">
        <form onSubmit={remove}>
          <h2 id="delete-title">Delete {app.name}?</h2>
          <p>This cannot be undone.</p>
          <label className="field">
            <span>Type <strong>{app.name}</strong> to confirm</span>
            <input value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="off" spellCheck={false} />
          </label>
          <div className="actions">
            <button className="danger solid" disabled={busy || confirm !== app.name}>Delete permanently</button>
            <button type="button" onClick={() => dialog.current?.close()}>Keep application</button>
          </div>
        </form>
      </dialog>
    </>
  )
}

function SettingsGroup({ title, help, children }: { title: string; help: string; children: ReactNode }) {
  return (
    <section className="panel settings-group">
      <div>
        <h2>{title}</h2>
        <p className="muted">{help}</p>
      </div>
      <div>{children}</div>
    </section>
  )
}
