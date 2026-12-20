import { wFetch } from '../util/fetch-util'

export interface SiteSettingsData {
  slug: string
  title: string
  headline: string
  domain: string
  media_domain: string
  home_page: string
  footer_license: string
  signup_notice: string
  password_help: string
  email_policy: string
  language: string
  time_zone: string
  theme_id: number | null
  system_theme_id: number | null
  rating_mode: string
  create_tags: string
  default_role_id?: number | null
  verified_role_id?: number | null
}

export interface ThemeOption {
  id: number
  name: string
  slug: string
}

export interface LanguageOption {
  tag: string
  name: string
}

export type SiteIcons = { icon: string; auth_icon: string }

export interface SiteSettingsResponse {
  can_change_addresses: boolean
  site: Omit<SiteSettingsData, 'rating_mode' | 'create_tags' | 'default_role_id' | 'verified_role_id'> & SiteIcons
  settings: Pick<SiteSettingsData, 'rating_mode' | 'create_tags'>
  roles: {
    default_role_id: number | null
    verified_role_id: number | null
    choices: { id: number; name: string }[]
  } | null
  themes: ThemeOption[]
  languages: LanguageOption[]
  rating_modes: string[]
  tag_modes: string[]
  email_policies: string[]
}

export interface SaveSiteSettingsResult {
  ok: boolean
  warning?: string
}

export async function getSiteSettings() {
  return await wFetch<SiteSettingsResponse>('/pw-api/console/site/settings')
}

export async function saveSiteSettings(s: SiteSettingsData) {
  return await wFetch<SaveSiteSettingsResult>('/pw-api/console/site/settings', {
    method: 'POST',
    sendJson: true,
    body: s,
  })
}


export async function saveSiteIcon(key: keyof SiteIcons, icon: File | null) {
  const body = new FormData()
  if (icon) body.set(key, icon)
  else body.set('clear_' + key, '1')
  return await wFetch<SiteIcons>('/pw-api/console/site/icons', { method: 'POST', body })
}

export interface MembershipPasswordStatus {
  enabled: boolean
  legacy: boolean
  role_id: number | null
  choices: { id: number; name: string }[]
}

export const getMembershipPasswordStatus = () => wFetch<MembershipPasswordStatus>('/pw-api/console/site/join_password')

export function changeMembershipPassword(body: { action: 'disable' } | { action: 'replace'; role_id: number; password: string }) {
  return wFetch<{ ok: boolean }>('/pw-api/console/site/join_password', { method: 'POST', sendJson: true, body })
}
