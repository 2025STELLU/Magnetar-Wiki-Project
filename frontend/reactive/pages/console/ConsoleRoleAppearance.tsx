import * as React from 'react'
import { RoleAppearance } from '~api/console-roles'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

export const emptyRoleAppearance: RoleAppearance = {
  group_votes: false,
  votes_title: '',
  inline_visual_mode: 'hidden',
  profile_visual_mode: 'hidden',
  color: '',
  badge_text: '',
  badge_bg: '',
  badge_text_color: '',
  badge_show_border: false,
}

export function ConsoleRoleAppearance({
  value,
  onChange,
  icon,
  selectedIcon,
  onIcon,
  disabled,
}: {
  value: RoleAppearance
  onChange: (value: RoleAppearance) => void
  icon: string
  selectedIcon?: File | null
  onIcon: (file?: File | null) => void
  disabled: boolean
}) {
  const input = React.useRef<HTMLInputElement>(null)
  const display = t('console.role_appearance.title')
  const modes = (key: 'inline_visual_mode' | 'profile_visual_mode', values: string[]) => (
    <Styled.Field>
      <Styled.Label htmlFor={'appearance-' + key}>{t('console.role_appearance.' + key)}</Styled.Label>
      <Styled.Input as="select" id={'appearance-' + key} value={value[key]} onChange={e => onChange({ ...value, [key]: e.target.value })}>
        {values.map(v => (
          <option key={v} value={v}>
            {t('console.role_appearance.' + v)}
          </option>
        ))}
      </Styled.Input>
    </Styled.Field>
  )
  const text = (key: 'votes_title' | 'badge_text' | 'badge_bg' | 'badge_text_color' | 'color', max: number) => (
    <Styled.Field>
      <Styled.Label htmlFor={'appearance-' + key}>{t('console.role_appearance.' + key)}</Styled.Label>
      <Styled.Input
        id={'appearance-' + key}
        value={value[key]}
        maxLength={max}
        placeholder={max === 64 ? '#4c81cc' : undefined}
        onChange={e => onChange({ ...value, [key]: e.target.value })}
      />
    </Styled.Field>
  )
  const check = (key: 'group_votes' | 'badge_show_border') => (
    <Styled.Field>
      <label>
        <input type="checkbox" checked={value[key]} onChange={e => onChange({ ...value, [key]: e.target.checked })} />{' '}
        {t('console.role_appearance.' + key)}
      </label>
    </Styled.Field>
  )
  return (
    <Styled.SettingsSection disabled={disabled}>
      <legend>{display}</legend>
      {modes('inline_visual_mode', ['hidden', 'badge', 'icon'])}
      {modes('profile_visual_mode', ['hidden', 'badge', 'status'])}
      {text('badge_text', 120)}
      {text('badge_bg', 64)}
      {text('badge_text_color', 64)}
      {check('badge_show_border')}
      {check('group_votes')}
      {text('votes_title', 120)}
      {text('color', 64)}
      <Styled.Field>
        <Styled.Label htmlFor="role-icon">{t('console.role_appearance.icon_label')}</Styled.Label>
        {icon && selectedIcon !== null && <img src={icon} alt="" width={32} height={32} style={{ objectFit: 'contain' }} />}
        <Styled.Input id="role-icon" type="file" accept=".svg,image/svg+xml" ref={input} onChange={e => onIcon(e.target.files?.[0])} />
        {((icon && selectedIcon === undefined) || selectedIcon) && (
          <Styled.Button
            type="button"
            onClick={() => {
              if (input.current) input.current.value = ''
              onIcon(icon ? null : undefined)
            }}
          >
            {t('console.icons.clear')}
          </Styled.Button>
        )}
        {selectedIcon === null && (
          <Styled.Button type="button" onClick={() => onIcon(undefined)}>
            {t('console.icons.undo')}
          </Styled.Button>
        )}
      </Styled.Field>
    </Styled.SettingsSection>
  )
}
