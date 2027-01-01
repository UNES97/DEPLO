import { useContext, useEffect, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router'
import { Container, Database, Globe, Layers, Package, ScanSearch, Stethoscope, TriangleAlert, Wrench } from 'lucide-react'
import { api, type Deployment, type Plan } from '../api'
import { NotifyContext, Toggle, useAction } from '../ui'

export const engineNames = { postgres: 'PostgreSQL', mysql: 'MySQL', redis: 'Redis' } as const
type Engine = keyof typeof engineNames

/** Creates a database, waits until it accepts connections and returns the variables an app needs to use it. */
export async function createDatabaseFor(appName: string, engine: Engine, names: string[]) {
  const name = `${appName}-db`.slice(0, 40)
  const { id } = await api<{ id: number }>('/databases', 'POST', { name, engine })
  for (let i = 0; i < 90; i++) {
    const { database } = await api<{ database: { state: string } }>(`/databases/${id}`)
    if (database.state === 'ready') break
    await new Promise((r) => setTimeout(r, 2000))
  }
  const { values } = await api<{ values: Record<string, string> }>(`/databases/${id}/variables`, 'POST', { names })
  return values
}

/** Reads the repository shortly after its address stops changing. */
export function useInspection(repoUrl: string, branch: string, onPlan: (plan: Plan) => void) {
  const [plan, setPlan] = useState<Plan>()
  const [reading, setReading] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    setPlan(undefined)
    setError('')
    if (!/^https:\/\/[^/]+\/[^/]+\/.+|^https:\/\/[^/]+\/[^/]+\.git$/.test(repoUrl)) return setReading(false)
    let current = true
    setReading(true)
    const timer = setTimeout(
      () =>
        api<Plan>('/inspect', 'POST', { repoUrl, branch }).then(
          (p) => {
            if (!current) return
            setPlan(p)
            setReading(false)
            onPlan(p)
          },
          (e) => {
            if (!current) return
            setError(e.message)
            setReading(false)
          },
        ),
      700,
    )
    return () => {
      current = false
      clearTimeout(timer)
    }
    // onPlan is deliberately left out: the repository alone decides when to read again.
  }, [repoUrl, branch])

  return { plan, reading, error }
}

export function PlanSummary({ plan, reading, error, compose, database, onDatabase }: {
  plan?: Plan
  reading: boolean
  error: string
  compose: boolean
  database: boolean
  onDatabase: (v: boolean) => void
}) {
  if (reading)
    return (
      <div className="callout tone-info" role="status">
        <ScanSearch size={17} aria-hidden="true" />
        <p className="grow">Reading your repository…</p>
      </div>
    )
  if (error || (plan && !plan.supported))
    return (
      <div className="callout tone-warn" role="status">
        <TriangleAlert size={17} aria-hidden="true" />
        <p className="grow">{error || plan!.notes.join(' ')}</p>
      </div>
    )
  if (!plan) return null
  if (compose && plan.compose) {
    const { file, services, env } = plan.compose
    return (
      <div className="callout tone-ok" role="status">
        <ScanSearch size={17} aria-hidden="true" />
        <div className="grow">
          <strong>Found {file}</strong>
          <p>
            {services.length} {services.length === 1 ? 'service runs' : 'services run'} together on a private network.{' '}
            {env.length > 0 ? `It needs ${env.length} ${env.length === 1 ? 'variable' : 'variables'}, listed below.` : 'No variables are required.'}
          </p>
        </div>
      </div>
    )
  }
  const required = plan.env.filter((e) => !e.optional)
  return (
    <div className="callout tone-ok" role="status">
      <ScanSearch size={17} aria-hidden="true" />
      <div className="grow">
        <strong>{plan.framework === 'Dockerfile' ? 'Found your Dockerfile' : `Looks like ${plan.framework}`}</strong>
        <p>
          Port {plan.port} is filled in.{' '}
          {required.length > 0 ? `The code reads ${required.length} ${required.length === 1 ? 'variable' : 'variables'} you may need to set below.` : 'No variables are required.'}
        </p>
        {plan.notes.map((note) => <p key={note} className="danger-text">{note}</p>)}
        {plan.database && (
          <Toggle
            label={`Create a ${engineNames[plan.database]} database and connect it`}
            help="The code uses one. Connection variables are filled in for you."
            checked={database}
            onChange={onDatabase}
          />
        )}
      </div>
    </div>
  )
}

