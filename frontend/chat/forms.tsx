import React, { FormEvent, ReactNode, useEffect, useRef, useState } from 'react'
import { ChatKey, ct } from './strings'
import { asChatError, chatRequest, ChatError, codepoints, Room, ROOMS } from './wire'
import { Glyph } from './icons'

export function Notice({ children, testId = 'chat-notice' }: { children: ReactNode; testId?: string }) {
  return <div className="chat-notice" role="status" data-testid={testId}><Glyph name="info"/><span>{children}</span></div>
}

export function useCountdown() {
  const [until, setUntil] = useState(0)
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    if (!until) return
    const id = window.setInterval(() => {
      const tick = Date.now()
      setNow(tick)
      if (tick >= until) setUntil(0)
    }, 250)
    return () => window.clearInterval(id)
  }, [until])
  function block(seconds: number) {
    const tick = Date.now()
    setNow(tick)
    setUntil(tick + (seconds || 4)*1000)
  }
  return { left: Math.max(0, Math.ceil((until-now)/1000)), block }
}

// Avoid duplicate POSTs between a key press and the following render.
export function useMutation() {
  const pending = useRef<AbortController>()
  const [busy, setBusy] = useState(false)
  useEffect(() => () => { pending.current?.abort() }, [])
  function start() {
    if (pending.current) return
    pending.current = new AbortController()
    setBusy(true)
    return pending.current.signal
  }
  function done(signal: AbortSignal) {
    if (signal !== pending.current?.signal || signal.aborted) return
    pending.current = undefined
    setBusy(false)
  }
  return { busy, start, done }
}

type AuthChange = (err: ChatError) => void

export function CreateDialog({ onClose, onCreated, onDenied }: {
  onClose(): void; onCreated(room: Room): void; onDenied: AuthChange
}) {
  const ref = useRef<HTMLDialogElement>(null)
  const nameRef = useRef<HTMLInputElement>(null)
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<ChatKey|undefined>()
  const {left,block} = useCountdown()
  const action = useMutation()
  useEffect(() => {
    const dialog = ref.current
    const initiator = document.activeElement
    if (!dialog) return
    dialog.showModal()
    nameRef.current?.focus({preventScroll:true})
    return () => {
      dialog.close()
      if (initiator instanceof HTMLElement && initiator.isConnected) initiator.focus({preventScroll:true})
    }
  }, [])
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (left || !name.trim() || action.busy) return
    if (codepoints(name.trim()) > 64) { setError('invalidName'); return }
    if (password && (codepoints(password) < 8 || codepoints(password) > 128)) { setError('passwordLength'); return }
    const signal = action.start()
    if (!signal) return
    setError(undefined)
    try {
      const {room} = await chatRequest<{room: Room}>(ROOMS, signal, { name: name.trim(), ...(password ? {password}: {}) })
      if (!signal.aborted) {
        setPassword('')
        onCreated(room)
      }
    } catch (e) {
      if (signal.aborted) return
      const err = asChatError(e)
      if (err.code === 'csrf') { setError('csrfExpired'); return }
      if (err.status === 401 || err.status === 403) { onDenied(err); return }
      if (err.status === 429) block(err.retryIn)
      else if (err.status === 409) setError('duplicateName')
      else if (err.status === 400 || err.status === 422) setError('badRequest')
      else setError('createUnknown')
    } finally { action.done(signal) }
  }
  return <dialog ref={ref} className="chat-dialog" aria-labelledby="mc-create-title" onCancel={e => {e.preventDefault(); onClose()}}>
    <header className="chat-dialog-head">
      <div className="chat-glyph-tile"><Glyph name="plus"/></div>
      <div><span className="chat-overline" aria-hidden="true">NEW CHANNEL</span><h2 id="mc-create-title">{ct('createHeading')}</h2></div>
      <button type="button" className="chat-icon-btn" aria-label={ct('leaveDialog')} onClick={onClose}><Glyph name="close"/></button>
    </header>
    <form onSubmit={submit} className="chat-form">
      <label htmlFor="mc-room-name">{ct('roomName')}</label>
      <input ref={nameRef} id="mc-room-name" data-testid="chat-room-name" autoComplete="off" required placeholder={ct('nameHint')} value={name} onChange={e=>setName(e.target.value)} maxLength={128}/>
      <label htmlFor="mc-create-pass">{ct('createPass')}</label>
      <input id="mc-create-pass" data-testid="chat-create-password" type="password" autoComplete="new-password" aria-describedby="mc-create-pass-hint" placeholder={ct('passPlaceholder')} value={password} onChange={e=>setPassword(e.target.value)} maxLength={256}/>
      <p className="chat-hint" id="mc-create-pass-hint">{ct('createPassHint')}</p>
      {(left>0 || error) && <Notice>{left ? ct('rateGeneric',left) : ct(error!)}</Notice>}
      <div className="chat-dialog-actions">
        <button className="chat-btn chat-btn-subtle" type="button" onClick={onClose}>{ct('cancel')}</button>
        <button className="chat-btn chat-btn-primary" type="submit" data-testid="chat-create-submit" disabled={action.busy || !!left || !name.trim()}><Glyph name="plus"/>{ct(action.busy?'creating':'createSubmit')}</button>
      </div>
    </form>
  </dialog>
}

