import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { api, type Deployment } from '../api'
import { Commit, deploymentLabel, duration, isActive, Loaded, Logs, PageHeader, StatusLabel, Time, useAction, useData, useDeploy } from '../ui'

export function DeploymentPage() {
  const { id } = useParams()
  const state = useData<Deployment>(`/deployments/${id}`)
  return <Loaded state={state}>{(d) => <Detail key={d.id} initial={d} />}</Loaded>
}

const stages = ['queued', 'building', 'deploying', 'healthy'] as const

function Detail({ initial }: { initial: Deployment }) {
  // The log stream reports status changes sooner than polling does.
  const [streamed, setStreamed] = useState<Deployment>()
  const d = streamed && !streamed.finishedAt ? streamed : initial.finishedAt ? initial : (streamed ?? initial)
  const navigate = useNavigate()
  const { busy, run } = useAction()
  const redeploy = useDeploy(d.appId)
  const reached = stages.indexOf(d.status as (typeof stages)[number])

  const rollback = () =>
    run(async () => {
      const { id } = await api<{ id: number }>(`/deployments/${d.id}/rollback`, 'POST')
      navigate(`/deployments/${id}`)
    })

  return (
    <>
      <p className="crumbs">
        <Link to={`/apps/${d.appId}`}>{d.appName}</Link> / <Link to={`/apps/${d.appId}/deployments`}>Deployments</Link>
      </p>
      <PageHeader title={`Deployment #${d.id}`} meta={<StatusLabel status={d.status} label={deploymentLabel(d)} />}>
        {isActive(d.status) && (
          <button disabled={busy} onClick={() => run(() => api(`/deployments/${d.id}/cancel`, 'POST'), 'Cancellation requested.')}>
            Cancel deployment
          </button>
        )}
        {d.status === 'healthy' && !d.live && !d.imageRemoved && (
          <button className="primary" disabled={busy} onClick={rollback}>Roll back to this version</button>
        )}
        {(d.status === 'failed' || d.status === 'cancelled') && (
          <button className="primary" disabled={redeploy.busy} onClick={redeploy.deploy}>Deploy latest commit</button>
        )}
      </PageHeader>

      {reached >= 0 && d.status !== 'healthy' && (
        <ol className="progress" aria-label="Progress">
          {stages.map((s, i) => (
            <li key={s} className={i < reached ? 'done' : i === reached ? 'current' : ''} aria-current={i === reached ? 'step' : undefined}>
              {s[0].toUpperCase() + s.slice(1)}
            </li>
          ))}
        </ol>
      )}
      {d.status === 'healthy' && !d.live && d.imageRemoved && (
        <p className="muted">Rollback is not available: only the images of the last 5 successful versions are kept.</p>
      )}
      {d.status === 'failed' && (
        <div className="alert" role="alert">
          <div>
            <p><strong>{d.error}</strong></p>
            {d.hint && <p>{d.hint}</p>}
            <p className="muted">The previous live version, if any, was left running.</p>
          </div>
        </div>
      )}

      <dl className="details">
        <dt>Commit</dt>
        <dd><Commit d={d} /></dd>
        <dt>Trigger</dt>
        <dd>{d.trigger === 'rollback' ? 'Rollback (reuses a built image with the current variables)' : 'Manual'}</dd>
        <dt>Created</dt>
        <dd><Time at={d.createdAt} /></dd>
        <dt>Duration</dt>
        <dd>{duration(d)}</dd>
      </dl>
      <section>
        <h2>Build and release log</h2>
        <Logs path={`/deployments/${d.id}/logs`} onStatus={setStreamed} empty="No output was recorded." />
      </section>
    </>
  )
}
