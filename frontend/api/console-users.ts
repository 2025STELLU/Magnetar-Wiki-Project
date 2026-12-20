import { wFetch } from '~util/fetch-util'

export interface Restriction {
  kind: 'ban' | 'mute' | 'edit' | 'rating' | 'login' | 'forum' | 'messages'
  enabled: boolean
  until: string | null
  reason?: string
}

export interface MemberIdentity {
  username: string
  wikidot_username: string
  email?: string
  superuser: boolean
  editable: boolean
  may_toggle: boolean
  last_login: string | null
  last_address: string
}
export interface MemberDetails {
  identity?: MemberIdentity
  roles: { id: number; name: string; held: boolean }[]
  sanctions: Restriction[]
  account: { display_name: string; bio: string; restrictions: Restriction[] } | null
}

export type MemberChange =
  | { action: 'username' | 'wikidot_username' | 'email'; value: string }
  | { action: 'superuser'; enabled: boolean }
  | { action: 'role'; role_id: number; enabled: boolean }
  | { action: 'profile'; display_name: string; bio: string }
  | { action: Restriction['kind']; enabled: boolean; until?: string; reason?: string }

export interface ConsoleMemberSelection {
  id: number
  username: string
  display_name: string
}

export function getMemberSelection(userId: number, signal: AbortSignal) {
  return wFetch<ConsoleMemberSelection>(`/pw-api/console/users/detail?selection=1&user_id=${userId}`, { signal })
}

export function getMemberDetails(userId: number) {
  return wFetch<MemberDetails>(`/pw-api/console/users/detail?user_id=${userId}`)
}

export function updateMember(userId: number, change: MemberChange) {
  return wFetch<{ ok: boolean }>('/pw-api/console/users/update', {
    method: 'POST',
    sendJson: true,
    body: { user_id: userId, ...change },
  })
}
