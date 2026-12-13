import { wFetch } from '~util/fetch-util'

export interface Restriction {
  kind: 'ban' | 'mute' | 'edit' | 'rating' | 'login' | 'forum' | 'messages'
  enabled: boolean
  until: string | null
  reason?: string
}

export interface MemberDetails {
  roles: { id: number; name: string; held: boolean }[]
  sanctions: Restriction[]
  account: { display_name: string; bio: string; restrictions: Restriction[] } | null
}

export type MemberChange =
  | { action: 'role'; role_id: number; enabled: boolean }
  | { action: 'profile'; display_name: string; bio: string }
  | { action: Restriction['kind']; enabled: boolean; until?: string; reason?: string }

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
