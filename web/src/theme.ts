import { useEffect, useState } from 'react'

export type Theme = 'system' | 'light' | 'dark'

const dark = window.matchMedia('(prefers-color-scheme: dark)')
const stored = () => (localStorage.getItem('deplo.theme') as Theme | null) ?? 'system'

export function applyTheme(theme: Theme = stored()) {
  document.documentElement.dataset.theme = theme === 'dark' || (theme === 'system' && dark.matches) ? 'dark' : 'light'
}

// Every control that shows the theme stays in step through this event.
export function useTheme() {
  const [theme, setTheme] = useState(stored)

  useEffect(() => {
    const changed = () => {
      setTheme(stored())
      applyTheme()
    }
    window.addEventListener('deplo:theme', changed)
    dark.addEventListener('change', changed)
    return () => {
      window.removeEventListener('deplo:theme', changed)
      dark.removeEventListener('change', changed)
    }
  }, [])

  const choose = (next: Theme) => {
    localStorage.setItem('deplo.theme', next)
    window.dispatchEvent(new Event('deplo:theme'))
  }
  return [theme, choose] as const
}
