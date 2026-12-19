export const starterTemplates = [
  { id: 'person', fields: ['overview', 'history', 'relationships'] },
  { id: 'place', fields: ['overview', 'location', 'history'] },
  { id: 'archive', fields: ['summary', 'record', 'sources'] },
] as const

type Draft = { title: string; source: string }

export function canApplyStarter(isNew: boolean, draft: Draft): boolean {
  // Whitespace and line breaks still belong to the writer.
  return isNew && draft.source === ''
}

export function starterSource(id: string, translate: (key: string) => string): string | undefined {
  const entry = starterTemplates.find(candidate => candidate.id === id)
  if (!entry) return undefined
  return entry.fields.map(field => '+ ' + translate('articles.editor.starter-field-' + field)).join('\n\n') + '\n'
}

export function needsStarterPreview(starter: string | null, draft: Draft, previewed: Draft | null): boolean {
  return starter !== null && draft.source !== '' &&
    (previewed?.title !== draft.title || previewed?.source !== draft.source)
}
