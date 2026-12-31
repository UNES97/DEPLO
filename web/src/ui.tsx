import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router'
import {
  Ban, Check, CircleAlert, CircleCheck, CircleDashed, CircleHelp, CirclePause, CircleX, Clock, Copy, LoaderCircle, TriangleAlert,
  type LucideIcon,
} from 'lucide-react'
import { api, type Deployment, type Status } from './api'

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

export function useDeploy() {
  const navigate = useNavigate()
  const { busy, run } = useAction()
  const deploy = (appId: number) =>
    run(async () => {
      const { id } = await api<{ id: number }>(`/apps/${appId}/deploy`, 'POST')
      navigate(`/deployments/${id}`)
    })
  return { busy, deploy }
}

export function useTitle(title: string) {
  useEffect(() => {
    document.title = `${title} · DEPLO`
  }, [title])
}

export const isActive = (status: Status) => status === 'queued' || status === 'building' || status === 'deploying'

const statuses: Record<Status, { label: string; icon: LucideIcon; tone: string }> = {
  queued: { label: 'Queued', icon: Clock, tone: 'warn' },
  building: { label: 'Building', icon: LoaderCircle, tone: 'info' },
  deploying: { label: 'Deploying', icon: LoaderCircle, tone: 'info' },
  healthy: { label: 'Healthy', icon: CircleCheck, tone: 'ok' },
  failed: { label: 'Failed', icon: CircleX, tone: 'bad' },
  cancelled: { label: 'Cancelled', icon: Ban, tone: 'idle' },
  down: { label: 'Down', icon: TriangleAlert, tone: 'bad' },
  stopped: { label: 'Stopped', icon: CirclePause, tone: 'idle' },
  unknown: { label: 'Unknown', icon: CircleHelp, tone: 'idle' },
  'not deployed': { label: 'Not deployed', icon: CircleDashed, tone: 'idle' },
}

export const toneOf = (status: Status) => statuses[status].tone

export function StatusBadge({ status, label }: { status: Status; label?: string }) {
  const s = statuses[status]
  return (
    <span className={`badge tone-${s.tone}`}>
      <s.icon size={14} className={isActive(status) && s.icon === LoaderCircle ? 'spin' : ''} aria-hidden="true" />
      {label ?? s.label}
    </span>
  )
}

export function deploymentLabel(d: Deployment) {
  if (d.live) return 'Live'
  return d.status === 'healthy' ? 'Replaced' : statuses[d.status].label
}

export const statusLabel = (status: Status) => statuses[status].label

const relative = new Intl.RelativeTimeFormat('en', { numeric: 'auto', style: 'narrow' })
const absolute = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

export function Time({ at }: { at: string }) {
  const seconds = (new Date(at).getTime() - Date.now()) / 1000
  const age = Math.abs(seconds)
  const text =
    age < 45 ? 'just now'
    : age < 3600 ? relative.format(Math.round(seconds / 60), 'minute')
    : age < 86400 ? relative.format(Math.round(seconds / 3600), 'hour')
    : relative.format(Math.round(seconds / 86400), 'day')
  return <time dateTime={at} title={absolute.format(new Date(at))}>{text}</time>
}

export function duration(d: Deployment) {
  if (!d.startedAt) return '—'
  const end = d.finishedAt ? new Date(d.finishedAt).getTime() : Date.now()
  const s = Math.max(0, Math.round((end - new Date(d.startedAt).getTime()) / 1000))
  return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`
}

export function CopyButton({ text, label }: { text: string; label: string }) {
  const { run } = useAction()
  const [copied, setCopied] = useState(false)
  return (
    <button
      type="button"
      className="icon-button"
      aria-label={label}
      title={label}
      onClick={() =>
        run(async () => {
          await navigator.clipboard.writeText(text)
          setCopied(true)
          setTimeout(() => setCopied(false), 1500)
        })
      }
    >
      {copied ? <Check size={15} aria-hidden="true" /> : <Copy size={15} aria-hidden="true" />}
    </button>
  )
}

export function PageHeader({ title, meta, lead, children }: { title: ReactNode; meta?: ReactNode; lead?: ReactNode; children?: ReactNode }) {
  return (
    <header className="page-header">
      {lead}
      <div className="grow">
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
        <Alert title={state.error}>
          <button onClick={state.reload}>Try again</button>
        </Alert>
      )}
      {state.data !== undefined
        ? children(state.data)
        : !state.error && (
            <div className="skeleton" role="status" aria-label="Loading">
              <span /><span /><span />
            </div>
          )}
    </>
  )
}

export function Alert({ title, detail, children, tone = 'bad' }: { title: ReactNode; detail?: ReactNode; children?: ReactNode; tone?: 'bad' | 'warn' }) {
  return (
    <div className={`alert tone-${tone}`} role="alert">
      <CircleAlert size={18} aria-hidden="true" />
      <div className="grow">
        <strong>{title}</strong>
        {detail && <div className="alert-detail">{detail}</div>}
      </div>
      {children}
    </div>
  )
}

/** An on/off switch with a name and an explanation. */
export function Toggle({ label, help, checked, onChange }: { label: string; help?: ReactNode; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <label className="toggle">
      <input type="checkbox" role="switch" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span>
        <strong>{label}</strong>
        {help && <small>{help}</small>}
      </span>
    </label>
  )
}

export function Empty({ icon: Icon, title, children }: { icon: LucideIcon; title: string; children?: ReactNode }) {
  return (
    <div className="empty">
      <Icon size={22} aria-hidden="true" />
      <strong>{title}</strong>
      {children}
    </div>
  )
}
