import { useRef, useState, type FormEvent } from 'react'
import { NavLink, useNavigate, useParams } from 'react-router'
import { api, type App, type AppSettings, type Deployment } from '../api'
import { Commit, DeploymentTable, Empty, isActive, Loaded, Logs, PageHeader, StatusLabel, Time, useAction, useData, useDeploy } from '../ui'
import { AppFields } from './Applications'

type Data = { app: App; deployments: Deployment[] }

export function Application() {
  const { id, tab = 'overview' } = useParams()
  const state = useData<Data>(`/apps/${id}`)
  return <Loaded state={state}>{(data) => <Detail key={data.app.id} {...data} tab={tab} reload={state.reload} />}</Loaded>
}

function Detail({ app, deployments, tab, reload }: Data & { tab: string; reload: () => void }) {
  const { busy, deploy } = useDeploy(app.id)
  const running = app.latest && isActive(app.latest.status)
  const tabs = ['overview', 'deployments', 'logs', 'environment', 'settings']

  return (
    <>
      <PageHeader
        title={app.name}
        meta={
          <>
            <StatusLabel status={app.status} />
            {app.current && <a href={app.url} target="_blank" rel="noreferrer">{app.url}</a>}
          </>
        }
      >
        {running ? (
          <NavLink className="button primary" to={`/deployments/${app.latest!.id}`}>View deployment</NavLink>
        ) : (
          <button className="primary" disabled={busy} onClick={deploy}>{busy ? 'Starting…' : 'Deploy latest commit'}</button>
        )}
      </PageHeader>
      <nav className="tabs" aria-label="Application">
        {tabs.map((t) => (
          <NavLink key={t} end to={t === 'overview' ? `/apps/${app.id}` : `/apps/${app.id}/${t}`}>
            {t[0].toUpperCase() + t.slice(1)}
          </NavLink>
        ))}
      </nav>
      {tab === 'overview' && <Summary app={app} deployments={deployments} />}
      {tab === 'deployments' && <DeploymentTable items={deployments} />}
      {tab === 'logs' &&
        (app.current ? (
          <Logs key={app.current.id} path={`/apps/${app.id}/logs`} empty="The application has not written any output." />
        ) : (
          <Empty title="No runtime logs yet">Logs appear after the first successful deployment. Build logs are on each deployment.</Empty>
        ))}
      {tab === 'environment' && <Environment app={app} />}
      {tab === 'settings' && <AppSettingsForm app={app} reload={reload} />}
    </>
  )
}

