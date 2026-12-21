import { t } from './i18n'

// Only enhance trusted account controls, never fields in article content.
export function makePasswordToggle() {
  document.querySelectorAll<HTMLInputElement>('body.wikit-page .mw-account .form-row input[type="password"]').forEach(input => {
    let wrap = input.closest('.mw-secret')
    if (wrap?.querySelector('.mw-reveal')) return
    if (!wrap) {
      wrap = document.createElement('div')
      wrap.className = 'mw-secret'
      input.before(wrap)
      wrap.append(input)
    }
    const toggle = document.createElement('button')
    toggle.className = 'mw-reveal'
    toggle.type = 'button'
    toggle.setAttribute('aria-controls', input.id)
    toggle.setAttribute('aria-pressed', 'false')
    toggle.setAttribute('aria-label', t('account.show-password'))
    toggle.title = t('account.show-password')
    const icon = document.createElement('i')
    icon.className = 'fas fa-eye'
    icon.setAttribute('aria-hidden', 'true')
    toggle.append(icon)
    const mask = (visible: boolean) => {
      input.type = visible ? 'text' : 'password'
      toggle.setAttribute('aria-pressed', String(visible))
      toggle.title = t(visible ? 'account.hide-password' : 'account.show-password')
      icon.className = 'fas ' + (visible ? 'fa-eye-slash' : 'fa-eye')
    }
    toggle.addEventListener('click', () => mask(input.type === 'password'))
    input.form?.addEventListener('submit', () => mask(false))
    window.addEventListener('pagehide', () => mask(false))
    input.spellcheck = false
    input.autocapitalize = 'none'
    wrap.append(toggle)
  })
}
