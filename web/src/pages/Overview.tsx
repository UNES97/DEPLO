import { Link } from 'react-router'
import type { App, Deployment, Event } from '../api'
import { DeploymentTable, Empty, Loaded, PageHeader, useData } from '../ui'
import { AppTable } from './Applications'
import { ActivityList } from './System'

type Data = { apps: App[]; deployments: Deployment[]; activity: Event[]; docker: string }
type Usage = { name: string; cpu: string; memory: string }

export function Overview() {
  const state = useData<Data>('/overview')
  return (
    <>
      <PageHeader title="Overview">
        <Link className="button primary" to="/apps/new">New application</Link>
      </PageHeader>
      <Loaded state={state}>
        {({ apps, deployments, activity, docker }) => {
          const count = (test: (a: App) => boolean) => apps.filter(test).length
          const attention = count((a) => a.status === 'down' || a.latest?.status === 'failed')
          return (
            <>
              {!docker && (
                <div className="alert" role="alert">
                  <p>Docker is unreachable, so nothing can be deployed. Start Docker on the server and this page will update.</p>
                </div>
              )}
              {!apps.some((a) => a.current) && <Onboarding apps={apps} />}
              <dl className="stats">
                <div><dt>Applications</dt><dd>{apps.length}</dd></div>
                <div><dt>Healthy</dt><dd>{count((a) => a.status === 'healthy')}</dd></div>
                <div><dt>Need attention</dt><dd className={attention ? 'danger-text' : ''}>{attention}</dd></div>
                <div><dt>Docker</dt><dd>{docker || 'Offline'}</dd></div>
              </dl>
              {apps.length > 0 && (
                <>
                  <section>
                    <h2>Applications</h2>
                    <AppTable apps={apps} />
                  </section>
                  <section>
                    <h2>Recent deployments</h2>
                    <DeploymentTable items={deployments} showApp />
                  </section>
                  <Resources />
                </>
              )}
              <section>
                <h2>Recent activity</h2>
                <ActivityList events={activity} />
              </section>
            </>
          )
        }}
      </Loaded>
    </>
  )
}

function Onboarding({ apps }: { apps: App[] }) {
  const { data: github } = useData<{ login: string }>('/github', 0)
  const app = apps[0]
  const steps = [
    { done: true, title: 'Create your account' },
    {
      done: Boolean(github?.login),
      title: 'Connect GitHub (optional)',
      help: 'Only needed for private repositories and to pick from a list.',
      to: '/settings',
      action: 'Connect',
    },
    { done: Boolean(app), title: 'Add an application', help: 'Any Git repository with a Dockerfile.', to: '/apps/new', action: 'Add' },
    {
      done: false,
      title: 'Deploy it',
      help: 'DEPLO builds the image and switches traffic once the app responds.',
      to: app && `/apps/${app.id}`,
      action: 'Open application',
    },
  ]
  return (
    <section>
      <h2>Get to your first deployment</h2>
      <ol className="steps">
        {steps.map((s) => (
          <li key={s.title} className={s.done ? 'done' : ''}>
            <div>
              <strong>{s.title}</strong>
              {s.help && !s.done && <p className="muted">{s.help}</p>}
            </div>
            {s.done ? <span className="muted">Done</span> : s.to && <Link to={s.to}>{s.action}</Link>}
          </li>
        ))}
      </ol>
    </section>
  )
}

function Resources() {
  const state = useData<Usage[]>('/resources', 10000)
  return (
    <section>
      <h2>Resource usage</h2>
      <Loaded state={state}>
        {(rows) =>
          rows.length ? (
            <div className="table-wrap">
              <table>
                <thead><tr><th>Container</th><th>CPU</th><th>Memory</th></tr></thead>
                <tbody>
                  {rows.map((r) => (
                    <tr key={r.name}>
                      <td><code>{r.name}</code></td>
                      <td>{r.cpu}</td>
                      <td>{r.memory}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : (
            <Empty title="No containers are running" />
          )
        }
      </Loaded>
    </section>
  )
}
