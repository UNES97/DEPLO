import { Link, useSearchParams } from 'react-router'
import { Boxes, Plus, Search, SearchX } from 'lucide-react'
import type { App } from '../api'
import { AppCards } from '../components/apps'
import { repoName } from '../components/icons'
import { Empty, Loaded, PageHeader, useData, useTitle } from '../ui'
import { needsAttention } from './Overview'

const filters = {
  all: { label: 'All', test: () => true },
  live: { label: 'Live', test: (a: App) => a.status === 'healthy' },
  attention: { label: 'Needs attention', test: needsAttention },
}

export function Applications() {
  const state = useData<App[]>('/apps')
  const [params, setParams] = useSearchParams()
  const query = params.get('q') ?? ''
  const filter = (params.get('show') ?? 'all') as keyof typeof filters
  useTitle('Applications')

  const set = (key: string, value: string) => {
    const next = new URLSearchParams(params)
    if (value) next.set(key, value)
    else next.delete(key)
    setParams(next, { replace: true })
  }

  return (
    <>
      <PageHeader title="Applications">
        <Link className="button primary" to="/apps/new"><Plus size={16} aria-hidden="true" /> New application</Link>
      </PageHeader>
      <Loaded state={state}>
        {(apps) => {
          if (!apps.length)
            return (
              <Empty icon={Boxes} title="No applications yet">
                <p>Add a Git repository that contains a Dockerfile.</p>
                <Link className="button primary" to="/apps/new">Create your first application</Link>
              </Empty>
            )
          const active = filters[filter] ?? filters.all
          const matches = apps.filter(
            (a) => active.test(a) && `${a.name} ${repoName(a.repoUrl)}`.toLowerCase().includes(query.toLowerCase()),
          )
          return (
            <>
              <div className="toolbar">
                <label className="search-field">
                  <Search size={15} aria-hidden="true" />
                  <input type="search" aria-label="Search applications" placeholder="Search applications…" value={query} onChange={(e) => set('q', e.target.value)} />
                </label>
                <div className="segmented" role="group" aria-label="Filter">
                  {Object.entries(filters).map(([key, f]) => (
                    <button key={key} aria-pressed={filter === key} onClick={() => set('show', key === 'all' ? '' : key)}>
                      {f.label} <span>{apps.filter(f.test).length}</span>
                    </button>
                  ))}
                </div>
              </div>
              {matches.length ? <AppCards apps={matches} /> : <Empty icon={SearchX} title="No applications match" />}
            </>
          )
        }}
      </Loaded>
    </>
  )
}
