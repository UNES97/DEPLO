import { useEffect } from 'react'
import { useNavigate } from 'react-router'

export const shortcuts = [
  { keys: 'Ctrl K', label: 'Search and run actions' },
  { keys: '/', label: 'Open search' },
  { keys: 'N', label: 'New application' },
  { keys: 'G O', label: 'Go to Overview' },
  { keys: 'G A', label: 'Go to Applications' },
  { keys: 'G D', label: 'Go to Databases' },
  { keys: 'G V', label: 'Go to Activity' },
  { keys: 'G S', label: 'Go to Settings' },
]

const destinations: Record<string, string> = { o: '/', a: '/apps', d: '/databases', v: '/activity', s: '/settings' }

export function useShortcuts(togglePalette: () => void) {
  const navigate = useNavigate()

  useEffect(() => {
    let goAt = 0
    const onKey = (e: KeyboardEvent) => {
      const key = e.key.toLowerCase()
      if ((e.ctrlKey || e.metaKey) && key === 'k') {
        e.preventDefault()
        togglePalette()
        return
      }
      // Single keys must never interfere with typing or an open dialog.
      const typing = (e.target as HTMLElement).closest('input, textarea, select, [contenteditable]')
      if (e.ctrlKey || e.metaKey || e.altKey || typing || document.querySelector('dialog[open]')) return

      if (Date.now() - goAt < 1000 && destinations[key]) navigate(destinations[key])
      else if (key === 'n') navigate('/apps/new')
      else if (key === '/') {
        e.preventDefault()
        togglePalette()
      }
      goAt = key === 'g' ? Date.now() : 0
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [navigate, togglePalette])
}