/** Chooses between the Compose file and a single container, and which service visitors reach. */
export function ComposeChoice({ plan, service, compose, onCompose, onService }: {
  plan: Plan
  service: string
  compose: boolean
  onCompose: (v: boolean) => void
  onService: (name: string, port: number) => void
}) {
  const found = plan.compose
  if (!found) return null
  return (
    <div className="compose-choice">
      {plan.framework && (
        <div className="segmented" role="group" aria-label="How to run it">
          <button type="button" aria-pressed={compose} onClick={() => onCompose(true)}>
            <Layers size={14} aria-hidden="true" /> Compose <span>{found.services.length}</span>
          </button>
          <button type="button" aria-pressed={!compose} onClick={() => onCompose(false)}>
            <Container size={14} aria-hidden="true" /> {plan.framework} only
          </button>
        </div>
      )}
      {compose && (
        <fieldset>
          <legend>Which service should visitors reach?</legend>
          <ul className="service-list">
            {found.services.map((s) => (
              <li key={s.name}>
                <button type="button" aria-pressed={service === s.name} onClick={() => onService(s.name, s.port)}>
                  {s.built ? <Package size={16} aria-hidden="true" /> : <Database size={16} aria-hidden="true" />}
                  <span className="grow">
                    <strong>{s.name}</strong>
                    <small>{s.built ? 'Built from your code' : s.image}</small>
                  </span>
                  {s.port > 0 && <code>{s.port}</code>}
                  {service === s.name && <span className="tag"><Globe size={11} aria-hidden="true" /> Public</span>}
                </button>
              </li>
            ))}
          </ul>
        </fieldset>
      )}
    </div>
  )
}

/** The cause of a failed deployment, with a one-step fix where there is one. */
export function Doctor({ d }: { d: Deployment }) {
  const navigate = useNavigate()
  const notify = useContext(NotifyContext)
  const { busy, run } = useAction()
  const [value, setValue] = useState('')
  const found = d.diagnosis
  if (!found) return null

  const redeploy = async (path: string, body?: unknown) => {
    const { id } = await api<{ id: number }>(path, 'POST', body)
    navigate(`/deployments/${id}`)
  }
  const apply = (e: FormEvent) => {
    e.preventDefault()
    run(async () => {
      if (found.fix !== 'database') return redeploy(`/deployments/${d.id}/fix`, { value })
      notify('Creating the database. The first one takes a minute.')
      const env = await api<Record<string, string>>(`/apps/${d.appId}/env`)
      const values = await createDatabaseFor(d.appName, found.value as Engine, Object.keys(env))
      await api(`/apps/${d.appId}/env`, 'PUT', { ...env, ...values })
      await redeploy(`/apps/${d.appId}/deploy`)
    })
  }

  return (
    <section className="doctor" aria-labelledby="doctor-title">
      <Stethoscope size={22} aria-hidden="true" />
      <div className="grow">
        <h2 id="doctor-title">{found.title}</h2>
        <p>{found.detail}</p>
        {found.fix && (
          <form onSubmit={apply}>
            {found.fix === 'env' && !found.value && (
              <input className="mono" required autoComplete="off" spellCheck={false} aria-label={`Value for ${found.name}`}
                placeholder={`Value for ${found.name}`} value={value} onChange={(e) => setValue(e.target.value)} />
            )}
            <button className="primary" disabled={busy}>
              {found.fix === 'database' ? <Database size={15} aria-hidden="true" /> : <Wrench size={15} aria-hidden="true" />}
              {busy ? 'Working…'
                : found.fix === 'port' ? `Use port ${found.value} and redeploy`
                : found.fix === 'memory' ? `Give it ${found.value} MB and redeploy`
                : found.fix === 'timeout' ? `Wait up to ${found.value} seconds and redeploy`
                : found.fix === 'database' ? `Create ${engineNames[found.value as Engine]}, connect and redeploy`
                : found.value ? `Set ${found.name}=${found.value} and redeploy`
                : 'Save and redeploy'}
            </button>
          </form>
        )}
      </div>
    </section>
  )
}
