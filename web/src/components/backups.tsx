import { useRef, useState } from 'react'
import { Link } from 'react-router'
import { CloudCheck, CloudOff, Download, HardDrive, RotateCcw } from 'lucide-react'
import { api, download } from '../api'
import { Time, Toggle, useAction } from '../ui'

export type Backup = { id: number; size: number; error: string; createdAt: string; copied: boolean; copyError: string }

const size = (bytes: number) => (bytes < 1024 ** 2 ? `${Math.max(1, Math.round(bytes / 1024))} KB` : `${(bytes / 1024 ** 2).toFixed(1)} MB`)

/** Says whether copies leave the server, which is what protects data if the server is lost. */
export function OffServerNote({ connected }: { connected: boolean }) {
  return (
    <p className={connected ? 'off-server tone-ok' : 'off-server tone-warn'}>
      {connected ? <CloudCheck size={16} aria-hidden="true" /> : <CloudOff size={16} aria-hidden="true" />}
      <span>
        {connected
          ? 'Each backup is also copied to your off-server storage.'
          : <>Backups stay on this server, so losing it loses them. <Link to="/settings">Connect off-server storage</Link>.</>}
      </span>
    </p>
  )
}

export function BackupList({ backups, name, restorable, onRestored }: {
  backups: Backup[]
  name: string
  restorable: boolean
  onRestored: () => void
}) {
  const { busy, run } = useAction()
  const dialog = useRef<HTMLDialogElement>(null)
  const [restoring, setRestoring] = useState<Backup>()
  const [confirm, setConfirm] = useState('')
  if (!backups.length) return <p className="muted">No backups yet.</p>
  return (
    <>
      <ul className="rows">
        {backups.map((b) => (
          <li key={b.id}>
            <span className="grow">
              <strong><Time at={b.createdAt} /></strong>{' '}
              <span className={b.error ? 'danger-text' : 'muted'}>{b.error || size(b.size)}</span>
              {b.copyError && <span className="danger-text block">Not copied off the server: {b.copyError}</span>}
            </span>
            {!b.error && (
              <>
                <span className="tag">
                  {b.copied ? <CloudCheck size={12} aria-hidden="true" /> : <HardDrive size={12} aria-hidden="true" />}
                  {b.copied ? 'Copied' : 'This server'}
                </span>
                <button className="small" disabled={busy} onClick={() => run(() => download(`/backups/${b.id}/download`))}>
                  <Download size={13} aria-hidden="true" /> Download
                </button>
                {restorable && (
                  <button className="small" disabled={busy} onClick={() => { setRestoring(b); setConfirm(''); dialog.current?.showModal() }}>
                    <RotateCcw size={13} aria-hidden="true" /> Restore
                  </button>
                )}
              </>
            )}
          </li>
        ))}
      </ul>
      <dialog ref={dialog} aria-label={`Restore ${name}`}>
        <form onSubmit={(e) => {
          e.preventDefault()
          dialog.current?.close()
          run(async () => {
            await api(`/backups/${restoring!.id}/restore`, 'POST')
            onRestored()
          }, 'Database restored.')
        }}>
          <h2>Restore this backup?</h2>
          <p>Current data in <strong>{name}</strong> is replaced with the backup from {restoring && <Time at={restoring.createdAt} />}. Open connections are closed, and a Compose app is paused while it runs.</p>
          <label className="field">
            <span>Type <strong>{name}</strong> to confirm</span>
            <input autoComplete="off" value={confirm} onChange={(e) => setConfirm(e.target.value)} />
          </label>
          <div className="actions">
            <button className="danger solid" disabled={confirm !== name}>Restore</button>
            <button type="button" onClick={() => dialog.current?.close()}>Cancel</button>
          </div>
        </form>
      </dialog>
    </>
  )
}

export function DailyToggle({ initial, save }: { initial: boolean; save: (daily: boolean) => Promise<unknown> }) {
  const { run } = useAction()
  // The switch moves at once and goes back if saving fails.
  const [daily, setDaily] = useState(initial)
  const change = (next: boolean) => {
    setDaily(next)
    run(async () => {
      try {
        await save(next)
      } catch (error) {
        setDaily(!next)
        throw error
      }
    }, next ? 'Daily backups on.' : 'Daily backups off.')
  }
  return <Toggle label="Back up every day" checked={daily} onChange={change} />
}
