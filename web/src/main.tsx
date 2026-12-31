import { StrictMode, useCallback, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Link, Route, Routes, useLocation } from 'react-router'
import { CircleAlert, CircleCheck, X } from 'lucide-react'
import '@fontsource/raleway/400.css'
import '@fontsource/raleway/500.css'
import '@fontsource/raleway/600.css'
import '@fontsource/raleway/700.css'
import '@fontsource/jetbrains-mono/400.css'
import './styles.css'
import { api, session } from './api'
import { NotifyContext, useAction } from './ui'
import { Dock } from './components/dock'
import { Palette } from './components/palette'
import { Auth } from './pages/Auth'
import { Overview } from './pages/Overview'
import { Applications } from './pages/Applications'
import { NewApplication } from './pages/NewApplication'
import { Application } from './pages/Application'
import { DatabasePage, Databases } from './pages/Databases'
import { DeploymentPage } from './pages/Deployment'
import { Activity, Settings } from './pages/System'
import { applyTheme, useTheme, type Theme } from './theme'
import { useShortcuts } from './shortcuts'

const nextTheme: Record<Theme, Theme> = { system: 'light', light: 'dark', dark: 'system' }

function Shell() {
  const { run } = useAction()
  const { pathname } = useLocation()
  const [theme, setTheme] = useTheme()
  const [palette, setPalette] = useState(false)

  useEffect(() => {
    window.scrollTo(0, 0)
  }, [pathname])

  useShortcuts(useCallback(() => setPalette((open) => !open), []))

  return (
    <div className="shell">
      <a className="skip" href="#main">Skip to content</a>
      <main id="main">
        <Routes>
          <Route path="/" element={<Overview />} />
          <Route path="/apps" element={<Applications />} />
          <Route path="/apps/new" element={<NewApplication />} />
          <Route path="/apps/:id/:tab?" element={<Application />} />
          <Route path="/databases" element={<Databases />} />
          <Route path="/databases/:id" element={<DatabasePage />} />
          <Route path="/deployments/:id" element={<DeploymentPage />} />
          <Route path="/activity" element={<Activity />} />
          <Route path="/settings" element={<Settings />} />
          <Route path="*" element={<p>Page not found. <Link to="/">Go to the overview</Link></p>} />
        </Routes>
      </main>
      <Dock
        onSearch={() => setPalette(true)}
        onSignOut={() => run(async () => { await api('/logout', 'POST'); session.clear() })}
      />
      <Palette open={palette} onClose={() => setPalette(false)} onToggleTheme={() => setTheme(nextTheme[theme])} />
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
          <div className={toast.failed ? 'toast tone-bad' : 'toast tone-ok'}>
            {toast.failed ? <CircleAlert size={18} aria-hidden="true" /> : <CircleCheck size={18} aria-hidden="true" />}
            <span>{toast.message}</span>
            <button className="icon-button" aria-label="Dismiss" onClick={() => setToast(undefined)}>
              <X size={15} aria-hidden="true" />
            </button>
          </div>
        )}
      </div>
    </NotifyContext.Provider>
  )
}

applyTheme()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <BrowserRouter>
      <Root />
    </BrowserRouter>
  </StrictMode>,
)
