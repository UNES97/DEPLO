import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Link, NavLink, useNavigate, useParams } from 'react-router'
import {
  ChevronRight, Container, ExternalLink, Eye, GitBranch, Globe, History, KeyRound, LayoutDashboard, Play, ScrollText, Settings, Trash2,
} from 'lucide-react'
import { api, type App, type AppSettings, type Deployment } from '../api'
import { Commit, DeploymentList } from '../components/apps'
import { BuildFields, EnvEditor, PortField, RuntimeFields, SaveBar, toEnv, toRows } from '../components/forms'
import { repoName, RepoIcon } from '../components/icons'
import { Logs } from '../components/logs'
import { Alert, CopyButton, Empty, isActive, Loaded, PageHeader, StatusBadge, Time, useAction, useData, useDeploy, useTitle } from '../ui'

type Data = { app: App; deployments: Deployment[] }

const tabs = [
  { key: 'overview', label: 'Overview', icon: LayoutDashboard },
  { key: 'deployments', label: 'Deployments', icon: History },
  { key: 'logs', label: 'Logs', icon: ScrollText },
  { key: 'environment', label: 'Environment', icon: KeyRound },
  { key: 'settings', label: 'Settings', icon: Settings },
]

export function Application() {
  const { id, tab = 'overview' } = useParams()
  const state = useData<Data>(`/apps/${id}`)
  return <Loaded state={state}>{(data) => <Detail key={data.app.id} {...data} tab={tab} reload={state.reload} />}</Loaded>
}

function Detail({ app, deployments, tab, reload }: Data & { tab: string; reload: () => void }) {
  const { busy, deploy } = useDeploy()
  const running = app.latest && isActive(app.latest.status)
  const tabBar = useRef<HTMLElement>(null)
  useTitle(app.name)

  // On narrow screens the selected tab can start off screen.
  useEffect(() => {
    tabBar.current?.querySelector('.active')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [tab])

  return (
    <>
      <p className="crumbs"><Link to="/apps">Applications</Link> <ChevronRight size={13} aria-hidden="true" /> {app.name}</p>
      <PageHeader
        lead={<span className="tile large"><RepoIcon url={app.repoUrl} size={24} /></span>}
        title={<>{app.name} <StatusBadge status={app.status} /></>}
        meta={
          <>
            <a href={app.repoUrl} target="_blank" rel="noreferrer">{repoName(app.repoUrl)}</a>
            <span className="inline"><GitBranch size={14} aria-hidden="true" /> {app.branch || 'Default branch'}</span>
          </>
        }
      >
        {app.current && (
          <a className="button" href={app.url} target="_blank" rel="noreferrer"><ExternalLink size={15} aria-hidden="true" /> Visit</a>
        )}
        {running ? (
          <Link className="button primary" to={`/deployments/${app.latest!.id}`}><Eye size={15} aria-hidden="true" /> Watch deployment</Link>
        ) : (
          <button className="primary" disabled={busy} onClick={() => deploy(app.id)}>
            <Play size={15} aria-hidden="true" /> {busy ? 'Starting…' : 'Deploy latest commit'}
          </button>
        )}
      </PageHeader>
      <nav className="tabs" aria-label="Application" ref={tabBar}>
        {tabs.map((t) => (
          <NavLink key={t.key} end to={t.key === 'overview' ? `/apps/${app.id}` : `/apps/${app.id}/${t.key}`}>
            <t.icon size={15} aria-hidden="true" /> {t.label}
          </NavLink>
        ))}
      </nav>
      {tab === 'overview' && <Summary app={app} deployments={deployments} />}
      {tab === 'deployments' && <Deployments items={deployments} />}
      {tab === 'logs' &&
        (app.current ? (
          <Logs key={app.current.id} name={app.slug} path={`/apps/${app.id}/logs`} empty="The application has not written any output." />
        ) : (
          <Empty icon={ScrollText} title="No runtime logs yet">
            <p>Logs appear after the first successful deployment. Build logs are on each deployment.</p>
          </Empty>
        ))}
      {tab === 'environment' && <Environment app={app} />}
      {tab === 'settings' && <AppSettingsForm app={app} reload={reload} />}
    </>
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
        <span className="node"><RepoIcon url={app.repoUrl} size={18} /></span>
        <small>Source</small>
        <strong className="truncate">{app.branch || 'Default branch'}</strong>
        <span className="muted wrap-anywhere">{repoName(app.repoUrl)}</span>
      </li>
      <li>
        <span className="node"><History size={18} aria-hidden="true" /></span>
        <small>Live version</small>
        <strong>{current ? <Link to={`/deployments/${current.id}`}>Deployment #{current.id}</Link> : 'None'}</strong>
        {current ? <Commit d={current} /> : <span className="muted">Not deployed yet</span>}
      </li>
      <li>
        <span className="node"><Container size={18} aria-hidden="true" /></span>
        <small>Container</small>
        <strong>Port {app.port}</strong>
        <span className="muted">{app.memoryMb} MB limit</span>
      </li>
      <li>
        <span className="node"><Globe size={18} aria-hidden="true" /></span>
        <small>Address</small>
        <span className="inline">
          <strong className="wrap-anywhere">{current ? <a href={app.url} target="_blank" rel="noreferrer">{new URL(app.url).host}</a> : new URL(app.url).host}</strong>
          <CopyButton text={app.url} label="Copy address" />
        </span>
        <span className="muted">{app.status === 'healthy' ? 'Serving traffic' : app.status === 'down' ? 'Not responding' : current ? 'Previous version serving' : 'Waiting for a release'}</span>
      </li>
    </ol>
  )
}

function Summary({ app, deployments }: Data) {
  const { current, latest } = app
  return (
    <>
      {latest?.status === 'failed' && (
        <Alert
          title={`Deployment #${latest.id} failed: ${latest.error}`}
          detail={<>{latest.hint} {current && <span className="muted">Deployment #{current.id} is still serving traffic.</span>}</>}
        >
          <Link className="button" to={`/deployments/${latest.id}`}>View build log</Link>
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
        Automatic deployment is off: pushing to the repository changes nothing until you choose Deploy.
      </p>
      <section aria-labelledby="recent-title">
        <div className="section-head"><h2 id="recent-title">Recent deployments</h2></div>
        <DeploymentList items={deployments.slice(0, 5)} />
      </section>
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
  const initial: AppSettings = {
    name: app.name, repoUrl: app.repoUrl, branch: app.branch, dockerfile: app.dockerfile, port: app.port, healthPath: app.healthPath,
    memoryMb: app.memoryMb, healthTimeout: app.healthTimeout,
  }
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
          <label className="field">
            Repository URL
            <span className="prefixed">
              <RepoIcon url={form.repoUrl} />
              <input name="repoUrl" type="url" required autoComplete="off" spellCheck={false} value={form.repoUrl}
                onChange={(e) => setForm({ ...form, repoUrl: e.target.value })} />
            </span>
          </label>
        </SettingsGroup>
        <SettingsGroup title="Build" help="Which code is built, and how.">
          <BuildFields value={form} onChange={setForm} />
        </SettingsGroup>
        <SettingsGroup title="Runtime" help="How the container runs and when it is considered healthy.">
          <PortField value={form} onChange={setForm} />
          <RuntimeFields value={form} onChange={setForm} />
        </SettingsGroup>
        <SaveBar dirty={dirty} busy={busy} onDiscard={() => setForm(initial)} />
      </form>
      <section className="panel danger-zone">
        <div>
          <h2>Delete application</h2>
          <p className="muted">Stops the container and removes its images, variables and deployment history.</p>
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
