import { useEffect, useRef, useState } from 'react'
import { ArrowDownToLine, Download, RefreshCw, Search, TriangleAlert, WrapText } from 'lucide-react'
import { stream, type Deployment } from '../api'
import { CopyButton } from '../ui'

const problem = /\b(error|failed|fatal|panic|exception)\b/i

/** A live log viewer with search. It follows new output unless the reader scrolls up. */
export function Logs({ path, name, onStatus, onLines, empty }: {
  path: string
  name: string
  onStatus?: (d: Deployment) => void
  onLines?: (lines: string[]) => void
  empty: string
}) {
  const [lines, setLines] = useState<string[]>([])
  const [state, setState] = useState<'connecting' | 'live' | 'ended' | 'error'>('connecting')
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  const [query, setQuery] = useState('')
  const [wrap, setWrap] = useState(true)
  const [follow, setFollow] = useState(true)
  const box = useRef<HTMLDivElement>(null)
  const callbacks = useRef({ onStatus, onLines })
  callbacks.current = { onStatus, onLines }

  useEffect(() => {
    const controller = new AbortController()
    let ended = false
    setLines([])
    setState('connecting')
    stream(path, controller.signal, (event, data) => {
      if (event === 'lines') {
        setState('live')
        setLines((old) => [...old, ...data].slice(-5000))
      } else if (event === 'status') callbacks.current.onStatus?.(data)
      else if (event === 'end') {
        ended = true
        setState('ended')
      }
    })
      .then(() => {
        if (!ended && !controller.signal.aborted) throw new Error('The log connection closed.')
      })
      .catch((e) => {
        if (controller.signal.aborted) return
        setError(e.message)
        setState('error')
      })
    return () => controller.abort()
  }, [path, attempt])

  useEffect(() => {
    callbacks.current.onLines?.(lines)
  }, [lines])

  useEffect(() => {
    if (follow && !query && box.current) box.current.scrollTop = box.current.scrollHeight
  }, [lines, follow, query])

  const needle = query.toLowerCase()
  const shown = lines.map((text, i) => ({ text, n: i + 1 })).filter((l) => !needle || l.text.toLowerCase().includes(needle))
  const firstProblem = lines.findIndex((l) => problem.test(l))

  const download = () => {
    const link = document.createElement('a')
    link.href = URL.createObjectURL(new Blob([lines.join('\n')], { type: 'text/plain' }))
    link.download = `${name}.log`
    link.click()
    URL.revokeObjectURL(link.href)
  }

  return (
    <div className="terminal">
      <div className="terminal-bar">
        <span className={`stream-state ${state}`} role="status">
          {{ connecting: 'Connecting…', live: 'Live', ended: 'Complete', error }[state]}
        </span>
        <label className="terminal-search">
          <Search size={14} aria-hidden="true" />
          <input aria-label="Search log" placeholder="Search log…" value={query} onChange={(e) => setQuery(e.target.value)} />
          {needle && <span>{shown.length} of {lines.length}</span>}
        </label>
        {firstProblem >= 0 && (
          <button
            onClick={() => {
              setQuery('')
              setFollow(false)
              requestAnimationFrame(() => box.current?.querySelector(`[data-line="${firstProblem + 1}"]`)?.scrollIntoView({ block: 'center' }))
            }}
          >
            <TriangleAlert size={14} aria-hidden="true" /> First error
          </button>
        )}
        <button className="icon-button" aria-label="Wrap long lines" aria-pressed={wrap} title="Wrap long lines" onClick={() => setWrap(!wrap)}>
          <WrapText size={15} aria-hidden="true" />
        </button>
        <button className="icon-button" aria-label="Follow new output" aria-pressed={follow} title="Follow new output" onClick={() => setFollow(!follow)}>
          <ArrowDownToLine size={15} aria-hidden="true" />
        </button>
        <CopyButton text={lines.join('\n')} label="Copy log" />
        <button className="icon-button" aria-label="Download log" title="Download log" onClick={download} disabled={!lines.length}>
          <Download size={15} aria-hidden="true" />
        </button>
        {(state === 'error' || state === 'ended') && (
          <button className="icon-button" aria-label="Reload log" title="Reload log" onClick={() => setAttempt((n) => n + 1)}>
            <RefreshCw size={15} aria-hidden="true" />
          </button>
        )}
      </div>
      <div
        ref={box}
        className={wrap ? 'terminal-body wrap' : 'terminal-body'}
        tabIndex={0}
        aria-label="Log output"
        translate="no"
        onScroll={(e) => {
          const el = e.currentTarget
          setFollow(el.scrollHeight - el.scrollTop - el.clientHeight < 30)
        }}
      >
        {shown.map((l) => (
          <div key={l.n} data-line={l.n} className={problem.test(l.text) ? 'line problem' : 'line'}>
            <span className="line-number" aria-hidden="true">{l.n}</span>
            <span>{l.text}</span>
          </div>
        ))}
        {!shown.length && state !== 'connecting' && <p className="terminal-empty">{needle ? 'No lines match your search.' : empty}</p>}
      </div>
    </div>
  )
}
