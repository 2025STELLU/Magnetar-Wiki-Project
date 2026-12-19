// Run after installing frontend dependencies: node tools/acceptance/editor-draft-recovery.cjs
const assert = require('node:assert/strict')
const { createRequire } = require('node:module')
const path = require('node:path')
const frontend = path.resolve(__dirname, '../../frontend')
const esbuild = createRequire(path.join(frontend, 'package.json'))('esbuild')
const built = esbuild.buildSync({
  absWorkingDir: frontend, entryPoints: ['articles/draft-recovery.ts'],
  tsconfig: 'tsconfig.json', format: 'cjs', platform: 'node', bundle: true, write: false,
})
const target = { exports: {} }
new Function('module', 'exports', built.outputFiles[0].text)(target, target.exports)
const { articleDraftRecovery, loginDraftAccount, sameRecoveryDraft } = target.exports

const base = { site: 'https://wiki.example.invalid', account: 123, page: 'sandbox:page', creating: false }
class Memory {
  constructor() { this.values = new Map(); this.reads = [] }
  get length() { return this.values.size }
  key(i) { return [...this.values.keys()][i] ?? null }
  getItem(k) { this.reads.push(k); return this.values.get(k) ?? null }
  setItem(k, v) { this.values.set(k, v) }
  removeItem(k) { this.values.delete(k) }
}
const scope = new Memory()
scope.setItem('other-feature', 'untouched')
let time = 10000000
const now = () => time
const example = { title: '纪要', source: 'raw + heading\r\n⛄', comment: 'raw edit note' }
for (const user of [null, {}, {type:'anonymous',id:123,isActive:true}, {type:'normal',id:'123',isActive:true}, {type:'normal',id:123,isActive:false}, {type:'normal',id: 0,isActive:true}]) {
  assert.equal(loginDraftAccount(JSON.stringify({ user })), undefined)
}
assert.equal(loginDraftAccount('broken'), undefined)
assert.equal(loginDraftAccount(JSON.stringify({user:{type:'normal',id:123,isActive:true}})), 123)
assert.equal(loginDraftAccount(JSON.stringify({user:{type:'wikidot',id:123,isActive:true}})), 123)
const a = articleDraftRecovery(scope, base, now)
assert.equal(a.read(), null)
assert.equal(a.write(example), true)
assert.deepEqual(articleDraftRecovery(scope, base, now).read().draft, example)
assert.equal(articleDraftRecovery(scope, { ...base, page:'sandbox:other' }, now).read(), null)
assert.equal(articleDraftRecovery(scope, { ...base, creating:true }, now).read(), null)
assert.equal(sameRecoveryDraft(example, {...example}), true)
assert.equal(sameRecoveryDraft(example, {...example, source:'other'}), false)
assert.equal(a.write({ ...example, source:'星'.repeat(100000) }), false, 'limit is UTF-8 bytes, not JS code units')
assert.deepEqual(a.read().draft, example, 'a rejected write retains the last good draft')
a.clear({ ...example, comment:'different' })
assert.deepEqual(a.read().draft, example)
a.clear(example)
assert.equal(a.read(), null)
assert.equal(a.write(example), true)
time += 2 * 60 * 60 * 1000
assert.equal(a.read(), null, 'expires at 2 hours, not on the next day')
for (let i=0; i<10; ++i) {
  time++
  articleDraftRecovery(scope, { ...base, page:'sandbox:cell'+i }, now).write(example)
}
assert.ok([...scope.values.keys()].filter(k=>k.includes('.record.')).length <= 6)
scope.reads.length = 0
const b = articleDraftRecovery(scope, { ...base, account:456 }, now)
assert.equal(scope.reads.some(k=>k.includes('123') && k.includes('.record.')), false, "new user never reads old user's record")
assert.equal(b.read(), null)
assert.equal(a.read(), null, 'old page controller cannot read after account switch')
assert.equal(a.write(example), false)
assert.equal(scope.getItem('other-feature'), 'untouched')
assert.equal(b.write(example), true)
articleDraftRecovery(scope, { ...base, site:'https://wiki-other.example.invalid', account:456 }, now)
assert.equal(b.read(), null)
assert.throws(() => articleDraftRecovery({ getItem(){throw Error('blocked browser storage')} }, base, now), /blocked browser storage/)
console.log('PASS draft recovery storage isolation, exact raw source, limits, expiry, scoped delete and failed-write retention')
