import { getCookie } from '~util/cookie-util'

export type Room = { id: number; name: string; protected: boolean; unlocked: boolean; created_at: string }
export type Directory = { rooms: Room[]; user_id: number; can_create: boolean; can_send: boolean }
export type Message = { id: number; room_id: number; user_id: number; username: string; body: string; created_at: string }
export const ROOMS = '/pw-api/chat/rooms'
export const MAX_BODY = 2000
export const MAX_ROWS = 200
export const codepoints = (value: string) => Array.from(value).length

export class ChatError extends Error {
  constructor(readonly status: number, readonly code: string, readonly retryIn: number) {
    super(code)
  }
}

export function retrySeconds(value: string | null, now = Date.now()): number {
  if (!value) return 0
  const parsed = /^\d+$/.test(value) ? Number(value) : Math.ceil((Date.parse(value) - now) / 1000)
  return Number.isFinite(parsed) ? Math.max(0, Math.min(86400, parsed)) : 0
}

export async function chatRequest<T>(path: string, signal: AbortSignal, payload?: object): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (payload !== undefined) {
    headers['Content-Type'] = 'application/json'
    const token = getCookie('magnetar_csrftoken')
    if (token) headers['X-CSRFToken'] = token
  }
  const response = await fetch(path, {
    method: payload === undefined ? 'GET' : 'POST',
    credentials: 'same-origin', cache: 'no-store', signal, headers,
    body: payload === undefined ? undefined : JSON.stringify(payload),
  })
  if (!response.ok) {
    const reply = await response.json().catch(() => ({}))
    throw new ChatError(response.status, typeof reply?.code === 'string' ? reply.code : '', retrySeconds(response.headers.get('Retry-After')))
  }
  return await response.json() as T
}

export const asChatError = (value: unknown) => value instanceof ChatError ? value : new ChatError(0, '', 0)

export function mergeMessages(prior: Message[], batch: Message[], roomID: number): Message[] {
  if (!batch.length) return prior
  const byID = new Map(prior.map(row => [row.id, row]))
  for (const row of batch) {
    if (row.room_id === roomID && Number.isSafeInteger(row.id) && row.id > 0 && !byID.has(row.id)) byID.set(row.id, row)
  }
  if (byID.size === prior.length) return prior
  return [...byID.values()].sort((a,b) => a.id - b.id).slice(-MAX_ROWS)
}

export function pause(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise(resolve => {
    if (signal.aborted) return resolve()
    const done = () => {
      clearTimeout(timeout)
      signal.removeEventListener('abort', done)
      resolve()
    }
    const timeout = setTimeout(done, ms)
    signal.addEventListener('abort', done, { once: true })
  })
}
