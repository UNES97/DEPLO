import { useState, type FormEvent } from 'react'
import { CircleCheck, CloudUpload } from 'lucide-react'
import { api } from '../api'
import { Loaded, useAction, useData } from '../ui'

type Settings = { configured: boolean; endpoint: string; region: string; bucket: string; prefix: string }

export function BackupStorage() {
  const state = useData<Settings>('/storage', 0)
  return (
    <section className="panel">
      <Loaded state={state}>{(s) => <Form key={String(s.configured)} saved={s} reload={state.reload} />}</Loaded>
    </section>
  )
}

function Form({ saved, reload }: { saved: Settings; reload: () => void }) {
  const { busy, run } = useAction()
  const [form, setForm] = useState({
    endpoint: saved.endpoint, region: saved.region, bucket: saved.bucket, prefix: saved.prefix, accessKey: '', secretKey: '',
  })
  const field = (name: keyof typeof form, label: string, options: { placeholder?: string; required?: boolean; secret?: boolean } = {}) => (
    <label className="field">
      {label}
      <input className="mono" name={name} type={options.secret ? 'password' : 'text'} autoComplete="off" spellCheck={false}
        placeholder={options.placeholder} required={options.required} value={form[name]}
        onChange={(e) => setForm({ ...form, [name]: e.target.value })} />
    </label>
  )
  const save = (e: FormEvent) => {
    e.preventDefault()
    run(async () => {
      await api('/storage', 'PUT', form)
      setForm((f) => ({ ...f, accessKey: '', secretKey: '' }))
      await reload()
    }, 'Storage connected. New backups are copied there.')
  }
  const keys = saved.configured ? { placeholder: 'Unchanged', secret: true } : { required: true, secret: true }

  return (
    <form onSubmit={save}>
      <div className="integration">
        <span className="tile large"><CloudUpload size={22} aria-hidden="true" /></span>
        <div className="grow">
          <h2>Backup storage</h2>
          {saved.configured ? (
            <span className="badge tone-ok"><CircleCheck size={14} aria-hidden="true" /> Copying to {saved.bucket}</span>
          ) : (
            <span className="muted">Copy every backup to Amazon S3, Cloudflare R2, Backblaze B2 or MinIO.</span>
          )}
        </div>
      </div>
      <div className="integration-form">
        {field('endpoint', 'Endpoint', { placeholder: 'https://s3.eu-west-1.amazonaws.com', required: true })}
        <div className="field-grid">
          {field('bucket', 'Bucket', { required: true })}
          {field('region', 'Region', { placeholder: 'us-east-1' })}
          {field('accessKey', 'Access key', keys)}
          {field('secretKey', 'Secret key', keys)}
        </div>
        {field('prefix', 'Folder in the bucket', { placeholder: 'Optional' })}
        <div className="actions">
          <button className="primary" disabled={busy}>{busy ? 'Testing…' : 'Test and save'}</button>
          {saved.configured && (
            <button type="button" disabled={busy} onClick={() => run(async () => { await api('/storage', 'DELETE'); await reload() }, 'Storage disconnected.')}>
              Disconnect
            </button>
          )}
        </div>
      </div>
    </form>
  )
}
