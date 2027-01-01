import { useState, type FormEvent } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { ArrowRight, Check, GitBranch, Globe, LayoutGrid, Lock, Package, Rocket, Search, ShieldAlert } from 'lucide-react'
import { siDocker } from 'simple-icons'
import { api, type AppSettings, type Plan } from '../api'
import { AdvancedFields, defaults, EnvEditor, PortField, StorageFields, toEnv, toRows, type Variable } from '../components/forms'
import { BrandIcon, GitHubIcon, repoName, RepoIcon, sourceName } from '../components/icons'
import { ComposeChoice, createDatabaseFor, PlanSummary, useInspection } from '../components/setup'
import { services, type Service } from '../services'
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

const sources = {
  git: { label: 'Git repository', icon: GitBranch, step: 'Repository', empty: 'Choose a repository' },
  image: { label: 'Docker image', icon: Package, step: 'Image', empty: 'Enter an image' },
  service: { label: 'One-click service', icon: LayoutGrid, step: 'Service', empty: 'Choose a service' },
}

export function NewApplication() {
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const { busy, run } = useAction()
  const github = useData<{ login: string }>('/github', 0)
  const server = useData<{ appUrl: string }>('/overview', 0)
  const [form, setForm] = useState<AppSettings>(defaults)
  const [env, setEnv] = useState<Variable[]>([])
  const [named, setNamed] = useState(false)
  const [database, setDatabase] = useState(true)
  const [progress, setProgress] = useState('')
  useTitle('New application')

  // Settings and suggested variables for the chosen way of running the repository.
  const applyPlan = (p: Plan, compose: boolean) => {
    const stack = compose ? p.compose : null
    setForm((f) => ({
      ...f,
      composeFile: stack?.file ?? '',
      service: stack?.service ?? '',
      port: stack?.port ?? p.port,
      memoryMb: stack ? 1024 : p.memoryMb,
      healthPath: p.healthPath,
      healthTimeout: stack ? 180 : p.healthTimeout,
      volumes: stack ? [] : f.volumes,
    }))
    // Names the code reads are offered as empty rows; anything already typed is kept.
    setEnv((rows) => {
      const typed = rows.filter((r) => r.value)
      const wanted = (stack?.env ?? p.env).filter((e) => !e.optional && !typed.some((r) => r.key === e.name))
      return [...typed, ...wanted.map((e) => ({ key: e.name, value: '' }))]
    })
  }
  const inspection = useInspection(form.image ? '' : form.repoUrl, form.branch, (plan) => {
    if (!plan.supported) return
    applyPlan(plan, !!plan.compose?.recommended)
    setDatabase(true)
  })
  const plan = inspection.plan
  const compose = form.composeFile !== ''

  const sourceKey = (params.get('source') ?? 'git') as keyof typeof sources
  const isImage = sourceKey !== 'git'
  const ready = isImage ? form.image.trim() !== '' : /^https:\/\/[^/]+\/.+/.test(form.repoUrl)
  const address = server.data?.appUrl.replace('{slug}', slug(form.name) || 'your-app')

  const pick = (repoUrl: string, branch = form.branch) => {
    const suggestion = repoName(repoUrl).split('/').pop() ?? ''
    setForm({ ...form, repoUrl, branch, composeFile: '', service: '', name: named ? form.name : suggestion })
  }
  const pickImage = (image: string) => {
    const suggestion = image.split('/').pop()?.split(/[:@]/)[0] ?? ''
    setForm({ ...form, image, name: named ? form.name : suggestion })
  }
  const pickService = (s: Service) => {
    setForm({ ...defaults, image: s.image, port: s.port, volumes: s.volumes, name: s.name, healthTimeout: 180, memoryMb: s.memoryMb ?? defaults.memoryMb })
    setEnv(toRows(s.env ?? {}))
    setNamed(true)
  }
  const choose = (key: string) => {
    setParams(key === 'git' ? {} : { source: key }, { replace: true })
    setForm(defaults)
    setEnv([])
    setNamed(false)
  }

  const create = (e: FormEvent) => {
    e.preventDefault()
    run(async () => {
      // Empty rows are suggestions that were not filled in.
      let variables = toEnv(env.filter((r) => r.value !== ''))
      if (plan?.database && database && !isImage && !compose) {
        setProgress('Creating the database…')
        const values = await createDatabaseFor(form.name, plan.database, plan.env.map((h) => h.name))
        variables = { ...values, ...variables }
      }
      setProgress('Creating…')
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
      <PageHeader title="New application" meta="Pick a source, check the settings, and deploy.">
        <div className="segmented" role="group" aria-label="Source">
          {Object.entries(sources).map(([key, s]) => (
            <button type="button" key={key} aria-pressed={sourceKey === key} onClick={() => choose(key)}>
              <s.icon size={15} aria-hidden="true" /> {s.label}
            </button>
          ))}
        </div>
      </PageHeader>
      <form onSubmit={create} className="split">
        <div>
          <section className="panel step">
            <h2><span className={ready ? 'step-mark done' : 'step-mark'}>{ready ? <Check size={14} aria-label="Done" /> : 1}</span> {sources[sourceKey].step}</h2>
            {sourceKey === 'service' && (
              <ul className="service-grid">
                {services.map((s) => (
                  <li key={s.id}>
                    <button type="button" aria-pressed={form.image === s.image} onClick={() => pickService(s)}>
                      <strong>{s.name}</strong>
                      <small>{s.about}</small>
                    </button>
                  </li>
                ))}
              </ul>
            )}
            {sourceKey === 'image' && (
              <label className="field">
                Image
                <span className="prefixed">
                  <BrandIcon path={siDocker.path} />
                  <input name="image" required autoComplete="off" spellCheck={false} placeholder="nginx:alpine or ghcr.io/owner/app:1.0…"
                    value={form.image} onChange={(e) => pickImage(e.target.value)} />
                </span>
                <small>From Docker Hub or any public registry.</small>
              </label>
            )}
            {sourceKey === 'git' && (
              <>
                {github.data?.login && <RepoPicker selected={form.repoUrl} onPick={(r) => pick(r.clone_url, r.default_branch)} />}
                <label className="field">
                  {github.data?.login ? 'Or paste a repository URL' : 'Repository URL'}
                  <span className="prefixed">
                    <RepoIcon url={form.repoUrl} />
                    <input name="repoUrl" type="url" inputMode="url" required autoComplete="off" spellCheck={false}
                      placeholder="https://github.com/owner/repository…" value={form.repoUrl} onChange={(e) => pick(e.target.value)} />
                  </span>
                </label>
                <PlanSummary {...inspection} compose={compose} database={database} onDatabase={setDatabase} />
                {plan && (
                  <ComposeChoice plan={plan} compose={compose} service={form.service}
                    onCompose={(on) => applyPlan(plan, on)}
                    onService={(service, port) => setForm((f) => ({ ...f, service, port: port || f.port }))} />
                )}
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
              </>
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
                {!compose && (
                  <div className="field">
                    <strong>Storage</strong>
                    <StorageFields value={form} onChange={setForm} />
                  </div>
                )}
                <AdvancedFields value={form} onChange={setForm} git={!isImage} services={plan?.compose?.services.map((s) => s.name)} />
              </section>
              <section className="panel step">
                <h2><span className="step-mark">3</span> Environment variables <small>Optional</small></h2>
                <EnvEditor rows={env} onChange={setEnv} />
                {!isImage && !compose && plan && plan.env.some((e) => e.optional) && (
                  <details className="optional-env">
                    <summary>{plan.env.filter((e) => e.optional).length} more have defaults in the code and can be left out</summary>
                    <p className="mono">{plan.env.filter((e) => e.optional).map((e) => e.name).join(', ')}</p>
                  </details>
                )}
              </section>
            </>
          )}
        </div>

        <aside className="summary" aria-label="Summary">
          <h2>Your deployment</h2>
          <dl>
            <dt><RepoIcon url={form.repoUrl} image={form.image} /> Source</dt>
            <dd>{ready ? sourceName(form) : <span className="muted">{sources[sourceKey].empty}</span>}</dd>
            <dt><Globe size={15} aria-hidden="true" /> Address</dt>
            <dd className="mono">{address}</dd>
          </dl>
          <button className="primary wide" disabled={busy || !ready}>
            <Rocket size={16} aria-hidden="true" /> {busy ? progress || 'Creating…' : 'Create and deploy'}
          </button>
          <p className="notice">
            <ShieldAlert size={15} aria-hidden="true" />
            {isImage ? 'This runs a public image on your server. Only use images you trust.'
              : 'Building runs code from this repository on your server. Only deploy code you trust.'}
          </p>
        </aside>
      </form>
    </>
  )
}
