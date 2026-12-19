export type RecoveryDraft = { title: string; source: string; comment: string }

type Scope = { site: string; account: number; page: string; creating: boolean }
type Record = { savedAt: number; draft: RecoveryDraft }
type DraftStorage = Pick<Storage, 'length' | 'key' | 'getItem' | 'setItem' | 'removeItem'>

const prefix = 'magnetar.article-draft.v1.'
const ownerKey = prefix + 'owner'
const dataPrefix = prefix + 'record.'
const lifespan = 2 * 60 * 60 * 1000
const limit = 256 * 1024
const copies = 6

export function loginDraftAccount(config: string | undefined): number | undefined {
  if (!config) return undefined
  try {
    const u = JSON.parse(config)?.user
    if (u?.isActive === true &&
      (u.type === 'normal' || u.type === 'wikidot' || u.type === 'bot') &&
      Number.isSafeInteger(u.id) && u.id > 0) return u.id
  } catch { /* No authenticated server identity means no draft access. */ }
}

export function canRestoreArticleDraft(login: string | undefined, options: string | undefined, scope: Scope): boolean {
  if (loginDraftAccount(login) !== scope.account || !options) return false
  try {
    const data = JSON.parse(options)
    return data?.pageId === scope.page && data.isAnonymous === false &&
      (scope.creating ? data.canCreateHere === true : data.editable === true)
  } catch { return false }
}

export function sameRecoveryDraft(a: RecoveryDraft, b: RecoveryDraft): boolean {
  return a.title === b.title && a.source === b.source && a.comment === b.comment
}

function decode(raw: string | null, now: number): Record | null {
  if (raw === null || raw.length > limit || new TextEncoder().encode(raw).length > limit) return null
  try {
    const item = JSON.parse(raw)
    const value = item?.draft
    if (!Number.isSafeInteger(item?.savedAt) || item.savedAt > now ||
      item.savedAt <= now - lifespan || typeof value?.title !== 'string' ||
      typeof value.source !== 'string' || typeof value.comment !== 'string') return null
    return { savedAt: item.savedAt, draft: { title: value.title, source: value.source, comment: value.comment } }
  } catch { return null }
}

export function articleDraftRecovery(storage: DraftStorage, scope: Scope, now = Date.now) {
  if (!/^https?:\/\/[^/]+$/.test(scope.site) || !Number.isSafeInteger(scope.account) ||
    scope.account <= 0 || !scope.page || scope.page.length > 512) throw new Error('invalid article draft scope')
  const owner = JSON.stringify([scope.site, scope.account])
  const keyOwner = dataPrefix + owner + '.'
  const key = keyOwner + JSON.stringify([scope.page, scope.creating])
  const keys = () => Array.from({ length: storage.length }, (_, i) => storage.key(i))
      .filter((k): k is string => k !== null && k.startsWith(dataPrefix))

  // On an account change, remove only this feature's old keys, without reading old content.
  if (storage.getItem(ownerKey) !== owner) {
    keys().forEach(k => storage.removeItem(k))
    storage.setItem(ownerKey, owner)
  }
  const active = () => storage.getItem(ownerKey) === owner

  function prune() {
    const t = now()
    const items: { key: string; savedAt: number }[] = []
    for (const k of keys()) {
      if (!k.startsWith(keyOwner)) {
        storage.removeItem(k)
        continue
      }
      const value = decode(storage.getItem(k), t)
      if (!value) storage.removeItem(k)
      else if (k !== key) items.push({ key: k, savedAt: value.savedAt })
    }
    items.sort((a, b) => b.savedAt - a.savedAt).slice(copies - 1).forEach(x => storage.removeItem(x.key))
  }
  prune()

  function read(): Record | null {
    if (!active()) return null
    const raw = storage.getItem(key)
    const value = decode(raw, now())
    if (raw !== null && !value) storage.removeItem(key)
    return value
  }

  return {
    read,
    write(draft: RecoveryDraft): boolean {
      if (!active()) return false
      const value = JSON.stringify({ savedAt: now(), draft })
      // Cap bytes even for CJK, emoji, or escaped control characters.
      if (value.length > limit || new TextEncoder().encode(value).length > limit) return false
      const newCopy = storage.getItem(key) === null
      storage.setItem(key, value)
      if (newCopy) prune()
      return true
    },
    clear(expected?: RecoveryDraft) {
      if (!active()) return
      if (expected !== undefined) {
        const saved = read()
        if (!saved || !sameRecoveryDraft(saved.draft, expected)) return
      }
      storage.removeItem(key)
    },
  }
}
