import { useState, type FormEvent } from 'react'
import { Bell, CircleCheck, Send } from 'lucide-react'
import { api } from '../api'
import { Loaded, Toggle, useAction, useData } from '../ui'

export function Notifications() {
  const state = useData<{ host: string; successes: boolean }>('/notifications', 0)
  return (
    <section className="panel">
      <Loaded state={state}>{(n) => <Form key={n.host} {...n} reload={state.reload} />}</Loaded>
    </section>
  )
}

function Form({ host, successes, reload }: { host: string; successes: boolean; reload: () => void }) {
  const { busy, run } = useAction()
  const [url, setUrl] = useState('')
  const [all, setAll] = useState(successes)

  const save = (e: FormEvent) => {
    e.preventDefault()
    run(async () => {
      await api('/notifications', 'PUT', { url, successes: all })
      setUrl('')
      await reload()
    }, 'Notifications saved.')
  }

  return (
    <form onSubmit={save}>
      <div className="integration">
        <span className="tile large"><Bell size={22} aria-hidden="true" /></span>
        <div className="grow">
          <h2>Notifications</h2>
          {host ? (
            <span className="badge tone-ok"><CircleCheck size={14} aria-hidden="true" /> Sending to {host}</span>
          ) : (
            <span className="muted">Hear about failed deployments and backups, with the last log lines.</span>
          )}
        </div>
      </div>
      <div className="integration-form">
        <label className="field">
          {host ? 'Replace the destination' : 'Destination'}
          <input className="mono" type="password" autoComplete="off" spellCheck={false} required={!host} value={url}
            placeholder="https://hooks.slack.com/services/…" onChange={(e) => setUrl(e.target.value)} />
          <small>
            A Slack or Discord webhook, a Telegram <code>sendMessage?chat_id=…</code> URL, or email as{' '}
            <code>smtp://user:password@host:587?to=you@example.com</code>.
          </small>
        </label>
        <Toggle label="Also tell me when a deployment succeeds" checked={all} onChange={setAll} />
        <div className="actions">
          <button className="primary" disabled={busy || (!url && all === successes)}>Save</button>
          {host && (
            <>
              <button type="button" disabled={busy} onClick={() => run(() => api('/notifications/test', 'POST'), 'Test message sent.')}>
                <Send size={14} aria-hidden="true" /> Send a test
              </button>
              <button type="button" disabled={busy} onClick={() => run(async () => { await api('/notifications', 'DELETE'); await reload() }, 'Notifications off.')}>
                Turn off
              </button>
            </>
          )}
        </div>
      </div>
    </form>
  )
}
