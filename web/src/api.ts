export type Status = 'queued' | 'building' | 'deploying' | 'healthy' | 'failed' | 'cancelled' | 'down' | 'unknown' | 'not deployed'

export type Deployment = {
  id: number
  appId: number
  appName: string
  status: Status
  trigger: 'manual' | 'rollback'
  commitSha: string
  commitMessage: string
  error: string
  hint: string
  live: boolean
  imageRemoved: boolean
  createdAt: string
  startedAt: string | null
  finishedAt: string | null
}

export type AppSettings = {
  name: string
  repoUrl: string
  branch: string
  dockerfile: string
  port: number
  healthPath: string
  memoryMb: number
  healthTimeout: number
}

export type App = AppSettings & {
  id: number
  slug: string
  url: string
  status: Status
  current: Deployment | null
  latest: Deployment | null
  history: { id: number; status: Status }[]
}

export type Event = { id: number; appId: number | null; appName: string; message: string; at: string }

export const session = {
  get: () => localStorage.getItem('deplo.token'),
  set: (token: string) => localStorage.setItem('deplo.token', token),
  clear: () => {
    localStorage.removeItem('deplo.token')
    window.dispatchEvent(new CustomEvent('deplo:signed-out'))
  },
}

async function request(path: string, init: RequestInit = {}) {
  const res = await fetch('/api' + path, {
    ...init,
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${session.get() ?? ''}` },
  }).catch((e) => {
    if (e.name === 'AbortError') throw e
    throw new Error('Cannot reach the DEPLO server. Check that it is running.')
  })
  if (res.status === 401 && path !== '/login') session.clear()
  if (!res.ok) throw new Error((await res.json().catch(() => null))?.error ?? `Request failed (HTTP ${res.status})`)
  return res
}

export async function api<T = unknown>(path: string, method = 'GET', body?: unknown): Promise<T> {
  const res = await request(path, { method, body: body === undefined ? undefined : JSON.stringify(body) })
  return res.json()
}

/** Reads a server-sent event stream. EventSource cannot send the Authorization header. */
export async function stream(path: string, signal: AbortSignal, onEvent: (event: string, data: any) => void) {
  const res = await request(path, { signal })
  const reader = res.body!.pipeThrough(new TextDecoderStream()).getReader()
  let buffer = ''
  for (;;) {
    const { value, done } = await reader.read()
    if (done) return
    buffer += value
    const parts = buffer.split('\n\n')
    buffer = parts.pop()!
    for (const part of parts) {
      const match = /^event: (.*)\ndata: (.*)$/s.exec(part)
      if (match) onEvent(match[1], JSON.parse(match[2]))
    }
  }
}
