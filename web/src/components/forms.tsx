import { useState, type ClipboardEvent } from 'react'
import { ChevronRight, Eye, EyeOff, Plus, Trash2 } from 'lucide-react'
import type { AppSettings } from '../api'

export const defaults: AppSettings = {
  name: '', repoUrl: '', branch: '', dockerfile: 'Dockerfile', port: 3000, healthPath: '/', memoryMb: 512, healthTimeout: 60,
  image: '', volumes: [], domain: '', autoDeploy: false, previews: false, previewEnv: false, composeFile: '', service: '',
}

export const settingsOf = (app: AppSettings): AppSettings =>
  Object.fromEntries(Object.keys(defaults).map((k) => [k, app[k as keyof AppSettings]])) as AppSettings

export function StorageFields({ value, onChange }: FieldsProps) {
  const set = (volumes: string[]) => onChange({ ...value, volumes })
  return (
    <div className="field">
      {value.volumes.map((folder, i) => (
        <div className="list-row" key={i}>
          <input className="mono" aria-label={`Folder ${i + 1}`} autoComplete="off" spellCheck={false} placeholder="/app/uploads" value={folder}
            onChange={(e) => set(value.volumes.map((v, j) => (j === i ? e.target.value : v)))} />
          <button type="button" className="icon-button" aria-label={`Remove ${folder || `folder ${i + 1}`}`} onClick={() => set(value.volumes.filter((_, j) => j !== i))}>
            <Trash2 size={15} aria-hidden="true" />
          </button>
        </div>
      ))}
      <div><button type="button" onClick={() => set([...value.volumes, ''])}><Plus size={15} aria-hidden="true" /> Add folder</button></div>
      <small>Files in these folders survive deployments and restarts. Everything else in the container is replaced.</small>
    </div>
  )
}

const ports = [
  { port: 3000, label: 'Node.js' },
  { port: 8000, label: 'Python' },
  { port: 8080, label: 'Go, Java' },
  { port: 80, label: 'Nginx' },
]

type FieldsProps = { value: AppSettings; onChange: (v: AppSettings) => void }

export function PortField({ value, onChange }: FieldsProps) {
  return (
    <div className="field">
      <label htmlFor="port">Application port</label>
      <div className="port-field">
        <input id="port" name="port" type="number" inputMode="numeric" required min={1} max={65535} value={value.port || ''}
          onChange={(e) => onChange({ ...value, port: Number(e.target.value) })} />
        <div className="choices" role="group" aria-label="Common ports">
          {ports.map((p) => (
            <button type="button" key={p.port} aria-pressed={value.port === p.port} onClick={() => onChange({ ...value, port: p.port })}>
              {p.label} <code>{p.port}</code>
            </button>
          ))}
        </div>
      </div>
      <small>The port your app listens on inside its container. It is also passed to the app as <code>PORT</code>.</small>
    </div>
  )
}

type FieldGroup = FieldsProps

export function BuildFields({ value, onChange, services = [] }: FieldGroup & { services?: string[] }) {
  const set = (patch: Partial<AppSettings>) => onChange({ ...value, ...patch })
  return (
    <>
      <label className="field">
        Branch
        <input name="branch" autoComplete="off" spellCheck={false} placeholder="Repository default" value={value.branch}
          onChange={(e) => set({ branch: e.target.value })} />
      </label>
      <label className="field">
        Compose file
        <input name="composeFile" autoComplete="off" spellCheck={false} placeholder="None, run one container" value={value.composeFile}
          onChange={(e) => set({ composeFile: e.target.value })} />
        <small>Set this to run every service of a Docker Compose file.</small>
      </label>
      {value.composeFile ? (
        <label className="field">
          Web service
          <input name="service" required list="compose-services" autoComplete="off" spellCheck={false} value={value.service}
            onChange={(e) => set({ service: e.target.value })} />
          <datalist id="compose-services">{services.map((s) => <option key={s} value={s} />)}</datalist>
          <small>The service that receives visitors.</small>
        </label>
      ) : (
        <label className="field">
          Dockerfile path
          <input name="dockerfile" autoComplete="off" spellCheck={false} value={value.dockerfile}
            onChange={(e) => set({ dockerfile: e.target.value })} />
          <small>If the file does not exist, DEPLO detects Node.js, Python, Go or static sites and builds them for you.</small>
        </label>
      )}
    </>
  )
}

