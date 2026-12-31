import { useState, type FormEvent } from 'react'
import { api, session } from '../api'
import { Loaded, useAction, useData } from '../ui'

export function Auth({ onSignedIn }: { onSignedIn: () => void }) {
  const setup = useData<{ needsSetup: boolean }>('/setup', 0)
  const { busy, run } = useAction()
  const [form, setForm] = useState({ email: '', password: '', setupToken: '' })
  const field = (name: keyof typeof form) => ({
    value: form[name],
    required: true,
    onChange: (e: { target: { value: string } }) => setForm({ ...form, [name]: e.target.value }),
  })

  return (
    <main className="auth">
      <span className="brand">DEPLO</span>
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
              <h1>{needsSetup ? 'Create your account' : 'Sign in'}</h1>
              {needsSetup && <p className="muted">This is the only administrator account for this server.</p>}
              <label>
                Email
                <input type="email" autoComplete="username" autoFocus {...field('email')} />
              </label>
              <label>
                Password
                <input
                  type="password"
                  autoComplete={needsSetup ? 'new-password' : 'current-password'}
                  minLength={needsSetup ? 10 : undefined}
                  {...field('password')}
                />
                {needsSetup && <small>At least 10 characters.</small>}
              </label>
              {needsSetup && (
                <label>
                  Setup token
                  <input autoComplete="off" {...field('setupToken')} />
                  <small>Printed in the DEPLO server log at startup. It proves you control this server.</small>
                </label>
              )}
              <button className="primary" disabled={busy}>
                {busy ? 'Please wait…' : needsSetup ? 'Create account' : 'Sign in'}
              </button>
            </form>
          )
        }}
      </Loaded>
    </main>
  )
}
