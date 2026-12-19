// Run after installing the existing frontend dependencies:
// node tools/acceptance/date-format.cjs
const assert = require('node:assert/strict')
const { createRequire } = require('node:module')
const path = require('node:path')
const frontend = path.resolve(__dirname, '../../frontend')
const esbuild = createRequire(path.join(frontend, 'package.json'))('esbuild')
const compiled = esbuild.buildSync({
  absWorkingDir: frontend,
  entryPoints: ['util/date-format.ts'],
  tsconfig: 'tsconfig.json',
  format: 'cjs',
  platform: 'node',
  bundle: true,
  write: false,
})
const target = { exports: {} }
new Function('module', 'exports', compiled.outputFiles[0].text)(target, target.exports)
const formatDate = target.exports.default
const at = hour => new Date(2026, 11, 19, hour, 5, 9)
assert.deepEqual([0, 11, 12, 13, 23].map(hour => formatDate(at(hour), '%r %P %C')), [
  '12:05:09 AM am 20',
  '11:05:09 AM am 20',
  '12:05:09 PM pm 20',
  '01:05:09 PM pm 20',
  '11:05:09 PM pm 20',
])
assert.equal(formatDate(at(12), '%s'), String(at(12).getTime() / 1000))
assert.equal(formatDate(at(12)), '2026.12.19 12:05')
console.log('PASS date format')