export function LockedRoom({room, onUnlocked, onDenied}: {room: Room; onUnlocked(): void; onDenied: AuthChange}) {
  const [password, setPassword] = useState('')
  const [error,setError] = useState<ChatKey|undefined>()
  const field = useRef<HTMLInputElement>(null)
  const {left,block} = useCountdown()
  const action = useMutation()
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!password || left) return
    const signal = action.start()
    if (!signal) return
    setError(undefined)
    try {
      await chatRequest(ROOMS+'/'+room.id+'/unlock', signal, {password})
      if (!signal.aborted) { setPassword(''); onUnlocked() }
    } catch (e) {
      if (signal.aborted) return
      const err = asChatError(e)
      if (err.code === 'csrf') { setError('csrfExpired'); return }
      if ((err.status === 403 && err.code === 'wrong_password') || err.code === 'invalid_password') {
        setError('wrongPassword'); setPassword(''); field.current?.focus({preventScroll:true})
      } else if (err.status === 401 || err.status === 403 || err.status === 404) onDenied(err)
      else if (err.status === 429) { setPassword(''); block(err.retryIn) }
      else setError(err.status === 400 ? 'badRequest' : 'requestFailed')
    } finally { action.done(signal) }
  }
  return <section className="chat-feed">
    <RoomHeading room={room}><span className="chat-chip chat-chip-lock"><Glyph name="lock"/>{ct('locked')}</span></RoomHeading>
    <div className="chat-center chat-lock">
      <div className="chat-lock-box">
        <div className="chat-hero-symbol"><Glyph name="lock"/></div>
        <span className="chat-overline" aria-hidden="true">ACCESS CONTROL</span>
        <h3>{ct('lockHeading')}</h3>
        <p>{ct('lockHint')}</p>
        <form onSubmit={submit} className="chat-form">
          <label htmlFor="mc-unlock-pass">{ct('unlockPass')}</label>
          <input ref={field} type="password" id="mc-unlock-pass" data-testid="chat-unlock-password" autoComplete="off" required aria-invalid={error==='wrongPassword'||undefined} aria-describedby={error||left?'mc-unlock-feedback':undefined} value={password} placeholder={ct('passPlaceholder')} onChange={e=>{setPassword(e.target.value); if (error) setError(undefined)}} maxLength={256}/>
          {(left>0 || error) && <div id="mc-unlock-feedback"><Notice>{left ? ct('passwordWait',left) : ct(error!)}</Notice></div>}
          <button type="submit" data-testid="chat-unlock-submit" disabled={!password || action.busy || !!left} className="chat-btn chat-btn-primary">{ct(action.busy?'unlocking':'unlock')}<Glyph name="arrow"/></button>
        </form>
      </div>
    </div>
  </section>
}

export function RoomHeading({room, children}: {room: Room; children: ReactNode}) {
  return <header className="chat-room-head">
    <div className={'chat-room-stamp'+(room.protected?' is-protected':'')}><Glyph name={room.protected?'lock':'hash'}/></div>
    <div className="chat-room-identity">
      <span className="chat-overline" aria-label={ct('roomID')}>CHANNEL / {String(room.id).padStart(3,'0')}</span>
      <h2 dir="auto" title={room.name}>{room.name}</h2>
    </div>
    {children}
  </header>
}
