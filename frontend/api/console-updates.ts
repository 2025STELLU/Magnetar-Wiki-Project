import { wFetch } from '../util/fetch-util'

export type UpdateDecision = 'postpone' | 'skip' | 'now'
export interface ConsoleUpdatePanel {
  current: string
  latest: string
  check_error?: string
  messages: { text: string; detail?: string; notes?: string; warning?: boolean }[]
  targets: Partial<Record<UpdateDecision, string>>
}

const prefix = '/pw-api/console/updates/'
export const readUpdatePanel = () => wFetch<ConsoleUpdatePanel>(prefix + 'status')
export const applyUpdateAction = (action: UpdateDecision | 'check', version?: string) =>
  wFetch<ConsoleUpdatePanel>(prefix + action, { method: 'POST', sendJson: true, body: { version } })
