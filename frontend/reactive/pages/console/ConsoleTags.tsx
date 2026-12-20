import * as React from 'react'
import { useEffect, useState } from 'react'
import {
  ConsoleTag,
  ConsoleTagCategory,
  deleteTag,
  deleteTagCategory,
  listTagPage,
  saveTag,
  saveTagCategory,
} from '~api/console-tags'
import useConstCallback from '~util/const-callback'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

type TagSel = number | 'new' | null
type CatSel = number | 'new' | null

const PAGE_SIZE = 50

const selectStyle: React.CSSProperties = {
  width: '100%',
  padding: '8px 10px',
  fontSize: 14,
  border: '1px solid #ccc',
  borderRadius: 4,
  background: '#fff',
}

const ConsoleTags: React.FC = () => {
  const [tags, setTags] = useState<ConsoleTag[]>([])
  const [categories, setCategories] = useState<ConsoleTagCategory[]>([])
  const [loading, setLoading] = useState(true)
  const [filter, setFilter] = useState({ query: '', category: '', offset: 0 })
  const [total, setTotal] = useState(0)
  const [epoch, setEpoch] = useState(0)
  const [notice, setNotice] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)

  const [tagSel, setTagSel] = useState<TagSel>(null)
  const [tagName, setTagName] = useState('')
  const [selectedTagName, setSelectedTagName] = useState('')
  const [tagCategory, setTagCategory] = useState('')
  const [tagIndexed, setTagIndexed] = useState(true)
  const [catSel, setCatSel] = useState<CatSel>(null)
  const [catName, setCatName] = useState('')
  const [catSlug, setCatSlug] = useState('')
  const [catDesc, setCatDesc] = useState('')
  const [catPriority, setCatPriority] = useState('')
  const [saving, setSaving] = useState(false)

  const defaultCategoryID = categories.find(c => c.slug === '_default')?.id
  const reload = () => setEpoch(n => n + 1)

  useEffect(() => {
    const request = new AbortController()
    setLoading(true)
    const timer = window.setTimeout(async () => {
      try {
        const result = await listTagPage({ ...filter, limit: PAGE_SIZE }, request.signal)
        if (request.signal.aborted) return
        setTags(result.tags)
        setCategories(result.categories)
        setTotal(result.total)
        if (result.tags.length === 0 && filter.offset > 0) {
          const offset = Math.max(0, Math.floor((result.total - 1) / PAGE_SIZE) * PAGE_SIZE)
          setFilter(current => current === filter ? { ...current, offset } : current)
        }
      } catch {
        if (!request.signal.aborted) {
          setTags([])
          setTotal(0)
          setNotice({ kind: 'error', text: t('console.tags.load_failed') })
        }
      } finally {
        if (!request.signal.aborted) setLoading(false)
      }
    }, 180)
    return () => {
      window.clearTimeout(timer)
      request.abort()
    }
  }, [filter, epoch])

  const pickTag = useConstCallback((x: ConsoleTag) => {
    setTagSel(x.id)
    setTagName(x.name)
    setSelectedTagName(x.name)
    setTagCategory(x.category_id && x.category_id !== defaultCategoryID ? String(x.category_id) : '')
    setTagIndexed(x.is_indexed)
    setNotice(null)
  })

  const startNewTag = useConstCallback(() => {
    setTagSel('new')
    setTagName('')
    setTagCategory('')
    setTagIndexed(true)
    setNotice(null)
  })

  const onSaveTag = useConstCallback(async () => {
    if (saving) return
    if (!tagName.trim()) {
      setNotice({ kind: 'error', text: t('console.tags.bad_name') })
      return
    }
    setSaving(true)
    try {
      await saveTag({
        id: tagSel === 'new' ? undefined : (tagSel as number),
        name: tagName.trim(),
        category_id: tagCategory ? Number(tagCategory) : null,
        is_indexed: tagIndexed,
      })
      setNotice({ kind: 'ok', text: t('console.tags.saved') })
      reload()
      setTagSel(null)
    } catch {
      setNotice({ kind: 'error', text: t('console.tags.save_failed') })
    } finally {
      setSaving(false)
    }
  })

  const onDeleteTag = useConstCallback(async () => {
    if (tagSel === 'new' || tagSel == null || saving) return
    if (!window.confirm(t('console.tags.delete_confirm'))) return
    setSaving(true)
    try {
      await deleteTag(tagSel as number)
      setNotice({ kind: 'ok', text: t('console.tags.deleted') })
      reload()
      setTagSel(null)
    } catch {
      setNotice({ kind: 'error', text: t('console.tags.delete_failed') })
    } finally {
      setSaving(false)
    }
  })

  const selectedCat: ConsoleTagCategory | null =
    catSel === 'new' ? null : categories.find(x => x.id === catSel) || null

  const pickCat = useConstCallback((x: ConsoleTagCategory) => {
    setCatSel(x.id)
    setCatName(x.name)
    setCatSlug(x.slug)
    setCatDesc(x.description)
    setCatPriority(x.priority != null ? String(x.priority) : '')
    setNotice(null)
  })

  const startNewCat = useConstCallback(() => {
    setCatSel('new')
    setCatName('')
    setCatSlug('')
    setCatDesc('')
    setCatPriority('')
    setNotice(null)
  })

  const onSaveCat = useConstCallback(async () => {
    if (saving) return
    if (!catName.trim()) {
      setNotice({ kind: 'error', text: t('console.tags.bad_name') })
      return
    }
    if (!/^[A-Za-z0-9_-]+$/.test(catSlug.trim())) {
      setNotice({ kind: 'error', text: t('console.tags.bad_slug') })
      return
    }
    setSaving(true)
    try {
      const prio = catPriority.trim()
      await saveTagCategory({
        id: catSel === 'new' ? undefined : (catSel as number),
        name: catName.trim(),
        slug: catSlug.trim(),
        description: catDesc.trim(),
        priority: prio === '' ? null : Number(prio),
      })
      setNotice({ kind: 'ok', text: t('console.tags.saved') })
      reload()
      setCatSel(null)
    } catch {
      setNotice({ kind: 'error', text: t('console.tags.save_failed') })
    } finally {
      setSaving(false)
    }
  })

  const onDeleteCat = useConstCallback(async () => {
    if (catSel === 'new' || catSel == null || saving) return
    if (!window.confirm(t('console.tags.delete_category_confirm'))) return
    setSaving(true)
    try {
      await deleteTagCategory(catSel as number)
      setFilter(current => current.category === String(catSel) ? { ...current, category: '', offset: 0 } : current)
      setNotice({ kind: 'ok', text: t('console.tags.deleted') })
      reload()
      setCatSel(null)
    } catch {
      setNotice({ kind: 'error', text: t('console.tags.delete_failed') })
    } finally {
      setSaving(false)
    }
  })

  const byCategory = new Map<number | null, ConsoleTag[]>()
  for (const tag of tags) {
    const id = tag.category_id === defaultCategoryID ? null : tag.category_id
    const group = byCategory.get(id)
    if (group) group.push(tag)
    else byCategory.set(id, [tag])
  }
  const groups = Array.from(byCategory, ([id, items]) => ({
    id,
    label: id === null ? t('console.tags.uncategorized') : items[0].category_name,
    items,
  }))

  return (
    <>
      <Styled.H1>{t('console.tags.title')}</Styled.H1>
      <Styled.Desc>{t('console.tags.desc')}</Styled.Desc>
      {notice && <Styled.Notice $kind={notice.kind === 'ok' ? 'ok' : undefined}>{notice.text}</Styled.Notice>}

      <section aria-label={t('console.tags.title')}>
        <div>
          <Styled.H1 style={{ fontSize: 18, marginTop: 8 }}>{t('console.tags.tags_title')}</Styled.H1>
          <Styled.Split>
            <div style={{ minWidth: 0 }}>
              <Styled.Button onClick={startNewTag} style={{ marginBottom: 12 }}>
                {t('console.tags.new_tag')}
              </Styled.Button>
              <Styled.Input
                aria-label={t('console.tags.search_placeholder')}
                value={filter.query}
                maxLength={128}
                placeholder={t('console.tags.search_placeholder')}
                onChange={e => {
                  const query = e.target.value
                  setFilter(current => ({ ...current, query, offset: 0 }))
                }}
                style={{ marginBottom: 12 }}
              />
              <select
                aria-label={t('console.tags.filter_category')}
                value={filter.category}
                onChange={e => {
                  const category = e.target.value
                  setFilter(current => ({ ...current, category, offset: 0 }))
                }}
                style={{ ...selectStyle, marginBottom: 12 }}
              >
                <option value="">{t('console.tags.all_categories')}</option>
                <option value="0">{t('console.tags.uncategorized')}</option>
                {categories.filter(c => c.id !== defaultCategoryID).map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
              </select>
              {loading ? (
                <Styled.Loading role="status">{t('console.tags.loading')}</Styled.Loading>
              ) : tags.length === 0 ? (
                <Styled.Desc>{t('console.tags.no_results')}</Styled.Desc>
              ) : groups.map(g => (
                <div key={g.id ?? 'none'} style={{ marginBottom: 12 }}>
                  <Styled.Label>{g.label}</Styled.Label>
                  <Styled.Table>
                    <tbody>
                      {g.items.map(x => (
                        <tr
                          key={x.id}
                          onClick={() => pickTag(x)}
                          style={{
                            cursor: 'pointer',
                            background: tagSel === x.id ? '#f0f6ff' : undefined,
                          }}
                        >
                          <td>
                            <Styled.RowButton type="button"><strong>{x.name}</strong></Styled.RowButton>
                            <span style={{ marginLeft: 8, color: 'var(--muted)', fontSize: 12 }}>
                              {t('console.tags.articles_count', { n: String(x.articles) })}
                            </span>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </Styled.Table>
                </div>
              ))}
              <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap', alignItems: 'center' }}>
                <Styled.Button type="button" disabled={loading || filter.offset === 0}
                  onClick={() => setFilter(current => ({ ...current, offset: Math.max(0, current.offset - PAGE_SIZE) }))}>
                  {t('console.tags.previous')}
                </Styled.Button>
                <span aria-live="polite">{t('console.tags.range', {
                  from: tags.length === 0 ? 0 : filter.offset + 1,
                  to: tags.length === 0 ? 0 : filter.offset + tags.length,
                  total,
                })}</span>
                <Styled.Button type="button" disabled={loading || filter.offset + PAGE_SIZE >= total}
                  onClick={() => setFilter(current => ({ ...current, offset: current.offset + PAGE_SIZE }))}>
                  {t('console.tags.next')}
                </Styled.Button>
              </div>
            </div>

            <div style={{ flex: 1, minWidth: 0 }}>
              {tagSel == null ? (
                <Styled.Desc>{t('console.tags.pick_hint')}</Styled.Desc>
              ) : (
                <>
                  <Styled.H1 style={{ fontSize: 18 }}>
                    {tagSel === 'new'
                      ? t('console.tags.creating_tag')
                      : t('console.tags.editing_tag', { name: selectedTagName })}
                  </Styled.H1>
                  <Styled.Field>
                    <Styled.Label>{t('console.tags.name_label')}</Styled.Label>
                    <Styled.Input value={tagName} onChange={e => setTagName(e.target.value)} />
                  </Styled.Field>
                  <Styled.Field>
                    <Styled.Label>{t('console.tags.category_label')}</Styled.Label>
                    <select
                      value={tagCategory}
                      onChange={e => setTagCategory(e.target.value)}
                      style={selectStyle}
                    >
                      <option value="">{t('console.tags.no_category')}</option>
                      {categories.filter(c => c.id !== defaultCategoryID).map(c => (
                        <option key={c.id} value={c.id}>
                          {c.name}
                        </option>
                      ))}
                    </select>
                  </Styled.Field>
                  <Styled.Field>
                    <label style={{ fontSize: 14, display: 'flex', gap: 6, alignItems: 'center', cursor: 'pointer' }}>
                      <input
                        type="checkbox"
                        checked={tagIndexed}
                        onChange={e => setTagIndexed(e.target.checked)}
                      />
                      {t('console.tags.indexed_label')}
                    </label>
                  </Styled.Field>
                  <div style={{ display: 'flex', gap: 12, marginTop: 8 }}>
                    <Styled.Button onClick={onSaveTag} disabled={saving}>
                      {saving ? t('console.tags.saving') : t('console.tags.save')}
                    </Styled.Button>
                    {tagSel !== 'new' && (
                      <Styled.Button onClick={onDeleteTag} disabled={saving} style={{ background: '#a33' }}>
                        {t('console.tags.delete')}
                      </Styled.Button>
                    )}
                  </div>
                </>
              )}
            </div>
          </Styled.Split>

          <Styled.H1 style={{ fontSize: 18, marginTop: 32 }}>{t('console.tags.categories_title')}</Styled.H1>
          <Styled.Split>
            <div style={{ minWidth: 0 }}>
              <Styled.Button onClick={startNewCat} style={{ marginBottom: 12 }}>
                {t('console.tags.new_category')}
              </Styled.Button>
              <Styled.Table>
                <tbody>
                  {categories.map(c => (
                    <tr
                      key={c.id}
                      onClick={() => pickCat(c)}
                      style={{
                        cursor: 'pointer',
                        background: catSel === c.id ? '#f0f6ff' : undefined,
                      }}
                    >
                      <td>
                        <Styled.RowButton type="button"><strong>{c.name}</strong></Styled.RowButton>
                        <span style={{ marginLeft: 8, color: 'var(--muted)', fontSize: 12 }}>{c.slug}</span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </Styled.Table>
            </div>

            <div style={{ flex: 1, minWidth: 0 }}>
              {catSel == null ? (
                <Styled.Desc>{t('console.tags.pick_category_hint')}</Styled.Desc>
              ) : (
                <>
                  <Styled.H1 style={{ fontSize: 18 }}>
                    {catSel === 'new'
                      ? t('console.tags.creating_category')
                      : t('console.tags.editing_category', { name: selectedCat?.name || '' })}
                  </Styled.H1>
                  <Styled.Field>
                    <Styled.Label>{t('console.tags.category_name_label')}</Styled.Label>
                    <Styled.Input value={catName} onChange={e => setCatName(e.target.value)} />
                  </Styled.Field>
                  <Styled.Field>
                    <Styled.Label>{t('console.tags.slug_label')}</Styled.Label>
                    <Styled.Input
                      value={catSlug}
                      disabled={selectedCat?.id === defaultCategoryID && selectedCat != null}
                      placeholder="my-category"
                      onChange={e => setCatSlug(e.target.value)}
                    />
                  </Styled.Field>
                  <Styled.Field>
                    <Styled.Label>{t('console.tags.description_label')}</Styled.Label>
                    <Styled.Input value={catDesc} onChange={e => setCatDesc(e.target.value)} />
                  </Styled.Field>
                  <Styled.Field>
                    <Styled.Label>{t('console.tags.priority_label')}</Styled.Label>
                    <Styled.Input
                      value={catPriority}
                      placeholder="0"
                      onChange={e => setCatPriority(e.target.value)}
                    />
                  </Styled.Field>
                  <div style={{ display: 'flex', gap: 12, marginTop: 8 }}>
                    <Styled.Button onClick={onSaveCat} disabled={saving}>
                      {saving ? t('console.tags.saving') : t('console.tags.save')}
                    </Styled.Button>
                    {catSel !== 'new' && catSel !== defaultCategoryID && (
                      <Styled.Button onClick={onDeleteCat} disabled={saving} style={{ background: '#a33' }}>
                        {t('console.tags.delete')}
                      </Styled.Button>
                    )}
                  </div>
                </>
              )}
            </div>
          </Styled.Split>
        </div>
      </section>
    </>
  )
}

export default ConsoleTags
