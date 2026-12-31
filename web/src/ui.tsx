import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { Link, useNavigate } from 'react-router'
import { api, stream, type Deployment, type Status } from './api'

/** Loads a resource and refreshes it while the tab is visible. */
export function useData<T>(path: string, interval = 3000) {
  const [data, setData] = useState<T>()
  const [error, setError] = useState('')
  const latest = useRef(path)
  latest.current = path

  const reload = useCallback(
    () =>
      api<T>(path).then(
        (d) => latest.current === path && (setData(d), setError('')),
        (e) => latest.current === path && setError(e.message),
      ),
    [path],
  )

  useEffect(() => {
    setData(undefined)
    reload()
    if (!interval) return
    const timer = setInterval(() => document.hidden || reload(), interval)
    return () => clearInterval(timer)
  }, [reload, interval])

  return { data, error, reload }
}

type Notify = (message: string, failed?: boolean) => void
export const NotifyContext = createContext<Notify>(() => {})

/** Runs an operation with a busy state and reports its outcome. */
export function useAction() {
  const notify = useContext(NotifyContext)
  const [busy, setBusy] = useState(false)
  const run = async (operation: () => Promise<unknown>, success?: string) => {
    setBusy(true)
    try {
      await operation()
      if (success) notify(success)
    } catch (e) {
      notify((e as Error).message, true)
    } finally {
      setBusy(false)
    }
  }
  return { busy, run }
}

export function useDeploy(appId: number) {
  const navigate = useNavigate()
  const { busy, run } = useAction()
  const deploy = () =>
    run(async () => {
      const { id } = await api<{ id: number }>(`/apps/${appId}/deploy`, 'POST')
      navigate(`/deployments/${id}`)
    })
  return { busy, deploy }
}

export const isActive = (status: Status) => status === 'queued' || status === 'building' || status === 'deploying'

const labels: Record<Status, string> = {
  queued: 'Queued',
  building: 'Building',
  deploying: 'Deploying',
  healthy: 'Healthy',
  failed: 'Failed',
  cancelled: 'Cancelled',
  down: 'Down',
  unknown: 'Unknown',
  'not deployed': 'Not deployed',
}

export function StatusLabel({ status, label }: { status: Status; label?: string }) {
  return <span className={`status status-${status.replace(' ', '-')}`}>{label ?? labels[status]}</span>
}

export function deploymentLabel(d: Deployment) {
  if (d.live) return 'Live'
  return d.status === 'healthy' ? 'Replaced' : labels[d.status]
}

export function ago(time: string) {
  const seconds = Math.max(0, (Date.now() - new Date(time).getTime()) / 1000)
  if (seconds < 60) return 'just now'
  if (seconds < 3600) return `${Math.floor(seconds / 60)} min ago`
  if (seconds < 86400) return `${Math.floor(seconds / 3600)} h ago`
  return new Date(time).toLocaleDateString()
}

export function duration(d: Deployment) {
  if (!d.startedAt) return '—'
  const end = d.finishedAt ? new Date(d.finishedAt).getTime() : Date.now()
  const s = Math.max(0, Math.round((end - new Date(d.startedAt).getTime()) / 1000))
  return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`
}

export function Time({ at }: { at: string }) {
  return <time dateTime={at} title={new Date(at).toLocaleString()}>{ago(at)}</time>
}

export function Commit({ d }: { d: Deployment }) {
  if (!d.commitSha) return <span className="muted">{isActive(d.status) ? 'Commit not read yet' : 'No commit'}</span>
  return (
    <span className="commit" title={d.commitSha}>
      <code>{d.commitSha.slice(0, 7)}</code> {d.commitMessage}
    </span>
  )
}

export function PageHeader({ title, meta, children }: { title: ReactNode; meta?: ReactNode; children?: ReactNode }) {
  return (
    <header className="page-header">
      <div>
        <h1>{title}</h1>
        {meta && <div className="meta">{meta}</div>}
      </div>
      {children && <div className="actions">{children}</div>}
    </header>
  )
}

/** Renders the loading and failure states of a resource, then its content. */
export function Loaded<T>({ state, children }: { state: { data?: T; error: string; reload: () => void }; children: (data: T) => ReactNode }) {
  return (
    <>
      {state.error && (
        <div className="alert" role="alert">
          <p>{state.error}</p>
          <button onClick={state.reload}>Try again</button>
        </div>
      )}
      {state.data !== undefined ? children(state.data) : !state.error && <p className="muted">Loading…</p>}
    </>
  )
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="empty">
      <strong>{title}</strong>
      {children}
    </div>
  )
}

export function DeploymentTable({ items, showApp }: { items: Deployment[]; showApp?: boolean }) {
  if (!items.length) return <Empty title="No deployments yet">Deployments appear here once you start one.</Empty>
  return (
    <div className="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Deployment</th>
            {showApp && <th>Application</th>}
            <th>Status</th>
            <th>Commit</th>
            <th>Duration</th>
            <th>Started</th>
          </tr>
        </thead>
        <tbody>
          {items.map((d) => (
            <tr key={d.id}>
              <td>
                <Link to={`/deployments/${d.id}`}>#{d.id}</Link>
                {d.trigger === 'rollback' && <span className="muted"> rollback</span>}
              </td>
              {showApp && <td><Link to={`/apps/${d.appId}`}>{d.appName}</Link></td>}
              <td><StatusLabel status={d.status} label={deploymentLabel(d)} /></td>
              <td><Commit d={d} /></td>
              <td>{duration(d)}</td>
              <td><Time at={d.createdAt} /></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

/** A live log viewer that follows new output unless the reader scrolls up. */
export function Logs({ path, onStatus, empty }: { path: string; onStatus?: (d: Deployment) => void; empty: string }) {
  const [lines, setLines] = useState<string[]>([])
  const [state, setState] = useState<'connecting' | 'live' | 'ended' | 'error'>('connecting')
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  const box = useRef<HTMLPreElement>(null)
  const follow = useRef(true)
  const status = useRef(onStatus)
  status.current = onStatus

  useEffect(() => {
    const controller = new AbortController()
    let ended = false
    setLines([])
    setState('connecting')
    stream(path, controller.signal, (event, data) => {
      if (event === 'lines') {
        setState('live')
        setLines((old) => [...old, ...data].slice(-5000))
      } else if (event === 'status') status.current?.(data)
      else if (event === 'end') {
        ended = true
        setState('ended')
      }
    })
      .then(() => {
        if (!ended && !controller.signal.aborted) throw new Error('The log connection closed.')
      })
      .catch((e) => {
        if (controller.signal.aborted) return
        setError(e.message)
        setState('error')
      })
    return () => controller.abort()
  }, [path, attempt])

  useEffect(() => {
    if (follow.current && box.current) box.current.scrollTop = box.current.scrollHeight
  }, [lines])

  return (
    <div className="logs">
      <div className="logs-bar">
        <span>{{ connecting: 'Connecting…', live: 'Following output', ended: 'Complete', error }[state]}</span>
        {(state === 'error' || state === 'ended') && <button onClick={() => setAttempt((n) => n + 1)}>Reload</button>}
      </div>
      <pre
        ref={box}
        tabIndex={0}
        aria-label="Log output"
        onScroll={(e) => {
          const el = e.currentTarget
          follow.current = el.scrollHeight - el.scrollTop - el.clientHeight < 30
        }}
      >
        {lines.length ? lines.join('\n') : state === 'connecting' ? '' : empty}
      </pre>
    </div>
  )
}
