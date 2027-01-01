import { Link } from 'react-router'
import { Boxes, Database } from 'lucide-react'
import { useData } from '../ui'

export type Container = {
  name: string
  cpu: string
  memory: string
  appId: number
  databaseId: number
  owner: string
  service: string
}

export type Sample = { at: number; values: Record<string, { memory: number; cpu: number }> }

export type Resources = { cpus: number; memory: number; containers: Container[]; history: Sample[] }

// The last measurement, shown while a newly opened page waits for the next one.
let last: Resources | undefined

export function useResources() {
  const { data } = useData<Resources>('/resources', 10000)
  if (data) last = data
  return last
}

const units: Record<string, number> = { B: 1 / 1024 ** 2, KiB: 1 / 1024, MiB: 1, GiB: 1024 }

/** Converts a docker stats size such as "1.5GiB" to megabytes. */
function megabytes(size: string) {
  const match = /^([\d.]+)\s*([KMG]?i?B)$/.exec(size.trim())
  return match ? Number(match[1]) * (units[match[2]] ?? 0) : 0
}

const number = new Intl.NumberFormat('en', { maximumFractionDigits: 1 })

export const formatMemory = (mb: number) => (mb >= 1024 ? `${number.format(mb / 1024)}\u00a0GB` : `${number.format(mb)}\u00a0MB`)

export const used = (c: Container) => megabytes(c.memory.split('/')[0])
const limit = (c: Container) => megabytes(c.memory.split('/')[1] ?? '')
export const cpu = (c: Container) => parseFloat(c.cpu) || 0
export const total = (list: Container[], of: (c: Container) => number) => list.reduce((sum, c) => sum + of(c), 0)

/** Memory used by all the containers of one application, against their limits. */
export function Memory({ containers }: { containers: Container[] }) {
  if (!containers.length) return <span className="meter muted">—</span>
  const now = total(containers, used)
  const max = total(containers, limit)
  return (
    <span className="meter" title={`CPU ${number.format(total(containers, cpu))}%`}>
      <span>
        {formatMemory(now)} <small>of {formatMemory(max)}</small>
      </span>
      <meter min={0} max={100} high={85} value={max ? Math.min(100, (now / max) * 100) : 0} aria-label="Memory used" />
    </span>
  )
}

/** Containers ordered by the memory they use, with bars relative to the largest. */
export function ContainerUsage({ containers, name }: { containers: Container[]; name: (c: Container) => string }) {
  const sorted = [...containers].sort((a, b) => used(b) - used(a))
  const largest = sorted.length ? used(sorted[0]) : 0
  return (
    <ul className="container-usage">
      {sorted.map((c) => (
        <li key={c.name}>
          {c.databaseId ? <Database size={14} aria-hidden="true" /> : <Boxes size={14} aria-hidden="true" />}
          <Link className="truncate" to={c.databaseId ? `/databases/${c.databaseId}` : `/apps/${c.appId}`}>{name(c)}</Link>
          <span className="muted nowrap tabular">{number.format(cpu(c))}%</span>
          <span className="nowrap tabular">{formatMemory(used(c))}</span>
          <meter min={0} max={largest || 1} value={used(c)} aria-label={`Memory of ${name(c)}`} />
        </li>
      ))}
    </ul>
  )
}
