import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router'
import { api, type App, type AppSettings } from '../api'
import { Empty, Loaded, PageHeader, StatusLabel, Time, useAction, useData } from '../ui'

export function AppTable({ apps }: { apps: App[] }) {
  return (
    <div className="table-wrap">
      <table>
        <thead>
          <tr><th>Application</th><th>Status</th><th>Address</th><th>Live version</th><th>Last deployment</th></tr>
        </thead>
        <tbody>
          {apps.map((a) => (
            <tr key={a.id}>
              <td><Link to={`/apps/${a.id}`}>{a.name}</Link></td>
              <td><StatusLabel status={a.status} /></td>
              <td>{a.current ? <a href={a.url} target="_blank" rel="noreferrer">{new URL(a.url).host}</a> : <span className="muted">—</span>}</td>
              <td>{a.current?.commitSha ? <code>{a.current.commitSha.slice(0, 7)}</code> : <span className="muted">—</span>}</td>
              <td>{a.latest ? <Link to={`/deployments/${a.latest.id}`}><Time at={a.latest.createdAt} /></Link> : <span className="muted">Never</span>}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function Applications() {
  const state = useData<App[]>('/apps')
  return (
    <>
      <PageHeader title="Applications">
        <Link className="button primary" to="/apps/new">New application</Link>
      </PageHeader>
      <Loaded state={state}>
        {(apps) =>
          apps.length ? (
            <AppTable apps={apps} />
          ) : (
            <Empty title="No applications yet">
              <p>Add a Git repository that contains a Dockerfile.</p>
              <Link to="/apps/new">Create your first application</Link>
            </Empty>
          )
        }
      </Loaded>
    </>
  )
}

export function AppFields({ value, onChange }: { value: AppSettings; onChange: (v: AppSettings) => void }) {
  const set = (patch: Partial<AppSettings>) => onChange({ ...value, ...patch })
  return (
    <>
      <label>
        Name
        <input required maxLength={60} value={value.name} onChange={(e) => set({ name: e.target.value })} />
      </label>
      <label>
        Repository URL
        <input
          type="url"
          required
          placeholder="https://github.com/owner/repository"
          value={value.repoUrl}
          onChange={(e) => set({ repoUrl: e.target.value })}
        />
      </label>
      <label>
        Application port
        <input type="number" required min={1} max={65535} value={value.port || ''} onChange={(e) => set({ port: Number(e.target.value) })} />
        <small>The port your app listens on inside its container. It is also passed to the app as <code>PORT</code>.</small>
      </label>
      <details>
        <summary>Advanced settings</summary>
        <label>
          Branch
          <input placeholder="Repository default" value={value.branch} onChange={(e) => set({ branch: e.target.value })} />
        </label>
        <label>
          Dockerfile path
          <input value={value.dockerfile} onChange={(e) => set({ dockerfile: e.target.value })} />
          <small>A Dockerfile describes how to build and start your app.</small>
        </label>
        <label>
          Health check path
          <input value={value.healthPath} onChange={(e) => set({ healthPath: e.target.value })} />
          <small>A new version receives traffic only after this path answers without a server error.</small>
        </label>
        <label>
          Health check timeout (seconds)
          <input type="number" required min={5} max={600} value={value.healthTimeout || ''} onChange={(e) => set({ healthTimeout: Number(e.target.value) })} />
          <small>Increase this if your app is slow to start.</small>
        </label>
        <label>
          Memory limit (MB)
          <input type="number" required min={64} max={65536} value={value.memoryMb || ''} onChange={(e) => set({ memoryMb: Number(e.target.value) })} />
          <small>The container is stopped and restarted if it uses more than this.</small>
        </label>
      </details>
    </>
  )
}

type Repo = { full_name: string; clone_url: string; default_branch: string; private: boolean }

function RepoPicker({ onPick }: { onPick: (r: Repo) => void }) {
  const state = useData<Repo[]>('/github/repos', 0)
  const [query, setQuery] = useState('')
  return (
    <Loaded state={state}>
      {(repos) => {
        const matches = repos.filter((r) => r.full_name.toLowerCase().includes(query.toLowerCase()))
        return (
          <div className="picker">
            <input aria-label="Search repositories" placeholder="Search your repositories" value={query} onChange={(e) => setQuery(e.target.value)} />
            <ul>
              {matches.map((r) => (
                <li key={r.full_name}>
                  <button type="button" onClick={() => onPick(r)}>
                    <span>{r.full_name}</span>
                    <span className="muted">{r.private ? 'Private' : 'Public'}</span>
                  </button>
                </li>
              ))}
              {!matches.length && <li className="muted">No repositories match.</li>}
            </ul>
          </div>
        )
      }}
    </Loaded>
  )
}

export function NewApplication() {
  const navigate = useNavigate()
  const { busy, run } = useAction()
  const github = useData<{ login: string }>('/github', 0)
  const [form, setForm] = useState<AppSettings>({ name: '', repoUrl: '', branch: '', dockerfile: 'Dockerfile', port: 3000, healthPath: '/', memoryMb: 512, healthTimeout: 60 })

  const create = (e: FormEvent) => {
    e.preventDefault()
    run(async () => {
      const { id } = await api<{ id: number }>('/apps', 'POST', form)
      const deployment = await api<{ id: number }>(`/apps/${id}/deploy`, 'POST')
      navigate(`/deployments/${deployment.id}`)
    })
  }

  return (
    <div className="narrow">
      <PageHeader title="New application" meta="Choose a repository, then DEPLO builds and deploys it." />
      {github.data?.login ? (
        <section>
          <h2>Your GitHub repositories</h2>
          <RepoPicker
            onPick={(r) =>
              setForm({ ...form, repoUrl: r.clone_url, branch: r.default_branch, name: form.name || r.full_name.split('/')[1] })
            }
          />
        </section>
      ) : (
        github.data && (
          <p className="muted">
            Paste any public repository URL, or <Link to="/settings">connect GitHub</Link> to use private repositories.
          </p>
        )
      )}
      <form onSubmit={create}>
        <AppFields value={form} onChange={setForm} />
        <p className="muted">
          Building runs code from this repository on your server. Only deploy repositories you trust. Need environment variables first?
          Add them on the application page and deploy again.
        </p>
        <div className="actions">
          <button className="primary" disabled={busy}>{busy ? 'Creating…' : 'Create and deploy'}</button>
          <Link className="button" to="/apps">Cancel</Link>
        </div>
      </form>
    </div>
  )
}
