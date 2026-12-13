import { wFetch } from '../util/fetch-util'

export interface ConsoleRoleCategory {
  id: number
  name: string
  roles: number
}

export interface ConsoleRole {
  id: number
  slug: string
  name: string
  description: string
  category_id: number | null
  is_builtin: boolean
  is_staff: boolean
  may_set_staff: boolean
  is_level_role: boolean
  level: number
  permissions: string[]
  deny: string[]
}

export interface PermissionInfo {
  key: string
  description: string
  group: string
}

export interface RoleSaveBody {
  id?: number
  category_id?: number | null
  slug: string
  name: string
  description: string
  is_staff?: boolean
  permissions?: string[]
  deny?: string[]
}

export async function listRoles() {
  return await wFetch<{ roles: ConsoleRole[]; categories: ConsoleRoleCategory[]; may_grant: boolean }>(
    '/pw-api/console/roles/list'
  )
}

export async function listPermissions() {
  return await wFetch<{ permissions: PermissionInfo[] }>('/pw-api/console/roles/permissions')
}

export async function saveRole(body: RoleSaveBody) {
  return await wFetch<{ ok: boolean }>('/pw-api/console/roles/save', {
    method: 'POST',
    sendJson: true,
    body,
  })
}

export async function deleteRole(id: number) {
  return await wFetch<{ ok: boolean }>('/pw-api/console/roles/delete', {
    method: 'POST',
    sendJson: true,
    body: { id },
  })
}

export async function saveRoleCategory(body: { id?: number; name: string }) {
  return await wFetch<{ ok: boolean }>('/pw-api/console/roles/save_category', {
    method: 'POST',
    sendJson: true,
    body,
  })
}

export async function deleteRoleCategory(id: number) {
  return await wFetch<{ ok: boolean }>('/pw-api/console/roles/delete_category', {
    method: 'POST',
    sendJson: true,
    body: { id },
  })
}