function Summary({ app, deployments }: Data) {
  const { current, latest } = app
  return (
    <>
      {latest?.status === 'failed' && (
        <div className="alert" role="alert">
          <div>
            <p><strong>Deployment #{latest.id} failed:</strong> {latest.error}</p>
            {latest.hint && <p>{latest.hint}</p>}
            {current && <p className="muted">Deployment #{current.id} is still serving traffic.</p>}
          </div>
          <NavLink className="button" to={`/deployments/${latest.id}`}>View build log</NavLink>
        </div>
      )}
      {app.status === 'down' && (
        <div className="alert" role="alert">
          <p>The live container is not running. Check the runtime logs, then deploy again or roll back.</p>
          <NavLink className="button" to={`/apps/${app.id}/logs`}>View logs</NavLink>
        </div>
      )}
      <dl className="details">
        <dt>Live version</dt>
        <dd>{current ? <><NavLink to={`/deployments/${current.id}`}>#{current.id}</NavLink> <Commit d={current} /></> : 'Nothing deployed yet'}</dd>
        {current && <><dt>Deployed</dt><dd><Time at={current.finishedAt!} /></dd></>}
        <dt>Repository</dt>
        <dd><a href={app.repoUrl} target="_blank" rel="noreferrer">{app.repoUrl}</a></dd>
        <dt>Branch</dt>
        <dd>{app.branch || 'Repository default'}</dd>
        <dt>Port</dt>
        <dd>{app.port}</dd>
        <dt>Automatic deployment</dt>
        <dd>Off. Pushing to the repository changes nothing until you choose Deploy.</dd>
      </dl>
      <section>
        <h2>Recent deployments</h2>
        <DeploymentTable items={deployments.slice(0, 5)} />
      </section>
    </>
  )
}

const toText = (env: Record<string, string>) => Object.entries(env).map(([k, v]) => `${k}=${v}`).join('\n')

function parseEnv(text: string) {
  const env: Record<string, string> = {}
  text.split('\n').forEach((line, i) => {
    if (!line.trim() || line.trimStart().startsWith('#')) return
    const at = line.indexOf('=')
    if (at < 1) throw new Error(`Line ${i + 1} must look like NAME=value.`)
    env[line.slice(0, at).trim()] = line.slice(at + 1)
  })
  return env
}

function Environment({ app }: { app: App }) {
  const state = useData<Record<string, string>>(`/apps/${app.id}/env`, 0)
  return <Loaded state={state}>{(env) => <EnvironmentForm app={app} initial={toText(env)} />}</Loaded>
}

function EnvironmentForm({ app, initial }: { app: App; initial: string }) {
  const [text, setText] = useState(initial)
  const [saved, setSaved] = useState(initial)
  const [visible, setVisible] = useState(initial === '')
  const { busy, run } = useAction()

  const save = (e: FormEvent) => {
    e.preventDefault()
    run(async () => {
      await api(`/apps/${app.id}/env`, 'PUT', parseEnv(text))
      setSaved(text)
    }, 'Variables saved. They apply from the next deployment.')
  }

  return (
    <form onSubmit={save} className="wide-form">
      <p className="muted">
        One <code>NAME=value</code> per line. Values are encrypted at rest, given to the running container only, and applied on the next
        deployment or rollback.
      </p>
      {visible ? (
        <textarea aria-label="Environment variables" rows={14} spellCheck={false} value={text} onChange={(e) => setText(e.target.value)} />
      ) : (
        <Empty title={`${Object.keys(parseEnv(text)).length} variables are hidden`}>
          <button type="button" onClick={() => setVisible(true)}>Show and edit</button>
        </Empty>
      )}
      <div className="actions">
        <button className="primary" disabled={busy || text === saved}>{busy ? 'Saving…' : 'Save variables'}</button>
      </div>
    </form>
  )
}

function AppSettingsForm({ app, reload }: { app: App; reload: () => void }) {
  const navigate = useNavigate()
  const { busy, run } = useAction()
  const dialog = useRef<HTMLDialogElement>(null)
  const [confirm, setConfirm] = useState('')
  const [form, setForm] = useState<AppSettings>({
    name: app.name, repoUrl: app.repoUrl, branch: app.branch, dockerfile: app.dockerfile, port: app.port, healthPath: app.healthPath,
    memoryMb: app.memoryMb, healthTimeout: app.healthTimeout,
  })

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
    <div className="narrow">
      <form onSubmit={save}>
        <AppFields value={form} onChange={setForm} />
        <p className="muted">Renaming keeps the current address.</p>
        <div className="actions"><button className="primary" disabled={busy}>Save settings</button></div>
      </form>
      <section className="danger-zone">
        <h2>Delete application</h2>
        <p>Stops the running container and removes its images, variables and deployment history.</p>
        <button className="danger" onClick={() => dialog.current?.showModal()}>Delete application</button>
      </section>
      <dialog ref={dialog} onClose={() => setConfirm('')}>
        <form onSubmit={remove}>
          <h2>Delete {app.name}?</h2>
          <p>This cannot be undone.</p>
          <label>
            Type <code>{app.name}</code> to confirm
            <input value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="off" />
          </label>
          <div className="actions">
            <button className="danger" disabled={busy || confirm !== app.name}>Delete permanently</button>
            <button type="button" onClick={() => dialog.current?.close()}>Keep application</button>
          </div>
        </form>
      </dialog>
    </div>
  )
}
