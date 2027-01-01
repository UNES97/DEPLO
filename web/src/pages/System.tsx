import { useState, type FormEvent } from 'react'
import { useSearchParams } from 'react-router'
import { CircleCheck, ExternalLink, LogOut, Monitor, Moon, Sun } from 'lucide-react'
import { api, session, type Event } from '../api'
import { ActivityFeed } from '../components/apps'
import { GitHubIcon } from '../components/icons'
import { Notifications } from '../components/notifications'
import { BackupStorage } from '../components/storage'
import { shortcuts } from '../shortcuts'
import { useTheme } from '../theme'
import { Loaded, PageHeader, useAction, useData, useTitle } from '../ui'

const activityFilters = {
  all: { label: 'All', test: () => true },
  deployments: { label: 'Deployments', test: (e: Event) => /^(Deployment|Rollback)/.test(e.message) },
  failures: { label: 'Failures', test: (e: Event) => e.message.includes('failed') },
  changes: { label: 'Changes', test: (e: Event) => !/^(Deployment|Rollback)/.test(e.message) },
}

export function Activity() {
  const state = useData<Event[]>('/activity', 5000)
  const [params, setParams] = useSearchParams()
  const filter = (params.get('show') ?? 'all') as keyof typeof activityFilters
  const active = activityFilters[filter] ?? activityFilters.all
  useTitle('Activity')
  return (
    <>
      <PageHeader title="Activity" meta="The latest 200 events on this server.">
        <div className="segmented" role="group" aria-label="Filter">
          {Object.entries(activityFilters).map(([key, f]) => (
            <button key={key} aria-pressed={filter === key} onClick={() => setParams(key === 'all' ? {} : { show: key }, { replace: true })}>
              {f.label}
            </button>
          ))}
        </div>
      </PageHeader>
      <Loaded state={state}>{(events) => <ActivityFeed events={events.filter(active.test)} />}</Loaded>
    </>
  )
}

const themes = [
  { value: 'system', label: 'System', icon: Monitor },
  { value: 'light', label: 'Light', icon: Sun },
  { value: 'dark', label: 'Dark', icon: Moon },
] as const

export function Settings() {
  const state = useData<{ login: string }>('/github', 0)
  const { busy, run } = useAction()
  const [token, setToken] = useState('')
  const [theme, setTheme] = useTheme()
  useTitle('Settings')

  const connect = (e: FormEvent) => {
    e.preventDefault()
    run(async () => {
      await api('/github', 'PUT', { token })
      setToken('')
      await state.reload()
    }, 'GitHub connected.')
  }
  const disconnect = () =>
    run(async () => {
      await api('/github', 'DELETE')
      await state.reload()
    }, 'GitHub disconnected.')

  return (
    <>
      <PageHeader title="Settings" />
      <div className="card-columns">
      <section className="panel">
        <Loaded state={state}>
          {({ login }) => (
            <>
              <div className="integration">
                <span className="tile large github"><GitHubIcon size={26} /></span>
                <div className="grow">
                  <h2>GitHub</h2>
                  {login ? (
                    <span className="badge tone-ok"><CircleCheck size={14} aria-hidden="true" /> Connected as {login}</span>
                  ) : (
                    <span className="muted">Deploy private repositories and pick them from a list.</span>
                  )}
                </div>
                {login && <button disabled={busy} onClick={disconnect}>Disconnect</button>}
              </div>
              {!login && (
                <form onSubmit={connect}>
                  <ol className="instructions">
                    <li>
                      <a href="https://github.com/settings/personal-access-tokens/new" target="_blank" rel="noreferrer">
                        Create a fine-grained token <ExternalLink size={13} aria-hidden="true" />
                      </a>
                    </li>
                    <li>Select only the repositories you want to deploy.</li>
                    <li>
                      Grant <strong>Contents: read</strong> to clone the code and <strong>Metadata: read</strong> to list repositories.
                    </li>
                  </ol>
                  <label className="field">
                    Token
                    <input className="mono" type="password" autoComplete="off" spellCheck={false} required placeholder="github_pat_…"
                      value={token} onChange={(e) => setToken(e.target.value)} />
                    <small>Stored encrypted. It is never shown again.</small>
                  </label>
                  <button className="primary" disabled={busy}><GitHubIcon size={15} /> {busy ? 'Checking…' : 'Connect GitHub'}</button>
                </form>
              )}
            </>
          )}
        </Loaded>
      </section>
      <Notifications />
      <BackupStorage />
      <section className="panel">
        <h2>Appearance</h2>
        <div className="segmented" role="group" aria-label="Theme">
          {themes.map((t) => (
            <button key={t.value} aria-pressed={theme === t.value} onClick={() => setTheme(t.value)}>
              <t.icon size={15} aria-hidden="true" /> {t.label}
            </button>
          ))}
        </div>
      </section>
      <section className="panel">
        <h2>Keyboard shortcuts</h2>
        <dl className="shortcuts">
          {shortcuts.map((s) => (
            <div key={s.keys}>
              <dt>{s.label}</dt>
              <dd>{s.keys.split(' ').map((k) => <kbd key={k}>{k}</kbd>)}</dd>
            </div>
          ))}
        </dl>
      </section>
      <section className="panel signed-in-actions">
        <div>
          <h2>Session</h2>
          <p className="muted">Sign out of DEPLO on this device.</p>
        </div>
        <button disabled={busy} onClick={() => run(async () => { await api('/logout', 'POST'); session.clear() })}>
          <LogOut size={15} aria-hidden="true" /> Sign out
        </button>
      </section>
      </div>
    </>
  )
}
