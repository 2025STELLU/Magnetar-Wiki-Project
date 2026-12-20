import * as React from 'react'
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Blocker, BlockerFunction, useBlocker, useLocation } from 'react-router-dom'
import { ConsolePage, ConsolePageDetail, deletePage, getPageDetail, getPageDetailByID, listPages } from '~api/console-pages'
import useConstCallback from '~util/const-callback'
import { APIError } from '~util/fetch-util'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'
import ConsolePagePermissions from './ConsolePagePermissions'
import ConsolePageBatch from './ConsolePageBatch'

const PAGE_SIZE = 20

function formatTime(iso: string): string {
  const d = new Date(iso)
  return isNaN(d.getTime()) ? iso : d.toLocaleString()
}

function PermissionLeaveDialog({ blocker, saving }: { blocker: Extract<Blocker, { state: 'blocked' }>; saving: boolean }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const stayButton = useRef<HTMLButtonElement>(null)
  useLayoutEffect(() => {
    dialog.current?.showModal()
    stayButton.current?.focus()
  }, [])
  function stay() {
    dialog.current?.close()
    blocker.reset()
  }
  function leave() {
    dialog.current?.close()
    blocker.proceed()
  }
  return (
    <Styled.PermissionLeave
      ref={dialog}
      aria-labelledby="acl-leave-title"
      aria-describedby="acl-leave-desc"
      onCancel={event => {
        event.preventDefault()
        stay()
      }}
    >
      <h2 id="acl-leave-title">{t(saving ? 'console.acl.wait_title' : 'console.acl.leave_title')}</h2>
      <p id="acl-leave-desc">{t(saving ? 'console.acl.wait_desc' : 'console.acl.leave_desc')}</p>
      <footer>
        <Styled.Button ref={stayButton} type="button" onClick={stay}>{t('console.acl.stay')}</Styled.Button>
        {!saving && (
          <Styled.Button data-discard="" type="button" onClick={leave}>{t('console.acl.leave')}</Styled.Button>
        )}
      </footer>
    </Styled.PermissionLeave>
  )
}

