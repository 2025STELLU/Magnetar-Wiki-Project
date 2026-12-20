// Run after installing frontend dependencies: node tools/acceptance/nebula-daypart.cjs
const assert = require('node:assert/strict')
const { createRequire } = require('node:module')
const path = require('node:path')
const frontend = path.resolve(__dirname, '../../frontend')
const esbuild = createRequire(path.join(frontend, 'package.json'))('esbuild')
const compiled = esbuild.buildSync({
  absWorkingDir: frontend, entryPoints: ['util/nebula-daypart.ts'],
  format: 'cjs', bundle: true, write: false,
})
const target = { exports: {} }
new Function('module', 'exports', compiled.outputFiles[0].text)(target, target.exports)
const { nebulaDaypart, startNebulaDaypart } = target.exports
assert.deepEqual([0, 4, 5, 7, 8, 16, 17, 19, 20, 23].map(nebulaDaypart), [
  'night','night','dawn','dawn','day','day','dusk','dusk','night','night',
])
const docEvents = {}, winEvents = {}
const header = { dataset: {} }
let hour = 5, tick
global.document = { hidden: false, addEventListener(name, f) { docEvents[name] = f } }
global.window = {
  addEventListener(name, f) { winEvents[name] = f },
  setInterval(f, ms) { assert.equal(ms, 30000); tick = f },
}
const Date0 = global.Date
global.Date = class extends Date0 { getHours() { return hour } }
try {
  startNebulaDaypart(header)
  assert.equal(header.dataset.nebulaDaypart, 'dawn')
  hour = 8; tick()
  assert.equal(header.dataset.nebulaDaypart, 'day')
  document.hidden = true; hour = 17; tick()
  assert.equal(header.dataset.nebulaDaypart, 'day')
  document.hidden = false; docEvents.visibilitychange()
  assert.equal(header.dataset.nebulaDaypart, 'dusk')
  hour = 20; winEvents.pageshow()
  assert.equal(header.dataset.nebulaDaypart, 'night')
} finally {
  global.Date = Date0
}
console.log('PASS local theme clock bounds, background, visibility and page restore')
