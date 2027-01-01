import { lazy, Suspense, useRef, useState, type CSSProperties, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { ChevronRight, Database, History, Link2, Plus, Trash2 } from 'lucide-react'
import { siMysql, siPostgresql, siRedis } from 'simple-icons'
import { api, type App } from '../api'
import { BackupList, DailyToggle, OffServerNote, type Backup } from '../components/backups'
import { BrandIcon } from '../components/icons'
import { colorOf } from '../identity'
import { Alert, CopyButton, Empty, Loaded, PageHeader, useAction, useData, useTitle } from '../ui'

const Terminal = lazy(() => import('../components/terminal'))

type Engine = 'postgres' | 'mysql' | 'redis'
type Item = { id: number; name: string; engine: Engine; state: 'ready' | 'starting' | 'stopped'; daily: boolean; createdAt: string; url?: string }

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
  const state = useData<{ database: Item; backups: Backup[]; restorable: boolean; offServer: boolean }>(`/databases/${id}`, 4000)
  return <Loaded state={state}>{(data) => <Detail key={data.database.id} {...data} reload={state.reload} />}</Loaded>
}

function Detail({ database: db, backups, restorable, offServer, reload }: {
  database: Item
  backups: Backup[]
  restorable: boolean
  offServer: boolean
  reload: () => void
}) {
  const apps = useData<App[]>('/apps', 0).data
  const navigate = useNavigate()
  const { busy, run } = useAction()
  const deleteDialog = useRef<HTMLDialogElement>(null)
  const [confirm, setConfirm] = useState('')
  const [appId, setAppId] = useState('')
  const [variable, setVariable] = useState(engines[db.engine].variable)
  const [reveal, setReveal] = useState(false)
  useTitle(db.name)

  const act = (operation: () => Promise<unknown>, done: string) => run(async () => { await operation(); reload() }, done)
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
        <div><h2>Backups</h2><p className="muted">The newest 7 are kept.</p></div>
        <div>
          <OffServerNote connected={offServer} />
          <DailyToggle initial={db.daily} save={(daily) => api(`/databases/${db.id}`, 'PUT', { daily })} />
          <BackupList backups={backups} name={db.name} restorable={restorable} onRestored={reload} />
        </div>
      </section>

      <section className="panel">
        <h2>Terminal</h2>
        <Suspense fallback={<p className="muted">Loading…</p>}>
          <Terminal path={`/databases/${db.id}/terminal`} title={db.name} note="What you change here changes the live data." />
        </Suspense>
      </section>

      <section className="panel danger-zone">
        <div><h2>Delete database</h2><p className="muted">Removes the database, its data and the backups on this server.</p></div>
        <button className="danger" onClick={() => { setConfirm(''); deleteDialog.current?.showModal() }}><Trash2 size={15} aria-hidden="true" /> Delete</button>
      </section>

      <dialog ref={deleteDialog} aria-labelledby="delete-database">
        <form onSubmit={(e) => {
          e.preventDefault()
          run(async () => {
            await api(`/databases/${db.id}`, 'DELETE')
            navigate('/databases')
          }, `${db.name} deleted.`)
        }}>
          <h2 id="delete-database">Delete {db.name}?</h2>
          <p>All data and the backups on this server are removed. Copies in off-server storage stay. This cannot be undone.</p>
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
