import { Link } from 'react-router'
import { ArrowRight, Check, CircleCheck, Container, LoaderCircle, Plus, Rocket, TriangleAlert } from 'lucide-react'
import type { App, Deployment } from '../api'
import { AppList, DeploymentList } from '../components/apps'
import { GitHubIcon } from '../components/icons'
import { Alert, isActive, Loaded, useData, useTitle } from '../ui'

type Data = { apps: App[]; deployments: Deployment[]; docker: string }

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
  useTitle('Overview')
  return (
    <Loaded state={state}>
      {({ apps, deployments, docker }) => {
        const status = headline(apps)
        const live = apps.filter((a) => a.status === 'healthy').length
        return (
          <>
            <header className="page-header">
              <span className={`tile large tone-${status.tone}`}>
                <status.icon size={22} className={status.tone === 'info' ? 'spin' : ''} aria-hidden="true" />
              </span>
              <div className="grow">
                <h1>{status.text}</h1>
                <div className="meta">
                  <span>{live} of {apps.length} applications live</span>
                  <span className="inline">
                    <Container size={15} aria-hidden="true" /> {docker ? `Docker ${docker}` : 'Docker offline'}
                  </span>
                </div>
              </div>
              <Link className="button primary" to="/apps/new"><Plus size={16} aria-hidden="true" /> New application</Link>
            </header>
            {!docker && <Alert title="Docker is unreachable" detail="Nothing can be deployed until it runs. Start Docker on the server and this page will update." />}
            {!apps.some((a) => a.current) && <Onboarding apps={apps} />}
            {apps.length > 0 && (
              <>
                <section aria-labelledby="apps-title">
                  <div className="section-head">
                    <h2 id="apps-title">Applications</h2>
                    <Link to="/apps">View all <ArrowRight size={14} aria-hidden="true" /></Link>
                  </div>
                  <AppList apps={apps.slice(0, 6)} />
                </section>
                <section aria-labelledby="deploys-title">
                  <div className="section-head">
                    <h2 id="deploys-title">Recent deployments</h2>
                    <Link to="/activity">All activity <ArrowRight size={14} aria-hidden="true" /></Link>
                  </div>
                  <DeploymentList items={deployments.slice(0, 5)} showApp />
                </section>
              </>
            )}
          </>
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
