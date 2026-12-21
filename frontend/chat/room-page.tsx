import React, { useCallback, useEffect, useRef, useState } from 'react'
import { Conversation, EmptyState } from './conversation'
import { CreateDialog, LockedRoom, Notice } from './forms'
import { Glyph } from './icons'
import { ChatKey, ct } from './strings'
import { asChatError, ChatError, chatRequest, Directory, Room, ROOMS } from './wire'

function DirectoryPanel({data, selected, choose, create, reload, loading}: {
  data:Directory; selected:number|null; choose(id:number):void; create():void; reload():void; loading:boolean
}) {
  const [filter,setFilter] = useState('')
  const [expanded,setExpanded] = useState(false)
  const matches = data.rooms.filter(room=>room.name.toLocaleLowerCase().includes(filter.trim().toLocaleLowerCase()))
  return <aside className="chat-directory" aria-label={ct('rooms')} data-expanded={expanded?'yes':'no'}>
    <div className="chat-directory-head">
      <div><span className="chat-overline" aria-hidden="true">DIRECTORY</span><h2>{ct('rooms')} <span>{String(data.rooms.length).padStart(2,'0')}</span></h2></div>
      <button className="chat-icon-btn chat-refresh" aria-label={ct('refresh')} title={ct('refresh')} type="button" onClick={reload} disabled={loading} data-testid="chat-refresh"><Glyph name="refresh"/></button>
      <button className="chat-icon-btn chat-mobile-toggle" type="button" aria-label={ct(expanded?'collapse':'expand')} aria-controls="mc-room-list" aria-expanded={expanded} onClick={()=>setExpanded(x=>!x)}><Glyph name="down"/></button>
    </div>
    <div id="mc-room-list" className="chat-dir-body">
      {data.rooms.length>1 && <div className="chat-search"><Glyph name="search"/><input type="search" aria-label={ct('filter')} placeholder={ct('filter')} value={filter} onChange={e=>setFilter(e.target.value)}/></div>}
      <div className="chat-room-list">
        {matches.map(room => <button key={room.id} type="button" className="chat-room-row" data-testid="chat-room" data-room-id={room.id} aria-current={room.id===selected?'true':undefined}
          onClick={()=>{choose(room.id);setExpanded(false)}}>
          <span className="chat-row-symbol"><Glyph name={room.protected?'lock':'hash'}/></span><span className="chat-row-copy"><b dir="auto" title={room.name}>{room.name}</b><small>{ct(room.protected ? room.unlocked?'unlocked':'protected':'open')}</small></span>
          <span className="chat-active-square" aria-hidden="true"/>
        </button>)}
        {!matches.length && <p className="chat-room-none">{ct(data.rooms.length?'filterEmpty':'noResults')}</p>}
      </div>
    </div>
    {data.can_create && <div className="chat-create-wrap"><button type="button" className="chat-btn chat-create-btn" data-testid="chat-create" onClick={create}><Glyph name="plus"/>{ct('create')}</button></div>}
  </aside>
}

const emptyData: Directory = {rooms:[],user_id:0,can_create:false,can_send:false}