const ConsolePages: React.FC = () => {
  const { search } = useLocation()
  const bookmarkIDs = new URLSearchParams(search).getAll('id')
  const rawBookmark = bookmarkIDs.length === 1 ? bookmarkIDs[0] : ''
  const bookmarkID = /^[1-9][0-9]*$/.test(rawBookmark) ? Number(rawBookmark) : NaN
  const [query, setQuery] = useState('')
  const listRequest = React.useRef<AbortController>()
  const detailRequest = React.useRef<AbortController>()
  const mounted = React.useRef(false)
  const [applied, setApplied] = useState('')
  const [category, setCategory] = useState('')
  const [categories, setCategories] = useState<string[]>([])
  const [canBatch, setCanBatch] = useState(false)
  const [checked, setChecked] = useState<number[]>([])
  const [batchBusy, setBatchBusy] = useState(false)
  const [pages, setPages] = useState<ConsolePage[]>([])
  const [canManage, setCanManage] = useState(false)
  const [aclDirty, setAclDirty] = useState(false)
  const [aclSaving, setAclSaving] = useState(false)
  const acl = useRef({ dirty: false, saving: false })
  const detailHeading = useRef<HTMLHeadingElement>(null)
  const selectedRow = useRef<HTMLButtonElement>(null)
  const [detailDenied, setDetailDenied] = useState(false)
  const onAclState = useConstCallback((dirty: boolean, saving: boolean) => {
    acl.current = { dirty, saving }
    setAclDirty(dirty)
    setAclSaving(saving)
  })
  // Keep both PUSH and POP in the existing route until the owner decides.
  const shouldBlock = useCallback<BlockerFunction>(
    ({ currentLocation, nextLocation }) =>
      (currentLocation.pathname !== nextLocation.pathname || currentLocation.search !== nextLocation.search) &&
      (acl.current.dirty || acl.current.saving),
    [],
  )
  const blocker = useBlocker(shouldBlock)
  useEffect(() => {
    if (blocker.state === 'blocked' && !aclDirty && !aclSaving) blocker.reset()
  }, [blocker, aclDirty, aclSaving])
  const leavePage = () => {
    if (batchBusy || deleting || aclSaving || (aclDirty && !window.confirm(t('console.acl.discard')))) return false
    onAclState(false, false)
    setDetailDenied(false)
    setConfirmingDelete(false)
    return true
  }
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [loading, setLoading] = useState(false)
  const [selectedName, setSelectedName] = useState<string | null>(null)
  const [detail, setDetail] = useState<ConsolePageDetail | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [confirmingDelete, setConfirmingDelete] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [notice, setNotice] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)

  const focusDetail = useCallback(() => {
    detailHeading.current?.focus({ preventScroll: true })
    detailHeading.current?.scrollIntoView({ block: 'start', behavior: 'instant' })
  }, [])
  useLayoutEffect(() => {
    if (selectedName != null) focusDetail()
  }, [selectedName, focusDetail])

  const loadList = useConstCallback((q: string, off: number, c = category) => {
    listRequest.current?.abort()
    detailRequest.current?.abort()
    const controller = new AbortController()
    listRequest.current = controller
    setDetailLoading(false)
    setLoading(true)
    setChecked([])
    listPages(q, off, controller.signal, c)
      .then(resp => {
        if (controller.signal.aborted) return
        setCanManage(resp.can_manage_permissions)
        setCanBatch(resp.can_batch === true)
        setCategories(resp.categories || [])
        setPages(resp.pages)
        setTotal(resp.total)
      })
      .catch(() => {
        if (controller.signal.aborted) return
        setPages([])
        setTotal(0)
        setNotice({ kind: 'error', text: t('console.pages.load_failed') })
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
  })

  useEffect(() => {
    mounted.current = true
    loadList('', 0)
    return () => {
      mounted.current = false
      listRequest.current?.abort()
      detailRequest.current?.abort()
    }
  }, [loadList])

  const onSearch = useConstCallback(() => {
    if (!leavePage()) return
    setNotice(null)
    setApplied(query)
    setOffset(0)
    setSelectedName(null)
    setDetail(null)
    loadList(query, 0)
  })

  const filterCategory = useConstCallback((next: string) => {
    if (!leavePage()) return
    setCategory(next)
    setNotice(null)
    setApplied(query)
    setOffset(0)
    setSelectedName(null)
    setDetail(null)
    loadList(query, 0, next)
  })

  const loadDetail = useConstCallback((name: string) => {
    setDetailDenied(false)
    detailRequest.current?.abort()
    const controller = new AbortController()
    detailRequest.current = controller
    setSelectedName(name)
    setDetail(null)
    setConfirmingDelete(false)
    setNotice(null)
    setDetailLoading(true)
    getPageDetail(name, controller.signal)
      .then(resp => {
        if (!controller.signal.aborted) setDetail(resp.page)
      })
      .catch(err => {
        if (controller.signal.aborted) return
        const denied = err instanceof APIError && err.status === 403
        if (denied && canManage) setDetailDenied(true)
        else setNotice({ kind: 'error', text: t(denied ? 'page-options.edit-forbidden' : 'console.pages.detail_failed') })
      })
      .finally(() => {
        if (!controller.signal.aborted) setDetailLoading(false)
      })
  })

  useEffect(() => {
    if (!Number.isSafeInteger(bookmarkID)) return
    detailRequest.current?.abort()
    const controller = new AbortController()
    detailRequest.current = controller
    setSelectedName(null)
    setDetail(null)
    setDetailDenied(false)
    setConfirmingDelete(false)
    setNotice(null)
    setDetailLoading(true)
    getPageDetailByID(bookmarkID, controller.signal)
      .then(({ page }) => {
        if (controller.signal.aborted) return
        setDetail(page)
        setSelectedName(page.name)
      })
      .catch(() => {
        if (!controller.signal.aborted) setNotice({ kind: 'error', text: t('console.pages.detail_failed') })
      })
      .finally(() => {
        if (!controller.signal.aborted) setDetailLoading(false)
      })
    return () => controller.abort()
  }, [bookmarkID])

  const pickPage = (name: string) => {
    if (name === selectedName) focusDetail()
    else if (leavePage()) loadDetail(name)
  }
  const selectedPage = pages.find(p => p.name === selectedName) || detail

  const onDelete = useConstCallback(async () => {
    if (selectedName == null || !detail?.can_delete || deleting || batchBusy || aclDirty || aclSaving) return
    if (!confirmingDelete) {
      setConfirmingDelete(true)
      return
    }
    setDeleting(true)
    try {
      await deletePage(selectedName)
      if (!mounted.current) return
      setNotice({ kind: 'ok', text: t('console.pages.deleted_ok') })
      setSelectedName(null)
      setDetail(null)
      setConfirmingDelete(false)
      const next = offset && pages.length === 1 ? Math.max(0, offset - PAGE_SIZE) : offset
      setOffset(next)
      loadList(applied, next)
    } catch (err) {
      if (!mounted.current) return
      const denied = err instanceof APIError && err.status === 403
      setNotice({ kind: 'error', text: t(denied ? 'console.pages.delete_forbidden' : 'console.pages.delete_failed') })
      if (denied) {
        setConfirmingDelete(false)
        setDetail(current => (current ? { ...current, can_delete: false } : null))
      }
    } finally {
      if (mounted.current) setDeleting(false)
    }
  })

  const goPage = useConstCallback((next: number) => {
    if (!leavePage()) return
    setNotice(null)
    setOffset(next)
    setSelectedName(null)
    setDetail(null)
    loadList(applied, next)
  })

  const batchDone = useConstCallback((removed: number) => {
    if (!mounted.current) return
    setSelectedName(null)
    setDetail(null)
    setConfirmingDelete(false)
    setNotice(null)
    const next = offset && pages.length === removed ? Math.max(0, offset - PAGE_SIZE) : offset
    setOffset(next)
    loadList(applied, next)
  })
  const actionsBusy = deleting || batchBusy || aclSaving

  return (
    <>
      <Styled.H1>{t('console.pages.title')}</Styled.H1>
      <Styled.Desc>{t('console.pages.desc')}</Styled.Desc>
      {notice && <Styled.Notice $kind={notice.kind === 'ok' ? 'ok' : undefined}>{notice.text}</Styled.Notice>}
      {blocker.state === 'blocked' && <PermissionLeaveDialog blocker={blocker} saving={aclSaving} />}

      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, margin: '12px 0' }}>
        <Styled.Input
          value={query}
          aria-label={t('console.pages.search_placeholder')}
          placeholder={t('console.pages.search_placeholder')}
          onChange={e => setQuery(e.target.value)}
          onKeyDown={e => {
            if (e.key === 'Enter' && !e.nativeEvent.isComposing) onSearch()
          }}
          style={{ flex: 1 }}
        />
        <select aria-label={t('console.page_batch.category')} value={category} disabled={actionsBusy} onChange={e => filterCategory(e.target.value)}>
          <option value="">{t('console.page_batch.all_categories')}</option>
          {categories.map(name => <option key={name} value={name}>{name === '_default' ? t('console.page_batch.default_category') : name}</option>)}
        </select>
        <Styled.Button disabled={actionsBusy} onClick={onSearch}>
          {t('console.pages.search')}
        </Styled.Button>
      </div>

      {canBatch && <ConsolePageBatch
        pages={pages.filter(p => checked.includes(p.id))}
        disabled={deleting || aclSaving || aclDirty || loading}
        onBusy={setBatchBusy} onDone={batchDone}
      />}

      {loading ? (
        <Styled.Loading>{t('console.pages.loading')}</Styled.Loading>
      ) : pages.length === 0 ? (
        <Styled.Desc>{t('console.pages.no_pages')}</Styled.Desc>
      ) : (
        <>
          <Styled.Table>
            <thead>
              <tr>
                {canBatch && <th><input type="checkbox" aria-label={t('console.page_batch.select_all')}
                  checked={pages.every(p => checked.includes(p.id))}
                  disabled={actionsBusy} onChange={e => setChecked(e.target.checked ? pages.map(p => p.id) : [])} /></th>}
                <th>{t('console.pages.name_col')}</th>
                <th>{t('console.pages.title_col')}</th>
                <th>{t('console.pages.revisions_col')}</th>
                <th>{t('console.pages.time_col')}</th>
              </tr>
            </thead>
            <tbody>
              {pages.map(p => (
                <tr
                  key={p.id}
                  onClick={() => pickPage(p.name)}
                  style={{ cursor: 'pointer', background: selectedName === p.name ? '#f0f6ff' : undefined }}
                >
                  {canBatch && <td onClick={e => e.stopPropagation()}><input type="checkbox"
                    aria-label={t('console.page_batch.select_one', { name: p.name })}
                    checked={checked.includes(p.id)} disabled={actionsBusy}
                    onChange={e => {
                      const add = e.target.checked
                      setChecked(prev => add ? [...prev, p.id] : prev.filter(id => id !== p.id))
                    }} /></td>}
                  <td style={{ fontFamily: 'monospace' }}>
                    <Styled.RowButton
                      ref={selectedName === p.name ? selectedRow : undefined}
                      type="button"
                      disabled={actionsBusy}
                      aria-expanded={selectedName === p.name}
                      aria-controls={selectedName === p.name ? 'console-page-detail' : undefined}
                    >
                      {p.name}
                    </Styled.RowButton>
                  </td>
                  <td>{p.title || '—'}</td>
                  <td>{p.revisions}</td>
                  <td>{formatTime(p.updated_at)}</td>
                </tr>
              ))}
            </tbody>
          </Styled.Table>
          <div style={{ display: 'flex', gap: 12, alignItems: 'center', marginTop: 12 }}>
            <Styled.Button onClick={() => goPage(offset - PAGE_SIZE)} disabled={actionsBusy || offset === 0}>
              {t('console.pages.prev_page')}
            </Styled.Button>
            <span style={{ fontSize: 14, color: '#666' }}>
              {t('console.pages.page_info', { from: total === 0 ? 0 : offset + 1, to: Math.min(offset + PAGE_SIZE, total), total })}
            </span>
            <Styled.Button onClick={() => goPage(offset + PAGE_SIZE)} disabled={actionsBusy || offset + PAGE_SIZE >= total}>
              {t('console.pages.next_page')}
            </Styled.Button>
          </div>
        </>
      )}

      {selectedName != null && (
        <section id="console-page-detail" aria-labelledby="console-page-detail-title">
          <Styled.DetailHeader>
            <h2 id="console-page-detail-title" tabIndex={-1} ref={detailHeading}>{t('console.pages.detail_title', { name: selectedName })}</h2>
            <button type="button" disabled={actionsBusy || !pages.some(p => p.name === selectedName)} onClick={() => {
              selectedRow.current?.focus({ preventScroll: true })
              selectedRow.current?.scrollIntoView({ block: 'nearest', behavior: 'instant' })
            }}>
              <i className="fas fa-arrow-up" aria-hidden="true" /> {t('console.pages.back_to_row')}
            </button>
          </Styled.DetailHeader>
          {canManage && selectedPage && (
            <ConsolePagePermissions key={selectedPage.id} name={selectedName} pageId={selectedPage.id}
              disabled={deleting || batchBusy || confirmingDelete} onState={onAclState} onSaved={() => loadDetail(selectedName)} />
          )}
          {detailDenied && <Styled.Desc>{t('console.acl.no_detail')}</Styled.Desc>}
          {detailLoading ? (
            <Styled.Loading>{t('console.pages.loading')}</Styled.Loading>
          ) : detail ? (
            <>
              <Styled.Table>
                <tbody>
                  <tr>
                    <td style={{ width: 120 }}>
                      <strong>{t('console.pages.detail_title_label')}</strong>
                    </td>
                    <td>{detail.title || '—'}</td>
                  </tr>
                  <tr>
                    <td>
                      <strong>{t('console.pages.detail_revisions')}</strong>
                    </td>
                    <td>{detail.revisions}</td>
                  </tr>
                  <tr>
                    <td>
                      <strong>{t('console.pages.detail_locked')}</strong>
                    </td>
                    <td>{detail.locked ? t('console.pages.locked_yes') : t('console.pages.locked_no')}</td>
                  </tr>
                  <tr>
                    <td>
                      <strong>{t('console.pages.detail_updated')}</strong>
                    </td>
                    <td>{formatTime(detail.updated_at)}</td>
                  </tr>
                </tbody>
              </Styled.Table>

              {detail.summary && (
                <Styled.Field>
                  <Styled.Label>{t('console.pages.detail_summary')}</Styled.Label>
                  <div style={{ background: '#f7f7f7', padding: 12, borderRadius: 6, fontSize: 14, whiteSpace: 'pre-wrap' }}>{detail.summary}</div>
                </Styled.Field>
              )}

              {detail.can_delete && (
                <div style={{ display: 'flex', gap: 12, alignItems: 'center' }}>
                  <Styled.Button onClick={onDelete} disabled={actionsBusy || aclDirty} style={{ background: confirmingDelete ? '#c0392b' : '#999' }}>
                    {deleting ? t('console.pages.deleting') : confirmingDelete ? t('console.pages.delete_confirm') : t('console.pages.delete')}
                  </Styled.Button>
                  {confirmingDelete && !deleting && (
                    <Styled.Button onClick={() => setConfirmingDelete(false)}>{t('console.pages.delete_cancel')}</Styled.Button>
                  )}
                </div>
              )}
            </>
          ) : null}
        </section>
      )}
    </>
  )
}

export default ConsolePages
