import * as React from 'react'
import type { UserData } from '../api/user'

interface Props {
  user?: Pick<UserData, 'type' | 'name'> | null
  label: string
}

// The attachment field is the uploader account, never a creator or license claim.
export default function AttachmentUploader({ user, label }: Props) {
  if (!user || !['normal', 'wikidot', 'bot'].includes(user.type)) {
    return null
  }
  const name = typeof user.name === 'string' ? user.name.trim() : ''
  if (!name) {
    return null
  }
  return <small className="w-file-uploader">{label} {name}</small>
}
