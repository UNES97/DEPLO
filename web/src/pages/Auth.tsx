import { useState, type FormEvent } from 'react'
import { Eye, EyeOff, GitBranch, Globe, HeartPulse, Package } from 'lucide-react'
import { api, session } from '../api'
import { Logo } from '../components/icons'
import { Loaded, useAction, useData, useTitle } from '../ui'

const path = [
  { icon: GitBranch, title: 'Point at a repository', text: 'Any Git repository with a Dockerfile.' },
  { icon: Package, title: 'DEPLO builds it', text: 'Watch every line of the build as it happens.' },
  { icon: HeartPulse, title: 'It has to answer first', text: 'A failed release never replaces the running one.' },
  { icon: Globe, title: 'Traffic moves over', text: 'Your app keeps the same address, version after version.' },
]

export function Auth({ onSignedIn }: { onSignedIn: () => void }) {
  const setup = useData<{ needsSetup: boolean }>('/setup', 0)
  const { busy, run } = useAction()
  const [show, setShow] = useState(false)
  const [form, setForm] = useState({ email: '', password: '', setupToken: '' })
  useTitle(setup.data?.needsSetup ? 'Create account' : 'Sign in')
  const field = (name: keyof typeof form) => ({
    name,
    value: form[name],
    required: true,
    onChange: (e: { target: { value: string } }) => setForm({ ...form, [name]: e.target.value }),
  })

  return (
    <div className="auth">
      <section className="auth-story" aria-label="How DEPLO works">
        <span className="brand" translate="no"><Logo size={28} /> DEPLO</span>
        <h2>From a repository to a live address, on your own server.</h2>
        <ol className="story">
          {path.map((p) => (
            <li key={p.title}>
              <span><p.icon size={17} aria-hidden="true" /></span>
              <div>
                <strong>{p.title}</strong>
                <p>{p.text}</p>
              </div>
            </li>
          ))}
        </ol>
      </section>
      <main className="auth-form">
        <Loaded state={setup}>
          {({ needsSetup }) => {
            const submit = (e: FormEvent) => {
              e.preventDefault()
              run(async () => {
                const { token } = await api<{ token: string }>(needsSetup ? '/setup' : '/login', 'POST', form)
                session.set(token)
                onSignedIn()
              })
            }
            return (
              <form onSubmit={submit}>
                <h1>{needsSetup ? 'Create your account' : 'Welcome back'}</h1>
                <p className="muted">{needsSetup ? 'This is the only administrator account for this server.' : 'Sign in to manage your deployments.'}</p>
                <label className="field">
                  Email
                  <input type="email" autoComplete="username" spellCheck={false} autoFocus {...field('email')} />
                </label>
                <div className="field">
                  <label htmlFor="password">Password</label>
                  <span className="suffixed">
                    <input id="password" type={show ? 'text' : 'password'} autoComplete={needsSetup ? 'new-password' : 'current-password'}
                      minLength={needsSetup ? 10 : undefined} {...field('password')} />
                    <button type="button" className="icon-button" aria-label={show ? 'Hide password' : 'Show password'} onClick={() => setShow(!show)}>
                      {show ? <EyeOff size={15} aria-hidden="true" /> : <Eye size={15} aria-hidden="true" />}
                    </button>
                  </span>
                  {needsSetup && <small>At least 10 characters.</small>}
                </div>
                {needsSetup && (
                  <label className="field">
                    Setup token
                    <input className="mono" autoComplete="off" spellCheck={false} {...field('setupToken')} />
                    <small>Run <code>docker compose logs deplo</code> on the server to find it.</small>
                  </label>
                )}
                <button className="primary wide" disabled={busy}>
                  {busy ? 'Please wait…' : needsSetup ? 'Create account' : 'Sign in'}
                </button>
              </form>
            )
          }}
        </Loaded>
      </main>
    </div>
  )
}
