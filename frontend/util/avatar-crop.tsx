import React, { useEffect, useRef, useState } from 'react'
import { t } from '~util/i18n'
import { renderTo, unmountFromRoot } from '~util/react-render-into'

const VIEW = 280 // the square the reader frames the picture in, in CSS pixels
const OUT = 512 // the stored avatar's side

interface Props {
  url: string
  onDone: (blob: Blob | null) => void
}

// AvatarCrop frames a picture in a square: drag to move, wheel or slider to
// zoom. The picture always covers the square, so there are no empty edges.
function AvatarCrop({ url, onDone }: Props) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [img, setImg] = useState<HTMLImageElement | null>(null)
  const [zoom, setZoom] = useState(1)
  const [pos, setPos] = useState({ x: 0, y: 0 })
  const drag = useRef<{ x: number; y: number; px: number; py: number } | null>(null)

  useEffect(() => {
    dialog.current?.showModal()
    const image = new Image()
    image.onload = () => setImg(image)
    image.src = url
  }, [url])

  const cover = img ? Math.max(VIEW / img.naturalWidth, VIEW / img.naturalHeight) : 1
  const scale = cover * zoom
  const w = img ? img.naturalWidth * scale : 0
  const h = img ? img.naturalHeight * scale : 0

  // Keep the picture covering the frame whatever the move or zoom.
  const clamp = (x: number, y: number) => ({
    x: Math.min(0, Math.max(VIEW - w, x)),
    y: Math.min(0, Math.max(VIEW - h, y)),
  })

  useEffect(() => {
    if (img) setPos(p => (p.x === 0 && p.y === 0 && zoom === 1 ? { x: (VIEW - w) / 2, y: (VIEW - h) / 2 } : clamp(p.x, p.y)))
  }, [img, zoom])

  const setZoomAround = (next: number) => {
    next = Math.min(4, Math.max(1, next))
    const ratio = next / zoom
    const c = VIEW / 2
    setZoom(next)
    setPos(p => ({ x: c - (c - p.x) * ratio, y: c - (c - p.y) * ratio }))
  }

  const finish = (save: boolean) => {
    if (!save || !img) {
      onDone(null)
      return
    }
    const canvas = document.createElement('canvas')
    canvas.width = OUT
    canvas.height = OUT
    const ctx = canvas.getContext('2d')!
    ctx.imageSmoothingQuality = 'high'
    const k = OUT / VIEW
    ctx.drawImage(img, pos.x * k, pos.y * k, w * k, h * k)
    canvas.toBlob(blob => onDone(blob), 'image/webp', 0.92)
  }

  return (
    <dialog ref={dialog} className="mw-avatar-crop" onCancel={e => { e.preventDefault(); finish(false) }}>
      <h2>{t('avatar-crop.title')}</h2>
      <div
        className="mw-avatar-crop-stage"
        style={{ width: VIEW, height: VIEW }}
        onPointerDown={e => {
          ;(e.target as HTMLElement).setPointerCapture(e.pointerId)
          drag.current = { x: e.clientX, y: e.clientY, px: pos.x, py: pos.y }
        }}
        onPointerMove={e => {
          const d = drag.current
          if (d) setPos(clamp(d.px + e.clientX - d.x, d.py + e.clientY - d.y))
        }}
        onPointerUp={() => (drag.current = null)}
        onWheel={e => setZoomAround(zoom * (e.deltaY < 0 ? 1.08 : 1 / 1.08))}
      >
        {img && <img src={url} alt="" draggable={false} style={{ width: w, height: h, transform: `translate(${pos.x}px, ${pos.y}px)` }} />}
        <div className="mw-avatar-crop-ring" aria-hidden="true" />
      </div>
      <label className="mw-avatar-crop-zoom">
        <span>{t('avatar-crop.zoom')}</span>
        <input type="range" min={1} max={4} step={0.01} value={zoom} onChange={e => setZoomAround(Number(e.target.value))} />
      </label>
      <p className="mw-avatar-crop-hint">{t('avatar-crop.hint')}</p>
      <div className="mw-avatar-crop-actions">
        <button type="button" className="btn" onClick={() => finish(false)}>{t('avatar-crop.cancel')}</button>
        <button type="button" className="btn btn-primary" disabled={!img} onClick={() => finish(true)}>{t('avatar-crop.use')}</button>
      </div>
    </dialog>
  )
}

// attachAvatarCrop opens the cropper when a still picture is chosen and puts
// the cropped square back into the same file field, so the form posts as
// before. An animated GIF goes through untouched, since a canvas keeps only
// its first frame.
export function attachAvatarCrop(input: HTMLInputElement) {
  if ((input as any)._avatarCrop) return
  ;(input as any)._avatarCrop = true
  let busy = false
  input.addEventListener('change', () => {
    const file = input.files?.[0]
    if (busy || !file || file.type === 'image/gif' || !file.type.startsWith('image/')) return
    busy = true
    const url = URL.createObjectURL(file)
    const host = document.createElement('div')
    document.body.appendChild(host)
    const done = (blob: Blob | null) => {
      unmountFromRoot(host)
      host.remove()
      URL.revokeObjectURL(url)
      busy = false
      if (!blob) {
        input.value = ''
        return
      }
      const name = file.name.replace(/\.[^.]*$/, '') + (blob.type === 'image/webp' ? '.webp' : '.png')
      const cropped = new File([blob], name, { type: blob.type })
      const list = new DataTransfer()
      list.items.add(cropped)
      input.files = list.files
      const preview = input.closest('.avatar-pick')?.querySelector('.avatar-now')
      if (preview) {
        const shown = document.createElement('img')
        shown.alt = ''
        shown.src = URL.createObjectURL(cropped)
        preview.replaceChildren(shown)
      }
    }
    renderTo(host, <AvatarCrop url={url} onDone={done} />)
  })
}
