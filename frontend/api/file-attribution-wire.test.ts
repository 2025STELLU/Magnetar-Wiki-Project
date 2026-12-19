// From frontend/: node -e "require('esbuild').buildSync({entryPoints:['api/file-attribution-wire.test.ts'],bundle:true,platform:'node',write:false}).outputFiles.forEach(f=>eval(f.text))"
import { strict as assert } from 'assert'
import { uploadFile } from './files'

type Capture = { path: string; headers: Record<string,string>; input: unknown }
const calls: Capture[] = []
let accepted = true
class FakeXHR {
  status = 200
  statusText = 'OK'
  readyState = 4
  responseText = ''
  response = ''
  upload = { addEventListener: () => undefined }
  private load?: () => void
  private info: Capture = {path: '', headers: {}, input: undefined}

  open(method: string, path: string) {
    assert.equal(method, 'POST')
    this.info.path = path
  }
  setRequestHeader(key: string, value: string) {
    this.info.headers[key] = value
  }
  addEventListener(event: string, fn: () => void) {
    if (event === 'load') this.load = fn
  }
  send(input: unknown) {
    this.info.input = input
    calls.push(this.info)
    this.response = this.responseText = accepted ? '{"attributionAccepted":true}' : '{"status":"ok"}'
    this.load?.()
  }
}
Object.defineProperty(globalThis, 'XMLHttpRequest', { configurable: true, value: FakeXHR })
Object.defineProperty(globalThis, 'document', { configurable: true, value: { cookie: 'magnetar_csrftoken=unit-test' } })

async function run() {
  const input = {} as File
  const metadata = { creator: '\u5b57 & 100%', sourceUrl: 'https://source.invalid/path?q=a%20b', license: 'CC-BY-4.0' }
  await uploadFile('page', input, '\u56fe.png', undefined, metadata)
  assert.equal(calls[0].path, '/pw-api/articles/page/files-attributed')
  assert.equal(calls[0].input, input)
  assert.equal(decodeURIComponent(calls[0].headers['X-File-Name']), '\u56fe.png')
  assert.deepEqual(JSON.parse(decodeURIComponent(calls[0].headers['X-File-Attribution'])), metadata)
  accepted = false
  await assert.rejects(uploadFile('page', input, '\u56fe.png', undefined, metadata), /not acknowledged/)
  await uploadFile('page', input, 'legacy.bin')
  assert.equal(calls[2].path, '/pw-api/articles/page/files')
  assert.equal(calls[2].headers['X-File-Attribution'], undefined)
}
run().catch(e => { console.error(e); process.exitCode = 1 })
