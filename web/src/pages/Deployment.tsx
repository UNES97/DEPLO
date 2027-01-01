import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { Check, ChevronRight, CircleX, Container, Download, Globe, HeartPulse, LoaderCircle, Package, Play, RotateCcw, Square } from 'lucide-react'
import { api, type Deployment } from '../api'
import { Commit } from '../components/apps'
import { Logs } from '../components/logs'
import { Doctor } from '../components/setup'
import { Alert, deploymentLabel, duration, isActive, Loaded, PageHeader, StatusBadge, Time, useAction, useData, useDeploy, useTitle } from '../ui'

export function DeploymentPage() {
  const { id } = useParams()
  const state = useData<Deployment>(`/deployments/${id}`)
  return <Loaded state={state}>{(d) => <Detail key={d.id} initial={d} />}</Loaded>
}

// Each stage begins when the engine writes the matching line to the log.
const buildStages = [
  { label: 'Clone', icon: Download, starts: 'Cloning ' },
  { label: 'Build', icon: Package, starts: 'Building image ' },
]
const releaseStages = [
  { label: 'Start', icon: Container, starts: 'Starting ' },
  { label: 'Health check', icon: HeartPulse, starts: 'Waiting for a response ' },
  { label: 'Live', icon: Globe, starts: 'Deployment is live' },
]
const rollbackStages = [{ label: 'Reuse image', icon: RotateCcw, starts: 'Reusing image ' }]
const pullStages = [{ label: 'Pull image', icon: Download, starts: 'Pulling image ' }]

function Stages({ d, lines }: { d: Deployment; lines: string[] }) {
  // A Compose build also pulls images; only an image application never clones.
  const pulled = lines.some((l) => l.startsWith('Pulling image ')) && !lines.some((l) => l.startsWith('Cloning '))
  const stages = [...(d.trigger === 'rollback' ? rollbackStages : pulled ? pullStages : buildStages), ...releaseStages]
  let reached = -1
  stages.forEach((s, i) => {
    if (lines.some((l) => l.startsWith(s.starts))) reached = i
  })
  const stopped = d.status === 'failed' || d.status === 'cancelled'
  // A known commit means cloning succeeded, so a failure right after it belongs to the build.
  if (stopped && reached === 0 && d.trigger !== 'rollback' && d.commitSha) reached = 1

  return (
    <ol className="stages" aria-label="Progress">
      {stages.map((s, i) => {
        const state =
          d.status === 'healthy' || i < reached ? 'done'
          : i === reached && stopped ? 'failed'
          : i === reached ? 'current'
          : 'waiting'
        const Icon = state === 'done' ? Check : state === 'failed' ? CircleX : state === 'current' ? LoaderCircle : s.icon
        return (
          <li key={s.label} className={state} aria-current={state === 'current' ? 'step' : undefined}>
            <span className="node"><Icon size={17} className={state === 'current' ? 'spin' : ''} aria-hidden="true" /></span>
            <span>{s.label}<span className="visually-hidden">: {state}</span></span>
          </li>
        )
      })}
    </ol>
  )
}

/** Re-renders every second while a deployment runs, so its duration counts up. */
function useTicking(active: boolean) {
  const [, setTick] = useState(0)
  useEffect(() => {
    if (!active) return
    const timer = setInterval(() => setTick((t) => t + 1), 1000)
    return () => clearInterval(timer)
  }, [active])
}

function Detail({ initial }: { initial: Deployment }) {
  // The log stream reports status changes sooner than polling does.
  const [streamed, setStreamed] = useState<Deployment>()
  const [lines, setLines] = useState<string[]>([])
  const d = streamed && !streamed.finishedAt ? streamed : initial.finishedAt ? initial : (streamed ?? initial)
  const navigate = useNavigate()
  const { busy, run } = useAction()
  const redeploy = useDeploy()
  useTicking(isActive(d.status))
  useTitle(`${d.appName} #${d.id}`)

  const rollback = () =>
    run(async () => {
      const { id } = await api<{ id: number }>(`/deployments/${d.id}/rollback`, 'POST')
      navigate(`/deployments/${id}`)
    })

  return (
    <>
      <p className="crumbs">
        <Link to="/apps">Applications</Link> <ChevronRight size={13} aria-hidden="true" />
        <Link to={`/apps/${d.appId}`}>{d.appName}</Link> <ChevronRight size={13} aria-hidden="true" />
        Deployment #{d.id}
      </p>
      <PageHeader
        title={<>Deployment #{d.id} <StatusBadge status={d.status} label={deploymentLabel(d)} /></>}
        meta={
          <>
            <Commit d={d} />
            <span>{d.trigger === 'rollback' ? 'Rollback with current variables' : d.trigger === 'push' ? 'Started by a push' : 'Started manually'} <Time at={d.createdAt} /></span>
            <span className="tabular">{isActive(d.status) ? 'Running for' : 'Took'} {duration(d)}</span>
          </>
        }
      >
        {isActive(d.status) && (
          <button disabled={busy} onClick={() => run(() => api(`/deployments/${d.id}/cancel`, 'POST'), 'Cancellation requested.')}>
            <Square size={13} aria-hidden="true" /> Cancel deployment
          </button>
        )}
        {d.status === 'healthy' && !d.live && !d.imageRemoved && !d.compose && (
          <button className="primary" disabled={busy} onClick={rollback}><RotateCcw size={15} aria-hidden="true" /> Roll back to this version</button>
        )}
        {(d.status === 'failed' || d.status === 'cancelled') && (
          <button className="primary" disabled={redeploy.busy} onClick={() => redeploy.deploy(d.appId)}>
            <Play size={15} aria-hidden="true" /> Deploy latest commit
          </button>
        )}
      </PageHeader>

      <Stages d={d} lines={lines} />
      {d.status === 'failed' && <Doctor d={d} />}
      {d.status === 'failed' && !d.diagnosis && (
        <Alert title={d.error} detail={<>{d.hint} <span className="muted">The previous live version, if any, was left running.</span></>} />
      )}
      {d.status === 'healthy' && !d.live && d.compose && (
        <p className="note">Compose releases cannot be rolled back. Revert the commit and deploy again.</p>
      )}
      {d.status === 'healthy' && !d.live && d.imageRemoved && !d.compose && (
        <p className="note">Rollback is not available: only the images of the last 5 successful versions are kept.</p>
      )}

      <Logs name={`deployment-${d.id}`} path={`/deployments/${d.id}/logs`} onStatus={setStreamed} onLines={setLines} empty="No output was recorded." />
    </>
  )
}
