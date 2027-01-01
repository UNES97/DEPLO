// Every application and database has its own colour, used wherever it appears. Green, amber, red and blue
// are left to status, so a colour always says either "which one" or "how it is doing".
const hues = ['#6a4fd0', '#0b7490', '#b3386f', '#a2531c', '#4453b8', '#8c3f9e', '#55657f', '#7a6a12']

export type Kind = 'app' | 'database'

// Databases start half way round, so the first app and the first database differ.
export const colorOf = (kind: Kind, id: number) => hues[(id + (kind === 'database' ? 4 : 0)) % hues.length]

const initials = (name: string) => {
  const words = name.split(/[^a-zA-Z0-9]+/).filter(Boolean)
  return (words.length > 1 ? words[0][0] + words[1][0] : (words[0] ?? '?').slice(0, 2)).toUpperCase()
}

export function Avatar({ kind, id, name, size = 'medium' }: { kind: Kind; id: number; name: string; size?: 'small' | 'medium' | 'large' }) {
  return (
    <span className={`avatar size-${size}`} style={{ background: colorOf(kind, id) }} aria-hidden="true">
      {initials(name)}
    </span>
  )
}
