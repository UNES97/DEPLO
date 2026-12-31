import { useState, type FormEvent } from 'react'
import { Link } from 'react-router'
import { api, type Event } from '../api'
import { Empty, Loaded, PageHeader, Time, useAction, useData } from '../ui'

export function ActivityList({ events }: { events: Event[] }) {
  if (!events.length) return <Empty title="Nothing has happened yet" />
  return (
    <ul className="activity">
      {events.map((e) => (
        <li key={e.id}>
          <span>
            {e.appId ? <Link to={`/apps/${e.appId}`}>{e.appName}</Link> : e.appName} {e.message}
          </span>
          <span className="muted"><Time at={e.at} /></span>
        </li>
      ))}
    </ul>
  )
}

export function Activity() {
  const state = useData<Event[]>('/activity', 5000)
  return (
    <>
      <PageHeader title="Activity" meta="The latest 200 events on this server." />
      <Loaded state={state}>{(events) => <ActivityList events={events} />}</Loaded>
    </>
  )
}

export function Settings() {
  const state = useData<{ login: string }>('/github', 0)
  const { busy, run } = useAction()
  const [token, setToken] = useState('')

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
    <div className="narrow">
      <PageHeader title="Settings" />
      <section>
        <h2>GitHub</h2>
        <Loaded state={state}>
          {({ login }) =>
            login ? (
              <>
                <p>Connected as <strong>{login}</strong>.</p>
                <button disabled={busy} onClick={disconnect}>Disconnect</button>
              </>
            ) : (
              <form onSubmit={connect}>
                <p>
                  <a href="https://github.com/settings/personal-access-tokens/new" target="_blank" rel="noreferrer">
                    Create a fine-grained token
                  </a>{' '}
                  for only the repositories you deploy, with these permissions:
                </p>
                <ul>
                  <li><strong>Contents: read</strong>, to clone the source code.</li>
                  <li><strong>Metadata: read</strong>, to list repositories.</li>
                </ul>
                <label>
                  Token
                  <input type="password" autoComplete="off" required value={token} onChange={(e) => setToken(e.target.value)} />
                  <small>Stored encrypted. It is never shown again.</small>
                </label>
                <button className="primary" disabled={busy}>{busy ? 'Checking…' : 'Connect GitHub'}</button>
              </form>
            )
          }
        </Loaded>
      </section>
    </div>
  )
}
