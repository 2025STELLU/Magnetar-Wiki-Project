// Client invariants only; the storage, endpoints and two-client suite run separately.
const assert = require('node:assert/strict')
const { setImmediate: tick } = require('node:timers/promises')
const { createRequire } = require('node:module')
const path = require('node:path')
const frontend = path.resolve(__dirname, '../../frontend')
const esbuild = createRequire(path.join(frontend, 'package.json'))('esbuild')
function load(entry) {
  const target = { exports: {} }
  const out = esbuild.buildSync({ absWorkingDir: frontend, entryPoints:[entry],format:'cjs',bundle:true,write:false })
  new Function('module','exports',out.outputFiles[0].text)(target,target.exports)
  return target.exports
}
const { mergeMessages, MAX_ROWS, codepoints, retrySeconds } = load('chat/wire.ts')
const { followRoom } = load('chat/live.ts')
const row = (id,room_id=3)=>({id, room_id})
const list = [row(2), row(4)]
assert.strictEqual(mergeMessages(list,[row(4),row(8,6),row(-1),row(0.75)],3),list)
assert.deepEqual(mergeMessages(list,[row(3),row(5),row(4)],3).map(r=>r.id),[2,3,4,5])
const window = mergeMessages([],Array.from({length:MAX_ROWS+9},(_,i)=>row(i+1)),3)
assert.deepEqual([window.length,window[0].id,window.at(-1).id],[MAX_ROWS,10,MAX_ROWS+9])
assert.equal(codepoints('a🪐b'),3)
assert.equal(retrySeconds('4'),4)
const now = Date.UTC(2026,11,20)
assert.equal(retrySeconds(new Date(now+15000).toUTCString(),now),15)
assert.deepEqual(['bad','0',''].map(x=>retrySeconds(x,now)),[0,0,0])

const doc = Object.assign(new EventTarget(),{hidden:false})
const win = new EventTarget()
Object.defineProperty(globalThis,'document',{value:doc,configurable:true})
Object.defineProperty(globalThis,'window',{value:win,configurable:true})
const net = {onLine:true}
Object.defineProperty(globalThis,'navigator',{value:net,configurable:true})
const pending = []
global.fetch = (uri,params)=>new Promise((resolve,reject)=>pending.push({uri,params,resolve,reject}))
const complete = (idx,msgs,status=200, code='')=>pending[idx].resolve(new Response(JSON.stringify(status===200?{messages:msgs}:{code}),{status,headers:{'Content-Type':'application/json'}}))
const wait = async check=>{for(let i=0;i<100;i++){if(check())return;await tick()} throw Error('Condition not reached')}
async function run() {
  let log=[], links=[], denied=[]
  const stop = followRoom(3,{onRows:r=>{log=mergeMessages(log,r,3)},onLink:s=>links.push(s),onDenied:e=>{denied.push(e.status);log=[]}})
  await wait(()=>pending.length===1); assert.equal(pending[0].uri,'/pw-api/chat/rooms/3/messages')
  complete(0,[row(2),row(5)])
  await wait(()=>pending.length===2)
  assert.match(pending[1].uri,/after=5&wait=1$/)
  // A POST may return before a preceding peer message has reached this reader.
  log=mergeMessages(log,[row(8)],3)
  complete(1,[row(6),row(8)])
  await wait(()=>pending.length===3)
  assert.deepEqual(log.map(r=>r.id),[2,5,6,8]);assert.match(pending[2].uri,/after=8&wait=1$/)
  doc.hidden=true;doc.dispatchEvent(new Event('visibilitychange'))
  assert.equal(pending[2].params.signal.aborted,true)
  complete(2,[row(11)])
  await tick();assert.deepEqual(log.map(r=>r.id),[2,5,6,8])
  doc.hidden=false;doc.dispatchEvent(new Event('visibilitychange'))
  await wait(()=>pending.length===4);assert.match(pending[3].uri,/after=8&wait=1$/)
  complete(3,[row(9),row(10),row(11)])
  await wait(()=>pending.length===5);assert.deepEqual(log.map(r=>r.id),[2,5,6,8,9,10,11])
  net.onLine=false;win.dispatchEvent(new Event('offline'));assert.equal(pending[4].params.signal.aborted,true)
  complete(4,[]);net.onLine=true;win.dispatchEvent(new Event('online'))
  await wait(()=>pending.length===6);assert.match(pending[5].uri,/after=11&wait=1$/)
  complete(5,[],403,'room_locked');await wait(()=>denied.length===1)
  win.dispatchEvent(new Event('online'));await tick()
  assert.equal(pending.length,6);assert.deepEqual(denied,[403]);assert.deepEqual(log,[])
  assert.ok(links.includes('live') && links.includes('offline') && links.includes('paused'))
  stop()
  const close = followRoom(4,{onRows(){},onLink(){},onDenied(){}})
  await wait(()=>pending.length===7);assert.match(pending[6].uri,/rooms\/4\/messages$/)
  complete(6,[]);await wait(()=>pending.length===8)
  assert.match(pending[7].uri,/after=0&wait=1$/)
  close();assert.equal(pending[7].params.signal.aborted,true)
  complete(7,[row(1,4)]);await tick();assert.equal(pending.length,8)
  console.log('PASS: initial/sliced history, send-echo race, dedup, bounded log, room isolation, UTF-32 counts, Retry-After, hidden/offline cancellation, cursor resume, revocation and unmount')
}
run().catch(err=>{console.error(err);process.exitCode=1})
