import { Link } from 'react-router'
import { Check, ExternalLink, GitPullRequest, Globe, TriangleAlert } from 'lucide-react'
import type { App, AppSettings } from '../api'
import { CopyButton, Loaded, StatusBadge, Toggle, useData } from '../ui'

type Domain = { domain: string; publicIp: string; https: boolean; addresses: string[]; state: 'none' | 'unresolved' | 'unverified' | 'elsewhere' | 'ok' }

function DomainStatus({ app }: { app: App }) {
  const state = useData<Domain>(`/apps/${app.id}/domain`, 15000)
  return (
    <Loaded state={state}>
      {(d) => {
        const ok = d.state === 'ok'
        return (
          <div className={`callout ${ok ? 'tone-ok' : 'tone-warn'}`} role="status">
            {ok ? <Check size={17} aria-hidden="true" /> : <TriangleAlert size={17} aria-hidden="true" />}
            <div className="grow">
              <strong>
                {ok ? 'DNS points to this server'
                  : d.state === 'unresolved' ? 'No DNS record found yet'
                  : d.state === 'elsewhere' ? `DNS points to ${d.addresses.join(', ')}`
                  : `Resolves to ${d.addresses.join(', ')}`}
              </strong>
              {!ok && (
                <p>
                  At your DNS provider, add an <strong>A record</strong> for <code>{d.domain}</code> with the value{' '}
                  <code>{d.publicIp || 'your server’s public IP'}</code>. This page checks again every few seconds.
                </p>
              )}
              <p className="muted">
                {d.https ? 'A certificate is issued on the first visit.' : 'HTTPS is off. Start DEPLO with compose.https.yaml to turn it on.'}
              </p>
            </div>
          </div>
        )
      }}
    </Loaded>
  )
}

export function DomainFields({ app, value, onChange }: { app: App; value: AppSettings; onChange: (v: AppSettings) => void }) {
  return (
    <>
      <label className="field">
        Custom domain
        <span className="prefixed">
          <Globe size={16} aria-hidden="true" />
          <input name="domain" autoComplete="off" spellCheck={false} placeholder="app.example.com" value={value.domain}
            onChange={(e) => onChange({ ...value, domain: e.target.value })} />
        </span>
        <small>Leave empty to use only the built-in address.</small>
      </label>
      {app.domain && app.domain === value.domain && <DomainStatus app={app} />}
    </>
  )
}

function Webhook({ app }: { app: App }) {
  const state = useData<{ path: string; secret: string }>(`/apps/${app.id}/webhook`, 0)
  const repo = app.repoUrl.replace(/\.git$|\/$/g, '')
  return (
    <Loaded state={state}>
      {(hook) => {
        const url = window.location.origin + hook.path
        const local = ['localhost', '127.0.0.1'].includes(window.location.hostname)
        return (
          <div className="webhook">
            <ol className="instructions">
              <li>
                <a href={`${repo}/settings/hooks/new`} target="_blank" rel="noreferrer">
                  Add a webhook on GitHub <ExternalLink size={13} aria-hidden="true" />
                </a>
              </li>
              <li>Paste the two values below and choose content type <code>application/json</code>.</li>
              <li>Select the <strong>push</strong> event{app.previews && <> and the <strong>pull requests</strong> event</>}.</li>
            </ol>
            {[['Payload URL', url], ['Secret', hook.secret]].map(([label, text]) => (
              <div className="field" key={label}>
                {label}
                <span className="suffixed">
                  <input className="mono" aria-label={label} readOnly type={label === 'Secret' ? 'password' : 'text'} value={text} />
                  <CopyButton text={text} label={`Copy ${label.toLowerCase()}`} />
                </span>
              </div>
            ))}
            {local && (
              <div className="callout tone-warn">
                <TriangleAlert size={17} aria-hidden="true" />
                <p className="grow">GitHub cannot reach <code>{window.location.hostname}</code>. This works once DEPLO runs on a public domain.</p>
              </div>
            )}
          </div>
        )
      }}
    </Loaded>
  )
}

export function PushFields({ app, value, onChange }: { app: App; value: AppSettings; onChange: (v: AppSettings) => void }) {
  return (
    <>
      <Toggle label="Deploy on push" help="A push to this branch builds and releases it." checked={value.autoDeploy}
        onChange={(autoDeploy) => onChange({ ...value, autoDeploy })} />
      <Toggle label="Pull request previews" help="Each pull request from this repository gets its own temporary address. Forks are never built."
        checked={value.previews} onChange={(previews) => onChange({ ...value, previews })} />
      {value.previews && (
        <Toggle label="Give previews the same environment variables" help="Previews can then reach the same databases and services as the live app."
          checked={value.previewEnv} onChange={(previewEnv) => onChange({ ...value, previewEnv })} />
      )}
      {(app.autoDeploy || app.previews) && <Webhook app={app} />}
      {!(app.autoDeploy || app.previews) && (value.autoDeploy || value.previews) && (
        <p className="note">Save to see the webhook details for GitHub.</p>
      )}
    </>
  )
}

export function Previews({ items }: { items: App[] }) {
  if (!items.length) return null
  return (
    <section aria-labelledby="previews-title">
      <div className="section-head"><h2 id="previews-title">Pull request previews</h2></div>
      <ul className="rows">
        {items.map((p) => (
          <li key={p.id}>
            <GitPullRequest size={18} aria-hidden="true" />
            <div className="app-name grow">
              <Link to={`/apps/${p.id}`} className="title">Pull request #{p.previewPr}</Link>
              <span className="muted truncate">{p.branch}</span>
            </div>
            <StatusBadge status={p.status} />
            {p.current && <a className="button small" href={p.url} target="_blank" rel="noreferrer"><ExternalLink size={13} aria-hidden="true" /> Visit</a>}
          </li>
        ))}
      </ul>
    </section>
  )
}