export function RuntimeFields({ value, onChange }: FieldGroup) {
  const set = (patch: Partial<AppSettings>) => onChange({ ...value, ...patch })
  const number = (name: 'healthTimeout' | 'memoryMb', label: string, unit: string, min: number, max: number, help: string) => (
    <label className="field">
      {label}
      <span className="suffixed">
        <input name={name} type="number" inputMode="numeric" required min={min} max={max} value={value[name] || ''}
          onChange={(e) => set({ [name]: Number(e.target.value) })} />
        <span>{unit}</span>
      </span>
      <small>{help}</small>
    </label>
  )
  return (
    <>
      <label className="field">
        Health check path
        <input name="healthPath" autoComplete="off" spellCheck={false} value={value.healthPath}
          onChange={(e) => set({ healthPath: e.target.value })} />
        <small>Traffic moves only after this path answers without a server error.</small>
      </label>
      {number('healthTimeout', 'Health check timeout', 'seconds', 5, 600, 'Increase this if your app starts slowly.')}
      {number('memoryMb', 'Memory limit', 'MB', 64, 65536, 'The container restarts if it uses more.')}
    </>
  )
}

export function AdvancedFields({ value, onChange, git = true, services }: FieldsProps & { git?: boolean; services?: string[] }) {
  return (
    <details className="advanced">
      <summary><ChevronRight size={15} aria-hidden="true" /> Advanced settings</summary>
      <div className="field-grid">
        {git && <BuildFields value={value} onChange={onChange} services={services} />}
        <RuntimeFields value={value} onChange={onChange} />
      </div>
    </details>
  )
}

/** Appears only when there is something to save, and stays in reach while scrolling. */
export function SaveBar({ dirty, busy, onDiscard }: { dirty: boolean; busy: boolean; onDiscard: () => void }) {
  if (!dirty) return null
  return (
    <div className="save-bar">
      <span className="grow">Unsaved changes. They apply on the next deployment.</span>
      <button type="button" onClick={onDiscard}>Discard</button>
      <button className="primary" disabled={busy}>{busy ? 'Saving…' : 'Save changes'}</button>
    </div>
  )
}

export type Variable = { key: string; value: string }

export const toRows = (env: Record<string, string>): Variable[] => Object.entries(env).map(([key, value]) => ({ key, value }))

export function toEnv(rows: Variable[]) {
  const env: Record<string, string> = {}
  for (const { key, value } of rows) {
    const name = key.trim()
    if (!name && !value) continue
    if (!name) throw new Error('Every variable with a value needs a name.')
    if (name in env) throw new Error(`${name} is listed twice.`)
    env[name] = value
  }
  return env
}

/** Parses the contents of a .env file. */
function parseDotenv(text: string): Variable[] {
  return text.split(/\r?\n/).flatMap((line) => {
    const match = /^\s*(?:export\s+)?([A-Za-z_]\w*)\s*=(.*)$/.exec(line)
    if (!match) return []
    const value = match[2].trim()
    const quoted = /^(["'])(.*)\1$/.exec(value)
    return [{ key: match[1], value: quoted ? quoted[2] : value }]
  })
}

export function EnvEditor({ rows, onChange }: { rows: Variable[]; onChange: (rows: Variable[]) => void }) {
  const [visible, setVisible] = useState(false)
  const set = (i: number, patch: Partial<Variable>) => onChange(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)))

  const paste = (i: number, e: ClipboardEvent) => {
    const text = e.clipboardData.getData('text')
    const parsed = parseDotenv(text)
    if (!parsed.length || (parsed.length === 1 && !text.includes('='))) return
    e.preventDefault()
    const names = new Set(parsed.map((p) => p.key))
    onChange([...rows.filter((r, j) => j !== i && (r.key || r.value) && !names.has(r.key)), ...parsed])
  }

  return (
    <div className="env">
      {rows.length > 0 && (
        <div className="env-rows">
          {rows.map((r, i) => (
            <div className="env-row" key={i}>
              <input aria-label={`Name of variable ${i + 1}`} placeholder="NAME" autoComplete="off" spellCheck={false}
                className="mono" value={r.key} onPaste={(e) => paste(i, e)} onChange={(e) => set(i, { key: e.target.value })} />
              <input aria-label={`Value of ${r.key || `variable ${i + 1}`}`} placeholder="value" autoComplete="off" spellCheck={false}
                className="mono" type={visible ? 'text' : 'password'} value={r.value} onChange={(e) => set(i, { value: e.target.value })} />
              <button type="button" className="icon-button" aria-label={`Remove ${r.key || `variable ${i + 1}`}`}
                onClick={() => onChange(rows.filter((_, j) => j !== i))}>
                <Trash2 size={15} aria-hidden="true" />
              </button>
            </div>
          ))}
        </div>
      )}
      <div className="env-tools">
        <button type="button" onClick={() => onChange([...rows, { key: '', value: '' }])}>
          <Plus size={15} aria-hidden="true" /> Add variable
        </button>
        {rows.length > 0 && (
          <button type="button" onClick={() => setVisible(!visible)}>
            {visible ? <EyeOff size={15} aria-hidden="true" /> : <Eye size={15} aria-hidden="true" />}
            {visible ? 'Hide values' : 'Show values'}
          </button>
        )}
        <small>Paste a whole <code>.env</code> file into any name field to import it.</small>
      </div>
    </div>
  )
}
