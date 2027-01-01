import { useRef, useState, type CSSProperties, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { ChevronRight, Database, Download, History, Link2, Plus, RotateCcw, Trash2 } from 'lucide-react'
import { siMysql, siPostgresql, siRedis } from 'simple-icons'
import { api, download, type App } from '../api'
import { BrandIcon } from '../components/icons'
import { colorOf } from '../identity'
import { Alert, CopyButton, Empty, Loaded, PageHeader, Time, Toggle, useAction, useData, useTitle } from '../ui'

type Engine = 'postgres' | 'mysql' | 'redis'
type Item = { id: number; name: string; engine: Engine; state: 'ready' | 'starting' | 'stopped'; daily: boolean; createdAt: string; url?: string }
type Backup = { id: number; size: number; error: string; createdAt: string }

const engines = {
  postgres: { label: 'PostgreSQL', icon: siPostgresql, about: 'The dependable relational default', variable: 'DATABASE_URL' },
  mysql: { label: 'MySQL', icon: siMysql, about: 'For apps that expect MySQL', variable: 'DATABASE_URL' },
  redis: { label: 'Redis', icon: siRedis, about: 'Cache, queues and sessions', variable: 'REDIS_URL' },
}

const states = { ready: { label: 'Ready', tone: 'ok' }, starting: { label: 'Starting', tone: 'info' }, stopped: { label: 'Stopped', tone: 'bad' } }

const Tile = ({ id, engine }: { id: number; engine: Engine }) => (
  <span className="avatar size-large" style={{ background: colorOf('database', id) }}><BrandIcon path={engines[engine].icon.path} size={24} /></span>
)

const State = ({ state }: { state: Item['state'] }) => <span className={`badge tone-${states[state].tone}`}><span className="dot" /> {states[state].label}</span>

const size = (bytes: number) => (bytes < 1024 ** 2 ? `${Math.max(1, Math.round(bytes / 1024))} KB` : `${(bytes / 1024 ** 2).toFixed(1)} MB`)

export function Databases() {
  const state = useData<Item[]>('/databases', 4000)
  const navigate = useNavigate()
  const { busy, run } = useAction()
  const dialog = useRef<HTMLDialogElement>(null)
  const [name, setName] = useState('')
  const [engine, setEngine] = useState<Engine>('postgres')
  useTitle('Databases')

  const create = (e: FormEvent) => {
    e.preventDefault()
    run(async () => {
      const { id } = await api<{ id: number }>('/databases', 'POST', { name, engine })
      navigate(`/databases/${id}`)
    })
  }
  const open = () => dialog.current?.showModal()

  return (
    <>
      <PageHeader title="Databases" meta="Private databases your applications reach over the internal network.">
        <button className="primary" onClick={open}><Plus size={16} aria-hidden="true" /> New database</button>
      </PageHeader>
      <Loaded state={state}>
        {(list) =>
          list.length ? (
            <ul className="db-cards">
              {list.map((d) => (
                <li key={d.id} style={{ '--id': colorOf('database', d.id) } as CSSProperties}>
                  <div className="app-card-top">
                    <span className="avatar" style={{ background: 'var(--id)' }}>
                      <BrandIcon path={engines[d.engine].icon.path} size={20} />
                    </span>
                    <div className="app-name grow">
                      <Link to={`/databases/${d.id}`} className="title stretched truncate">{d.name}</Link>
                      <span className="muted">{engines[d.engine].label}</span>
                    </div>
                    <span className={`pill tone-${states[d.state].tone}`}><State state={d.state} /></span>
                  </div>
                  <div className="app-card-foot">
                    <span className="muted">{d.daily ? 'Backed up daily' : 'No backup schedule'}</span>
                    <ChevronRight size={15} aria-hidden="true" />
                  </div>
                </li>
              ))}
              <li className="app-card-new">
                <button onClick={open}>
                  <Plus size={22} aria-hidden="true" />
                  <strong>New database</strong>
                  <span>PostgreSQL, MySQL or Redis</span>
                </button>
              </li>
            </ul>
          ) : (
            <Empty icon={Database} title="No databases yet">
              <p>Create PostgreSQL, MySQL or Redis, then connect it to an application in one step.</p>
              <button className="primary" onClick={open}>Create a database</button>
            </Empty>
          )
        }
      </Loaded>
      <dialog ref={dialog} aria-labelledby="new-database">
        <form onSubmit={create}>
          <h2 id="new-database">New database</h2>
          <div className="choice-list" role="radiogroup" aria-label="Type">
            {(Object.keys(engines) as Engine[]).map((key) => (
              <label key={key} className={engine === key ? 'selected' : ''}>
                <input type="radio" name="engine" checked={engine === key} onChange={() => setEngine(key)} />
                <BrandIcon path={engines[key].icon.path} size={20} />
                <span><strong>{engines[key].label}</strong><small>{engines[key].about}</small></span>
              </label>
            ))}
          </div>
          <label className="field">
            Name
            <input required maxLength={40} autoComplete="off" placeholder="shop-db" value={name} onChange={(e) => setName(e.target.value)} />
          </label>
          <div className="actions">
            <button className="primary" disabled={busy}>{busy ? 'Creating… the first one downloads the image' : 'Create database'}</button>
            <button type="button" onClick={() => dialog.current?.close()}>Cancel</button>
          </div>
        </form>
      </dialog>
    </>
  )
}

export function DatabasePage() {
  const { id } = useParams()
  const state = useData<{ database: Item; backups: Backup[]; restorable: boolean }>(`/databases/${id}`, 4000)
  return <Loaded state={state}>{(data) => <Detail key={data.database.id} {...data} reload={state.reload} />}</Loaded>
}

function Detail({ database: db, backups, restorable, reload }: { database: Item; backups: Backup[]; restorable: boolean; reload: () => void }) {
  const apps = useData<App[]>('/apps', 0).data
  const navigate = useNavigate()
  const { busy, run } = useAction()
  const restoreDialog = useRef<HTMLDialogElement>(null)
  const deleteDialog = useRef<HTMLDialogElement>(null)
  const [restoring, setRestoring] = useState<Backup>()
  const [confirm, setConfirm] = useState('')
  const [appId, setAppId] = useState('')
  const [variable, setVariable] = useState(engines[db.engine].variable)
  const [reveal, setReveal] = useState(false)
  // The switch moves at once and goes back if saving fails.
  const [daily, setDaily] = useState(db.daily)
  useTitle(db.name)

  const act = (operation: () => Promise<unknown>, done: string) => run(async () => { await operation(); reload() }, done)
  const schedule = (next: boolean) => {
    setDaily(next)
    act(async () => {
      try {
        await api(`/databases/${db.id}`, 'PUT', { daily: next })
      } catch (error) {
        setDaily(!next)
        throw error
      }
    }, next ? 'Daily backups on.' : 'Daily backups off.')
  }
  const attach = (e: FormEvent) => {
    e.preventDefault()
    const app = apps?.find((a) => a.id === Number(appId))
    act(() => api(`/databases/${db.id}/attach`, 'POST', { appId: Number(appId), variable }), `Connected. Deploy ${app?.name} to apply it.`)
  }

  return (
    <>
      <p className="crumbs"><Link to="/databases">Databases</Link> <ChevronRight size={13} aria-hidden="true" /> {db.name}</p>
      <PageHeader lead={<Tile id={db.id} engine={db.engine} />} title={<>{db.name} <State state={db.state} /></>} meta={engines[db.engine].label}>
        <button className="primary" disabled={busy || db.state !== 'ready'} onClick={() => act(() => api(`/databases/${db.id}/backups`, 'POST'), 'Backup created.')}>
          <History size={15} aria-hidden="true" /> {busy ? 'Working…' : 'Back up now'}
        </button>
      </PageHeader>
      {db.state === 'stopped' && <Alert title="The database container is not running" detail="Check Docker on the server." />}

      <section className="panel settings-group">
        <div><h2>Connect</h2><p className="muted">Reachable only by applications on this server.</p></div>
        <div>
          <div className="field">
            Connection string
            <span className="suffixed">
              <input className="mono" aria-label="Connection string" readOnly type={reveal ? 'text' : 'password'} value={db.url} />
              <button type="button" className="small" onClick={() => setReveal(!reveal)}>{reveal ? 'Hide' : 'Show'}</button>
              <CopyButton text={db.url!} label="Copy connection string" />
            </span>
          </div>
          <form className="attach" onSubmit={attach}>
            <label className="field">
              Add it to an application
              <select required value={appId} onChange={(e) => setAppId(e.target.value)}>
                <option value="" disabled>Choose an application…</option>
                {apps?.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
              </select>
            </label>
            <label className="field">
              As variable
              <input className="mono" required value={variable} onChange={(e) => setVariable(e.target.value)} />
            </label>
            <button disabled={busy || !appId}><Link2 size={15} aria-hidden="true" /> Connect</button>
          </form>
        </div>
      </section>

      <section className="panel settings-group">
        <div><h2>Backups</h2><p className="muted">The newest 7 are kept on this server. Download one to keep a copy elsewhere.</p></div>
        <div>
          <Toggle label="Back up every day" checked={daily} onChange={schedule} />
          {backups.length ? (
            <ul className="rows">
              {backups.map((b) => (
                <li key={b.id}>
                  <span className="grow">
                    <strong><Time at={b.createdAt} /></strong>{' '}
                    <span className={b.error ? 'danger-text' : 'muted'}>{b.error || size(b.size)}</span>
                  </span>
                  {!b.error && (
                    <>
                      <button className="small" onClick={() => run(() => download(`/backups/${b.id}/download`))}><Download size={13} aria-hidden="true" /> Download</button>
                      {restorable && (
                        <button className="small" onClick={() => { setRestoring(b); setConfirm(''); restoreDialog.current?.showModal() }}>
                          <RotateCcw size={13} aria-hidden="true" /> Restore
                        </button>
                      )}
                    </>
                  )}
                </li>
              ))}
            </ul>
          ) : (
            <p className="muted">No backups yet.</p>
          )}
        </div>
      </section>

      <section className="panel danger-zone">
        <div><h2>Delete database</h2><p className="muted">Removes the database, its data and every backup.</p></div>
        <button className="danger" onClick={() => { setConfirm(''); deleteDialog.current?.showModal() }}><Trash2 size={15} aria-hidden="true" /> Delete</button>
      </section>

      <dialog ref={restoreDialog} aria-labelledby="restore-title">
        <form onSubmit={(e) => {
          e.preventDefault()
          restoreDialog.current?.close()
          act(() => api(`/backups/${restoring!.id}/restore`, 'POST'), 'Database restored.')
        }}>
          <h2 id="restore-title">Restore this backup?</h2>
          <p>Current data in <strong>{db.name}</strong> is replaced with the backup from {restoring && <Time at={restoring.createdAt} />}.</p>
          <label className="field">
            <span>Type <strong>{db.name}</strong> to confirm</span>
            <input autoComplete="off" value={confirm} onChange={(e) => setConfirm(e.target.value)} />
          </label>
          <div className="actions">
            <button className="danger solid" disabled={confirm !== db.name}>Restore</button>
            <button type="button" onClick={() => restoreDialog.current?.close()}>Cancel</button>
          </div>
        </form>
      </dialog>

      <dialog ref={deleteDialog} aria-labelledby="delete-database">
        <form onSubmit={(e) => {
          e.preventDefault()
          run(async () => {
            await api(`/databases/${db.id}`, 'DELETE')
            navigate('/databases')
          }, `${db.name} deleted.`)
        }}>
          <h2 id="delete-database">Delete {db.name}?</h2>
          <p>All data and backups are removed. This cannot be undone.</p>
          <label className="field">
            <span>Type <strong>{db.name}</strong> to confirm</span>
            <input autoComplete="off" value={confirm} onChange={(e) => setConfirm(e.target.value)} />
          </label>
          <div className="actions">
            <button className="danger solid" disabled={busy || confirm !== db.name}>Delete permanently</button>
            <button type="button" onClick={() => deleteDialog.current?.close()}>Keep database</button>
          </div>
        </form>
      </dialog>
    </>
  )
}
