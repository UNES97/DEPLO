export type Usage = { name: string; cpu: string; memory: string }

const units: Record<string, number> = { B: 1 / 1024 ** 2, KiB: 1 / 1024, MiB: 1, GiB: 1024 }

/** Converts a docker stats size such as "1.5GiB" to megabytes. */
function megabytes(size: string) {
  const match = /^([\d.]+)\s*([KMG]?i?B)$/.exec(size.trim())
  return match ? Number(match[1]) * (units[match[2]] ?? 0) : 0
}

const format = new Intl.NumberFormat('en', { maximumFractionDigits: 1 })

export function Memory({ usage }: { usage?: Usage }) {
  if (!usage) return <span className="meter muted">—</span>
  const [used, limit] = usage.memory.split('/').map(megabytes)
  const percent = limit ? Math.min(100, (used / limit) * 100) : 0
  return (
    <span className="meter" title={`CPU ${usage.cpu}`}>
      <span>
        {format.format(used)} <small>of {format.format(limit)}&nbsp;MB</small>
      </span>
      <meter min={0} max={100} high={85} value={percent} aria-label="Memory used" />
    </span>
  )
}
