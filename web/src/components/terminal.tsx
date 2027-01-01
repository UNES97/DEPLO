import { useEffect, useRef, useState } from 'react'
import { FitAddon } from '@xterm/addon-fit'
import { Terminal as XTerm } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { RotateCw, SquareTerminal } from 'lucide-react'
import { session } from '../api'

type State = 'idle' | 'connecting' | 'open' | 'closed'

/** An interactive shell in a container. It starts only when asked to. */
export default function Terminal({ path, title, note }: { path: string; title: string; note: string }) {
  const [attempt, setAttempt] = useState(0)
  const [state, setState] = useState<State>('idle')
  const [reason, setReason] = useState('')
  const box = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!attempt) return
    const term = new XTerm({
      cursorBlink: true,
      fontFamily: "'JetBrains Mono', ui-monospace, monospace",
      fontSize: 13,
      scrollback: 5000,
      theme: { background: '#0c1716', foreground: '#e4eeec', cursor: '#45c9bb', selectionBackground: '#2a4a46' },
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(box.current!)
    fit.fit()

    setState('connecting')
    setReason('')
    const url = new URL(`/api${path}`, location.href)
    url.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:'
    const socket = new WebSocket(url)
    socket.binaryType = 'arraybuffer'
    const encoder = new TextEncoder()
    const send = (data: string | Uint8Array<ArrayBuffer>) => socket.readyState === WebSocket.OPEN && socket.send(data)

    socket.onopen = () => send(JSON.stringify({ token: session.get(), cols: term.cols, rows: term.rows }))
    socket.onmessage = (e) => {
      setState('open')
      term.write(new Uint8Array(e.data as ArrayBuffer))
    }
    socket.onclose = (e) => {
      setState('closed')
      setReason(e.reason || 'The connection closed.')
    }
    term.onData((data) => send(encoder.encode(data)))
    term.onResize(({ cols, rows }) => send(JSON.stringify({ cols, rows })))
    const observer = new ResizeObserver(() => fit.fit())
    observer.observe(box.current!)
    term.focus()

    return () => {
      observer.disconnect()
      socket.onclose = null
      socket.close()
      term.dispose()
    }
  }, [path, attempt])

  return (
    <div className="terminal">
      <div className="terminal-bar">
        <span className={`stream-state ${state === 'open' ? 'live' : ''}`} role="status">
          {{ idle: title, connecting: 'Connecting…', open: `Connected to ${title}`, closed: reason }[state]}
        </span>
        {state === 'closed' && (
          <button type="button" onClick={() => setAttempt((n) => n + 1)}><RotateCw size={14} aria-hidden="true" /> Reconnect</button>
        )}
      </div>
      {attempt ? (
        <div className="shell" ref={box} />
      ) : (
        <div className="shell-start">
          <SquareTerminal size={30} aria-hidden="true" />
          <p>Run commands inside {title}. {note}</p>
          <button type="button" className="primary" onClick={() => setAttempt(1)}>Open terminal</button>
        </div>
      )}
    </div>
  )
}
