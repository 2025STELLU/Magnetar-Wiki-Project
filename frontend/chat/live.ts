import { asChatError, chatRequest, ChatError, Message, pause, ROOMS } from './wire'

export type LinkState = 'connecting' | 'live' | 'reconnecting' | 'paused' | 'offline'
type Callbacks = {
  onRows(batch: Message[]): void
  onLink(state: LinkState): void
  onDenied(error: ChatError): void
}

// The read cursor advances only on a history reply. A faster send acknowledgement must not skip a peer's message.
export function followRoom(roomID: number, callbacks: Callbacks): () => void {
  let cursor = 0
  let loaded = false
  let stopped = false
  let current: AbortController | undefined
  const sync = async (signal: AbortSignal) => {
    let failures = 0
    while (!signal.aborted) {
      const start = Date.now()
      const url = ROOMS + '/' + roomID + '/messages' + (loaded ? '?after=' + cursor + '&wait=1' : '')
      try {
        const { messages } = await chatRequest<{messages: Message[]}>(url, signal)
        if (signal.aborted) return
        if (!Array.isArray(messages)) throw new Error('Unexpected chat response')
        for (const item of messages) {
          if (item.room_id === roomID && Number.isSafeInteger(item.id) && item.id > cursor) cursor = item.id
        }
        const initial = !loaded
        loaded = true
        callbacks.onRows(messages)
        callbacks.onLink('live')
        failures = 0
        // A proxy may end an empty wait early; avoid a busy loop.
        if (!initial && messages.length === 0 && Date.now()-start < 500) await pause(500, signal)
      } catch (e) {
        if (signal.aborted) return
        const error = asChatError(e)
        if (error.status === 401 || error.status === 403 || error.status === 404) {
          stopped = true
          callbacks.onDenied(error)
          return
        }
        callbacks.onLink('reconnecting')
        failures = Math.min(failures + 1, 5)
        await pause(Math.max(error.retryIn * 1000, Math.min(20000, 700 * 2**(failures-1)) + Math.random()*350), signal)
      }
    }
  }
  const suspend = () => { current?.abort(); current = undefined }
  const resume = () => {
    if (stopped) return
    if (document.hidden || !navigator.onLine) {
      suspend()
      callbacks.onLink(navigator.onLine ? 'paused' : 'offline')
    } else if (!current) {
      current = new AbortController()
      callbacks.onLink(loaded ? 'reconnecting' : 'connecting')
      void sync(current.signal)
    }
  }
  document.addEventListener('visibilitychange', resume)
  window.addEventListener('offline', resume)
  window.addEventListener('online', resume)
  window.addEventListener('pagehide', suspend)
  window.addEventListener('pageshow', resume)
  resume()
  return () => {
    stopped = true
    suspend()
    document.removeEventListener('visibilitychange', resume)
    window.removeEventListener('offline', resume)
    window.removeEventListener('online', resume)
    window.removeEventListener('pagehide', suspend)
    window.removeEventListener('pageshow', resume)
  }
}