export default function RoomPage() {
  const shell = useRef<HTMLElement>(null)
  const [data,setData] = useState<Directory|null>(null)
  const [selected,setSelected] = useState<number|null>(null)
  const [roomDenied,setRoomDenied] = useState<number|null>(null)
  const [listError,setListError] = useState<ChatKey|undefined>()
  const [loading,setLoading] = useState(false)
  const [create,setCreate] = useState(false)
  const req = useRef<AbortController>()
  const suspended = useRef(false)

  useEffect(() => {
    const viewport = window.visualViewport
    if (!viewport) return
    let frame = 0
    const resize = () => {
      window.cancelAnimationFrame(frame)
      frame = window.requestAnimationFrame(() => {
        const style = shell.current?.style
        // On-screen keyboards resize the visual, not necessarily the layout, viewport.
        if (Math.abs(viewport.scale-1) < .01) style?.setProperty('--mc-visible-height', viewport.height+'px')
        else style?.removeProperty('--mc-visible-height')
      })
    }
    resize()
    viewport.addEventListener('resize', resize)
    return () => {window.cancelAnimationFrame(frame); viewport.removeEventListener('resize',resize)}
  }, [])
  const cancelList = useCallback(() => {req.current?.abort(); req.current=undefined; setLoading(false)}, [])
  const failAuth = useCallback((err:ChatError) => {
    cancelList()
    suspended.current=true
    setData(null);setSelected(null);setCreate(false);setRoomDenied(null)
    setListError(err.status===401?'signin':'forbidden')
  },[cancelList])
  const refresh = useCallback(async (manual=false) => {
    if (suspended.current && !manual) return
    if (manual) {suspended.current=false; setRoomDenied(null)}
    req.current?.abort()
    const controller = new AbortController(); req.current=controller
    if (manual) setListError(undefined)
    setLoading(true)
    try {
      const index = await chatRequest<Directory>(ROOMS,controller.signal)
      if (controller.signal.aborted) return
      if (!Array.isArray(index.rooms) || !Number.isSafeInteger(index.user_id) || index.user_id<=0) throw new Error('Unexpected room directory')
      setData(index)
      if (!index.can_create) setCreate(false)
      setSelected(id=>index.rooms.some(r=>r.id===id)?id:((index.rooms.find(r=>!r.protected||r.unlocked) || index.rooms[0])?.id ?? null))
      setListError(undefined)
    } catch (err) {
      if (controller.signal.aborted) return
      const e=asChatError(err)
      if (e.status===401 || e.status===403) failAuth(e)
      else if (e.status===404) {setData(null);setCreate(false);setSelected(null);suspended.current=true;setListError('unavailable')}
      else setListError('requestFailed')
    } finally {if (req.current===controller) { req.current=undefined;setLoading(false) }}
  }, [failAuth])
  useEffect(()=> {
    const visible = () => {if (!document.hidden) void refresh(); else req.current?.abort()}
    const hide = () => {req.current?.abort()}
    const restore = (event: PageTransitionEvent) => {if (event.persisted) visible()}
    const timer = window.setInterval(()=>{if (!document.hidden && navigator.onLine && !req.current) void refresh()},45000)
    if (!document.hidden) void refresh()
    document.addEventListener('visibilitychange',visible)
    window.addEventListener('online',visible)
    window.addEventListener('pagehide',hide)
    window.addEventListener('pageshow',restore)
    return ()=>{req.current?.abort();window.clearInterval(timer);document.removeEventListener('visibilitychange',visible);window.removeEventListener('online',visible); window.removeEventListener('pagehide',hide);window.removeEventListener('pageshow',restore)}
  },[refresh])
  const denied = useCallback((err:ChatError) => {
    if (err.status === 401) {failAuth(err);return}
    cancelList()
    if (err.code==='room_locked') setData(prev=>prev?{...prev,rooms:prev.rooms.map(r=>r.id===selected?{...r,protected:true,unlocked:false}:r)}:prev)
    else setRoomDenied(selected)
  }, [selected,failAuth,cancelList])
  const unlock = () => {
    cancelList()
    setData(prev=>prev?{...prev,rooms:prev.rooms.map(r=>r.id===selected?{...r,unlocked:true}:r)}:prev)
    setRoomDenied(null)
  }
  const created = (room: Room) => {
    cancelList()
    setData(prev=>prev?{...prev,rooms:[room,...prev.rooms.filter(x=>x.id!==room.id)]}:prev)
    setCreate(false);setSelected(room.id);setRoomDenied(null);setListError(undefined)
  }
  const cannotCreate = (err:ChatError) => {
    if (err.status===401) {failAuth(err);return}
    cancelList()
    setCreate(false);setData(prev=>prev?{...prev,can_create:false}:prev);void refresh()
  }
  const cannotSend = () => {
    cancelList()
    setData(prev=>prev?{...prev,can_send:false}:prev)
  }
  const room = data?.rooms.find(r=>r.id===selected)
  return <main className="chat-shell" ref={shell}>
    <header className="chat-masthead">
      <div className="chat-brand"><div className="chat-brandmark" aria-hidden="true"><img alt="" width="39" height="39" src="/-/static/images/magnetar-mark.svg"/></div>
        <div><span className="chat-overline">MAGNETAR <b>/</b> COMMS</span><h1>{ct('title')}</h1></div></div>
      <a href="/" className="chat-home"><span aria-hidden="true">←</span> {ct('home')}</a>
    </header>
    <div className="chat-console">
      <DirectoryPanel key={data?.user_id ?? 0} data={data ?? emptyData} loading={loading} selected={selected} choose={id=>{setSelected(id);setRoomDenied(null)}} create={()=>setCreate(true)} reload={()=>void refresh(true)}/>
      {room && data ? (
        roomDenied === room.id ? <section className="chat-feed chat-center"><EmptyState title={ct('unavailableRoom')} kind="info"/><button type="button" className="chat-btn chat-btn-subtle" onClick={()=>void refresh(true)}>{ct('retry')}</button></section>
        : room.protected && !room.unlocked ? <LockedRoom key={'lock-'+data.user_id+'-'+room.id} room={room} onDenied={denied} onUnlocked={unlock}/>
        : <Conversation key={data.user_id+'-'+room.id} room={room} self={data.user_id} canSend={data.can_send} onDenied={denied} onCannotSend={cannotSend}/>
      ) : <section className="chat-feed chat-center">
        {listError && !data ? <><EmptyState title={ct(listError)} kind="info"/>{listError==='signin'
        ? <a href="/-/login?to=%2F-%2Fchat" className="chat-btn chat-btn-primary">{ct('signinLink')}</a>
        : <button type="button" className="chat-btn chat-btn-subtle" onClick={()=>void refresh(true)}>{ct('retry')}</button>}</>
        : <EmptyState title={ct(!data?'loading':data.rooms.length?'pickRoom':'noRooms')} hint={data?ct(data.rooms.length?'pickHint':data.can_create?'createFirst':'waitFirst'):undefined} kind="radio"/>}
      </section>}
    </div>
    {listError && data && <div className="chat-global-notice"><Notice>{ct(listError)}</Notice></div>}
    <footer className="chat-system-line" aria-hidden="true"><span>MAGNETAR NETWORK</span><i/><span>F0921 / COMMS</span></footer>
    {create && data?.can_create && <CreateDialog onClose={()=>setCreate(false)} onCreated={created} onDenied={cannotCreate}/>}
  </main>
}
