import { StrictMode, useCallback, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Link, NavLink, Route, Routes, useLocation } from 'react-router'
import '@fontsource/raleway/400.css'
import '@fontsource/raleway/500.css'
import '@fontsource/raleway/600.css'
import '@fontsource/jetbrains-mono/400.css'
import './styles.css'
import { api, session } from './api'
import { NotifyContext, useAction } from './ui'
import { Auth } from './pages/Auth'
import { Overview } from './pages/Overview'
import { Applications, NewApplication } from './pages/Applications'
import { Application } from './pages/Application'
import { DeploymentPage } from './pages/Deployment'
import { Activity, Settings } from './pages/System'

function Shell() {
  const { run } = useAction()
  const { pathname } = useLocation()
  useEffect(() => {
    window.scrollTo(0, 0)
  }, [pathname])

  return (
    <div className="shell">
      <a className="skip" href="#main">Skip to content</a>
      <nav aria-label="Main">
        <Link to="/" className="brand">DEPLO</Link>
        <NavLink to="/" end>Overview</NavLink>
        <NavLink to="/apps" className={({ isActive }) => (isActive || pathname.startsWith('/deployments') ? 'active' : '')}>
          Applications
        </NavLink>
        <NavLink to="/activity">Activity</NavLink>
        <NavLink to="/settings">Settings</NavLink>
        <button
          className="link sign-out"
          onClick={() => run(async () => { await api('/logout', 'POST'); session.clear() })}
        >
          Sign out
        </button>
      </nav>
      <main id="main">
        <Routes>
          <Route path="/" element={<Overview />} />
          <Route path="/apps" element={<Applications />} />
          <Route path="/apps/new" element={<NewApplication />} />
          <Route path="/apps/:id/:tab?" element={<Application />} />
          <Route path="/deployments/:id" element={<DeploymentPage />} />
          <Route path="/activity" element={<Activity />} />
          <Route path="/settings" element={<Settings />} />
          <Route path="*" element={<p>Page not found. <Link to="/">Go to the overview</Link></p>} />
        </Routes>
      </main>
    </div>
  )
}

function Root() {
  const [signedIn, setSignedIn] = useState(Boolean(session.get()))
  const [toast, setToast] = useState<{ message: string; failed?: boolean }>()
  const notify = useCallback((message: string, failed?: boolean) => setToast({ message, failed }), [])

  useEffect(() => {
    const signedOut = () => setSignedIn(false)
    window.addEventListener('deplo:signed-out', signedOut)
    return () => window.removeEventListener('deplo:signed-out', signedOut)
  }, [])

  // Failures stay until dismissed so the message can be read and acted on.
  useEffect(() => {
    if (!toast || toast.failed) return
    const timer = setTimeout(() => setToast(undefined), 4000)
    return () => clearTimeout(timer)
  }, [toast])

  return (
    <NotifyContext.Provider value={notify}>
      {signedIn ? <Shell /> : <Auth onSignedIn={() => setSignedIn(true)} />}
      <div role="status" aria-live="polite">
        {toast && (
          <div className={toast.failed ? 'toast failed' : 'toast'}>
            <span>{toast.message}</span>
            <button className="link" onClick={() => setToast(undefined)}>Dismiss</button>
          </div>
        )}
      </div>
    </NotifyContext.Provider>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <BrowserRouter>
      <Root />
    </BrowserRouter>
  </StrictMode>,
)
