// From frontend/: npx ts-node -O '{"module":"CommonJS","jsx":"react"}' articles/file-uploader.test.ts
import { strict as assert } from 'assert'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import type { UserData } from '../api/user'
import AttachmentUploader from './file-uploader'

const label = 'Uploader:'
const render = (user?: Pick<UserData, 'type' | 'name'> | null) =>
  renderToStaticMarkup(createElement(AttachmentUploader, { user, label }))

const fixture = {
  type: 'normal' as const,
  name: '  <img onerror="test">  ',
  username: 'never-render-this-handle',
  urlName: 'never-create-this-link',
  id: 54321,
  email: 'not-in-list@example.invalid',
}
const row = render(fixture)
assert.match(row, /^<small class="w-file-uploader">Uploader: &lt;img onerror=&quot;test&quot;&gt;<\/small>$/)
assert.doesNotMatch(row, /never-render|never-create|54321|example\.invalid|<img|<a\b/)
assert.match(render({ type: 'wikidot', name: 'Archive user' }), /Archive user/)
assert.match(render({ type: 'bot', name: 'Archive bot' }), /Archive bot/)
for (const user of [undefined, null, { type: 'system', name: 'system' }, { type: 'anonymous', name: 'unknown' }, { type: 'normal', name: '   ' }] as const) {
  assert.equal(render(user), '')
}
