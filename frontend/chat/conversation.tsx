import React, { FormEvent, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { language } from '~util/i18n'
import { Glyph } from './icons'
import { Notice, RoomHeading, useCountdown, useMutation } from './forms'
import { followRoom, LinkState } from './live'
import { ChatKey, ct } from './strings'
import { asChatError, ChatError, chatRequest, codepoints, MAX_BODY, MAX_ROWS, mergeMessages, Message, Room, ROOMS } from './wire'

function shortName(name: string) { return Array.from(name.trim())[0]?.toLocaleUpperCase() || '?' }
function validTime(str: string) { const value = new Date(str); return Number.isFinite(+value) ? value : null }
const dayKey = (value: Date) => value.getFullYear()+'-'+(value.getMonth()+1)+'-'+value.getDate()

export const EmptyState = ({title,hint,kind='chat'}:{title:string; hint?:string; kind?:'chat'|'radio'|'hash'|'info'}) =>
  <div className="chat-empty"><div className="chat-hero-symbol"><Glyph name={kind}/></div><h3>{title}</h3>{hint && <p>{hint}</p>}</div>

export function Conversation({room, self, canSend, onDenied, onCannotSend}: {
  room: Room; self:number; canSend:boolean; onDenied(err: ChatError):void; onCannotSend():void
}) {
  const [rows,setRows] = useState<Message[]>([])
  const [loaded,setLoaded] = useState(false)
  const [link,setLink] = useState<LinkState>('connecting')
  const [draft,setDraft] = useState('')
  const [problem,setProblem] = useState<ChatKey|undefined>()
  const [unread,setUnread] = useState(false)
  const scroll = useRef<HTMLDivElement>(null)
  const stick = useRef(true)
  const draftRef = useRef<HTMLTextAreaElement>(null)
  const {left,block} = useCountdown()
  const action = useMutation()
  const datefmt = useMemo(() => {
    const lang = language() === 'en' ? 'en' : 'zh-CN'
    return {
      time: new Intl.DateTimeFormat(lang, {hour:'2-digit',minute:'2-digit',hourCycle:'h23'}),
      date: new Intl.DateTimeFormat(lang, {year:'numeric',month:'short',day:'numeric'}),
      full: new Intl.DateTimeFormat(lang, {dateStyle:'medium',timeStyle:'medium'}),
    }
  }, [])
  const addRows = useCallback((batch: Message[]) => {
    if (!batch.length) return
    setRows(prev => mergeMessages(prev,batch,room.id))
  }, [room.id])
  useEffect(() => followRoom(room.id,{
    onRows:batch => { addRows(batch); setLoaded(true) },
    onLink:setLink, onDenied,
  }),[room.id,addRows,onDenied])
  useLayoutEffect(() => {
    const box = scroll.current
    if (!box) return
    if (stick.current) { box.scrollTop=box.scrollHeight; setUnread(false) }
    else if (rows.length) setUnread(true)
  },[rows])
  const onScroll = () => {
    const box = scroll.current
    if (!box) return
    const near = box.scrollHeight-box.scrollTop-box.clientHeight < 40
    stick.current=near
    if (near) setUnread(false)
  }
  const toEnd = () => {
    const box = scroll.current
    if (box) box.scrollTop=box.scrollHeight
    stick.current=true; setUnread(false)
  }
  const send = async (e?: FormEvent) => {
    e?.preventDefault()
    const text = draft.trim()
    if (!canSend || !text || left || !loaded) return
    if (codepoints(text)> MAX_BODY) { setProblem('tooLong'); return }
    if (!navigator.onLine) { setProblem('offlineSubmit'); return }
    const signal = action.start()
    if (!signal) return
    const previous = draft
    setProblem(undefined)
    try {
      const { message } = await chatRequest<{message:Message}>(ROOMS+'/'+room.id+'/messages',signal,{body:text})
      if (signal.aborted) return
      toEnd()
      addRows([message])
      setDraft(value=>value===previous?'':value)
      if (document.activeElement === document.body || document.activeElement?.getAttribute('data-testid') === 'chat-send') draftRef.current?.focus({preventScroll:true})
    } catch (err) {
      if (signal.aborted) return
      const e = asChatError(err)
      if (e.code==='csrf') setProblem('csrfExpired')
      else if (e.status===401 || e.status===404 || (e.status===403 && e.code==='room_locked')) onDenied(e)
      else if (e.status===403) onCannotSend()
      else if (e.status===429) block(e.retryIn)
      else if (e.code==='duplicate_message') setProblem('duplicate')
      else if (e.status===400 || e.status===413 || e.status===422) setProblem('badRequest')
      else setProblem('sentUnknown')
    } finally { action.done(signal) }
  }
  const count = codepoints(draft)
  let priorDay = ''
  const now = new Date()
  const yesterday = new Date(now); yesterday.setDate(now.getDate()-1)
  return <section className="chat-feed">
    <RoomHeading room={room}>
      <span role="status" data-testid="chat-link-state" data-state={link} className="chat-chip chat-link"><i/>{ct(link)}</span>
    </RoomHeading>
    <div className="chat-timeline-wrap">
      <div ref={scroll} className="chat-timeline" onScroll={onScroll} tabIndex={0} role="log" aria-label={ct('messages')} aria-live={loaded?'polite':'off'} aria-relevant="additions" aria-atomic="false" data-testid="chat-log">
      {rows.length>=MAX_ROWS && <div className="chat-history-bound">{ct('limitedLog',MAX_ROWS)}</div>}
      {!rows.length && <EmptyState title={ct(loaded?'noMessages':'loadingHistory')} hint={loaded?ct(canSend?'firstMessage':'firstRead'):undefined}/>}
      {rows.map(row => {
        const d = validTime(row.created_at)
        const key = d ? dayKey(d) : ''
        const divide = d && priorDay !== key
        priorDay = key
        const own = row.user_id===self
        return <React.Fragment key={row.id}>
          {divide && <div className="chat-date"><span>{key===dayKey(now)?ct('today'):key===dayKey(yesterday)?ct('yesterday'):datefmt.date.format(d!)}</span></div>}
          <article className={'chat-message'+(own?' chat-message-self':'')} data-message-id={row.id} data-testid="chat-message">
            <div className={'chat-avatar chat-color-'+((row.user_id%5+5)%5)} aria-hidden="true">{shortName(row.username)}</div>
            <div className="chat-message-main"><header><b dir="auto">{row.username}</b>{own && <small>{ct('self')}</small>}{d && <time dateTime={row.created_at} title={datefmt.full.format(d)}>{datefmt.time.format(d)}</time>}</header>
              <p dir="auto" data-testid="chat-message-text">{row.body}</p>
            </div>
          </article>
        </React.Fragment>
      })}
      </div>
      {unread && <button type="button" className="chat-btn chat-jump" onClick={toEnd}><Glyph name="down"/>{ct('newMessages')} · {ct('jumpLatest')}</button>}
    </div>
    {canSend ? <form className="chat-compose" onSubmit={send}>
      {(left>0 || problem) && <Notice>{left ? ct('rateWait',left) : ct(problem!)}</Notice>}
      {(link==='offline' || link==='reconnecting') && !problem && !left && <Notice testId="chat-network-notice">{ct('networkHelp')}</Notice>}
      <label htmlFor="mc-draft" className="chat-sr">{ct('input')}</label>
      <textarea ref={draftRef} id="mc-draft" rows={2} data-testid="chat-message-body" placeholder={ct('placeholder')} value={draft}
        maxLength={MAX_BODY*2} aria-invalid={count>MAX_BODY||undefined} aria-describedby="mc-input-hint" onChange={e=>{setDraft(e.target.value); if (problem) setProblem(undefined)}}
        onKeyDown={e=>{if (e.key==='Enter' && !e.shiftKey && !e.altKey && !e.nativeEvent.isComposing && e.nativeEvent.keyCode!==229) {e.preventDefault(); void send()}}}/>
      <div className="chat-compose-foot">
        <span id="mc-input-hint" className="chat-key-hint">{ct('composerKeys')}</span>
        <span className={'chat-counter'+(count>MAX_BODY?' chat-counter-over':'')}>{ct('maxUsed',count)}</span>
        <button className="chat-btn chat-btn-primary" type="submit" data-testid="chat-send" disabled={action.busy || !!left || !draft.trim() || count>MAX_BODY || !loaded || link==='offline'}>
          <Glyph name="send"/>{ct(action.busy?'sending':'send')}
        </button>
      </div>
    </form> : <div className="chat-readonly"><Glyph name="shield"/>{ct('sendDenied')}</div>}
  </section>
}
