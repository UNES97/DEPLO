import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router'
import { ArrowRight, Check, Globe, Lock, Rocket, Search, ShieldAlert } from 'lucide-react'
import { api, type AppSettings } from '../api'
import { AdvancedFields, defaults, EnvEditor, PortField, toEnv, type Variable } from '../components/forms'
import { GitHubIcon, repoName, RepoIcon } from '../components/icons'
import { Loaded, PageHeader, useAction, useData, useTitle } from '../ui'

type Repo = { full_name: string; clone_url: string; default_branch: string; private: boolean }

// Mirrors the server's rule for turning a name into an address.
const slug = (name: string) => name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 40).replace(/-+$/, '')

function RepoPicker({ selected, onPick }: { selected: string; onPick: (r: Repo) => void }) {
  const state = useData<Repo[]>('/github/repos', 0)
  const [query, setQuery] = useState('')
  return (
    <Loaded state={state}>
      {(repos) => {
        const matches = repos.filter((r) => r.full_name.toLowerCase().includes(query.toLowerCase()))
        return (
          <div className="picker">
            <label className="search-field">
              <Search size={15} aria-hidden="true" />
              <input aria-label="Search your repositories" placeholder="Search your repositories…" value={query} onChange={(e) => setQuery(e.target.value)} />
            </label>
            <ul>
              {matches.map((r) => (
                <li key={r.full_name}>
                  <button type="button" aria-pressed={selected === r.clone_url} onClick={() => onPick(r)}>
                    <GitHubIcon />
                    <span className="truncate grow">{r.full_name}</span>
                    {r.private && <span className="tag"><Lock size={11} aria-hidden="true" /> Private</span>}
                    {selected === r.clone_url && <Check size={15} aria-hidden="true" />}
                  </button>
                </li>
              ))}
              {!matches.length && <li className="picker-none">No repositories match.</li>}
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
  const server = useData<{ appUrl: string }>('/overview', 0)
  const [form, setForm] = useState<AppSettings>(defaults)
  const [env, setEnv] = useState<Variable[]>([])
  const [named, setNamed] = useState(false)
  useTitle('New application')

  const ready = /^https:\/\/[^/]+\/.+/.test(form.repoUrl)
  const address = server.data?.appUrl.replace('{slug}', slug(form.name) || 'your-app')

  const pick = (repoUrl: string, branch = form.branch) => {
    const suggestion = repoName(repoUrl).split('/').pop() ?? ''
    setForm({ ...form, repoUrl, branch, name: named ? form.name : suggestion })
  }

  const create = (e: FormEvent) => {
    e.preventDefault()
    run(async () => {
      const variables = toEnv(env)
      const { id } = await api<{ id: number }>('/apps', 'POST', form)
      try {
        if (Object.keys(variables).length) await api(`/apps/${id}/env`, 'PUT', variables)
        const deployment = await api<{ id: number }>(`/apps/${id}/deploy`, 'POST')
        navigate(`/deployments/${deployment.id}`)
      } catch (error) {
        // The application exists now, so continue there instead of creating it twice.
        navigate(`/apps/${id}/environment`)
        throw error
      }
    })
  }

  return (
    <>
      <PageHeader title="New application" meta="Choose a repository, check the settings, and deploy." />
      <form onSubmit={create} className="split">
        <div>
          <section className="panel step">
            <h2><span className={ready ? 'step-mark done' : 'step-mark'}>{ready ? <Check size={14} aria-label="Done" /> : 1}</span> Repository</h2>
            {github.data?.login && <RepoPicker selected={form.repoUrl} onPick={(r) => pick(r.clone_url, r.default_branch)} />}
            <label className="field">
              {github.data?.login ? 'Or paste a repository URL' : 'Repository URL'}
              <span className="prefixed">
                <RepoIcon url={form.repoUrl} />
                <input name="repoUrl" type="url" inputMode="url" required autoComplete="off" spellCheck={false}
                  placeholder="https://github.com/owner/repository…" value={form.repoUrl} onChange={(e) => pick(e.target.value)} />
              </span>
            </label>
            {github.data && !github.data.login && (
              <Link to="/settings" className="connect-hint">
                <GitHubIcon size={20} />
                <span className="grow">
                  <strong>Connect GitHub</strong>
                  <small>Pick from your repositories, including private ones.</small>
                </span>
                <ArrowRight size={16} aria-hidden="true" />
              </Link>
            )}
          </section>

          {ready && (
            <>
              <section className="panel step">
                <h2><span className="step-mark">2</span> Configure</h2>
                <label className="field">
                  Name
                  <input name="name" required maxLength={60} autoComplete="off" value={form.name}
                    onChange={(e) => { setNamed(true); setForm({ ...form, name: e.target.value }) }} />
                </label>
                <PortField value={form} onChange={setForm} />
                <AdvancedFields value={form} onChange={setForm} />
              </section>
              <section className="panel step">
                <h2><span className="step-mark">3</span> Environment variables <small>Optional</small></h2>
                <EnvEditor rows={env} onChange={setEnv} />
              </section>
            </>
          )}
        </div>

        <aside className="summary" aria-label="Summary">
          <h2>Your deployment</h2>
          <dl>
            <dt><RepoIcon url={form.repoUrl} /> Source</dt>
            <dd>{ready ? repoName(form.repoUrl) : <span className="muted">Choose a repository</span>}</dd>
            <dt><Globe size={15} aria-hidden="true" /> Address</dt>
            <dd className="mono">{address}</dd>
          </dl>
          <button className="primary wide" disabled={busy || !ready}>
            <Rocket size={16} aria-hidden="true" /> {busy ? 'Creating…' : 'Create and deploy'}
          </button>
          <p className="notice">
            <ShieldAlert size={15} aria-hidden="true" />
            Building runs code from this repository on your server. Only deploy code you trust.
          </p>
        </aside>
      </form>
    </>
  )
}
