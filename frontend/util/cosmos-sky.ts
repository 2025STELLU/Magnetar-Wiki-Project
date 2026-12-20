// Live starfield for the 星海 (cosmos) reader preset. Loaded only when the
// preset's stylesheet sets --mw-cosmos: 1, so other sites never fetch it.
//
// Budget: one fixed canvas, at most 30 frames a second, device pixel ratio
// capped at 1.5, star count scaled to the viewport, paused while the tab is
// hidden, and a single still frame under reduced motion or Save-Data.

type Layer = {
  x: Float32Array
  y: Float32Array
  b: Float32Array // base brightness 0..1
  ph: Float32Array // twinkle phase
  sp: Float32Array // twinkle speed
  depth: number
  bright: boolean
}
type Shoot = { x: number; y: number; dx: number; dy: number; t0: number }
type Ripple = { x: number; y: number; t0: number }

const FRAME_MS = 1000 / 30
const LINK_R = 170
const TINTS = ['255,255,255', '210,225,255', '255,236,210', '222,210,255']

export function startCosmosSky() {
  if (document.getElementById('mw-cosmos-sky')) return
  const canvas = document.createElement('canvas')
  canvas.id = 'mw-cosmos-sky'
  canvas.setAttribute('aria-hidden', 'true')
  document.body.prepend(canvas)
  const ctx = canvas.getContext('2d', { alpha: true })
  if (!ctx) return canvas.remove()

  const motion = window.matchMedia('(prefers-reduced-motion: reduce)')
  const conn = (navigator as { connection?: { saveData?: boolean } }).connection
  const still = () => motion.matches || !!conn?.saveData
  const finePointer = window.matchMedia('(hover: hover) and (pointer: fine)').matches

  let W = 0
  let H = 0
  let dpr = 1
  let layers: Layer[] = []
  let nebula: HTMLCanvasElement | null = null
  let sprite: HTMLCanvasElement | null = null
  const shoots: Shoot[] = []
  const ripples: Ripple[] = []
  let nextShoot = performance.now() + 2500
  let px = 0.5
  let py = 0.5 // smoothed pointer, 0..1
  let tx = 0.5
  let ty = 0.5
  let mx = -1e4
  let my = -1e4 // raw pointer in CSS px
  let raf = 0
  let last = 0

  const rand = (a: number, b: number) => a + Math.random() * (b - a)

  function makeLayer(count: number, depth: number, bmin: number, bmax: number, bright: boolean): Layer {
    const L: Layer = {
      x: new Float32Array(count),
      y: new Float32Array(count),
      b: new Float32Array(count),
      ph: new Float32Array(count),
      sp: new Float32Array(count),
      depth,
      bright,
    }
    for (let i = 0; i < count; i++) {
      L.x[i] = Math.random() * W * 1.2
      L.y[i] = Math.random() * H * 1.2
      L.b[i] = rand(bmin, bmax)
      L.ph[i] = Math.random() * 6.283
      L.sp[i] = rand(0.6, 2.2)
    }
    return L
  }

  // Soft nebula painted once at low resolution and stretched each frame.
  function makeNebula() {
    const c = document.createElement('canvas')
    c.width = Math.max(64, Math.round(W / 4))
    c.height = Math.max(64, Math.round(H / 4))
    const g = c.getContext('2d')!
    const blobs: [number, number, number, string][] = [
      [0.2, 0.15, 0.55, '120,70,220'],
      [0.85, 0.3, 0.45, '40,170,220'],
      [0.6, 0.95, 0.5, '220,60,140'],
      [0.35, 0.6, 0.4, '90,90,230'],
      [0.95, 0.85, 0.35, '150,80,230'],
    ]
    for (const [bx, by, r, col] of blobs) {
      const rr = r * Math.max(c.width, c.height)
      const grad = g.createRadialGradient(bx * c.width, by * c.height, 0, bx * c.width, by * c.height, rr)
      grad.addColorStop(0, `rgba(${col},.34)`)
      grad.addColorStop(0.5, `rgba(${col},.12)`)
      grad.addColorStop(1, `rgba(${col},0)`)
      g.fillStyle = grad
      g.fillRect(0, 0, c.width, c.height)
    }
    return c
  }

  // Glow with four short spikes, drawn once and stamped for bright stars.
  function makeSprite() {
    const s = 32
    const c = document.createElement('canvas')
    c.width = c.height = s
    const g = c.getContext('2d')!
    const grad = g.createRadialGradient(s / 2, s / 2, 0, s / 2, s / 2, s / 2)
    grad.addColorStop(0, 'rgba(255,255,255,1)')
    grad.addColorStop(0.18, 'rgba(225,232,255,.75)')
    grad.addColorStop(0.45, 'rgba(170,185,255,.16)')
    grad.addColorStop(1, 'rgba(170,185,255,0)')
    g.fillStyle = grad
    g.fillRect(0, 0, s, s)
    g.fillStyle = 'rgba(235,240,255,.55)'
    g.fillRect(s / 2 - 0.5, 3, 1, s - 6)
    g.fillRect(3, s / 2 - 0.5, s - 6, 1)
    return c
  }

  function resize() {
    dpr = Math.min(window.devicePixelRatio || 1, 1.5)
    W = window.innerWidth
    H = window.innerHeight
    canvas.width = Math.round(W * dpr)
    canvas.height = Math.round(H * dpr)
    ctx!.setTransform(dpr, 0, 0, dpr, 0, 0)
    const k = Math.min(1.6, (W * H) / (1280 * 720))
    layers = [
      makeLayer(Math.round(700 * k), 0.12, 0.18, 0.5, false),
      makeLayer(Math.round(220 * k), 0.35, 0.35, 0.8, false),
      makeLayer(Math.round(48 * k), 0.8, 0.65, 1, true),
    ]
    nebula = makeNebula()
    sprite = sprite || makeSprite()
  }

  function frame(now: number) {
    const t = now / 1000
    const c = ctx!
    c.clearRect(0, 0, W, H)
    px += (tx - px) * 0.06
    py += (ty - py) * 0.06
    const scroll = window.scrollY

    // nebula: slow drift, breathing, pointer parallax
    if (nebula) {
      c.globalAlpha = 0.78 + 0.22 * Math.sin(t * 0.5)
      const ox = Math.sin(t * 0.03) * 40 - (px - 0.5) * 30
      const oy = Math.cos(t * 0.025) * 30 - (py - 0.5) * 20 - (scroll * 0.03) % 60
      c.drawImage(nebula, ox - 60, oy - 60, W + 120, H + 120)
    }

    const near: number[] = [] // x,y pairs of bright stars close to the pointer
    for (const L of layers) {
      const wrapW = W * 1.2
      const wrapH = H * 1.2
      const dx = -14 * L.depth * t - (px - 0.5) * 60 * L.depth
      const dy = -3 * L.depth * t - (py - 0.5) * 40 * L.depth - scroll * L.depth * 0.25
      // Faint stars are grouped by tint so the fill colour changes four times, not per star.
      const groups = L.bright ? 1 : 4
      for (let k = 0; k < groups; k++) {
        if (!L.bright) c.fillStyle = `rgb(${TINTS[k]})`
        const s = L.depth > 0.3 ? 1.6 : 1
        for (let i = k; i < L.x.length; i += groups) {
          let x = (L.x[i] + dx) % wrapW
          if (x < 0) x += wrapW
          x -= W * 0.1
          let y = (L.y[i] + dy) % wrapH
          if (y < 0) y += wrapH
          y -= H * 0.1
          if (x < -20 || y < -20 || x > W + 20 || y > H + 20) continue
          let a = L.b[i] * (0.55 + 0.45 * Math.sin(L.sp[i] * t * 2 + L.ph[i]))
          for (const r of ripples) {
            const age = (now - r.t0) / 1400
            const rr = 520 * Math.pow(age, 0.6)
            const d = Math.hypot(x - r.x, y - r.y) - rr
            a *= 1 + 2.2 * Math.exp(-(d * d) / 900) * (1 - age)
          }
          c.globalAlpha = Math.min(1, a)
          const close = Math.abs(x - mx) < LINK_R && Math.abs(y - my) < LINK_R
          if (L.bright) {
            const z = 12 + 10 * L.b[i]
            c.drawImage(sprite!, x - z / 2, y - z / 2, z, z)
            if (close) near.push(x, y)
          } else {
            c.fillRect(x, y, s, s)
            if (close && L.depth > 0.3 && L.b[i] > 0.65) near.push(x, y)
          }
        }
      }
    }

    // constellation lines around the pointer
    if (near.length > 2) {
      c.lineWidth = 1
      const n = near.length / 2
      for (let i = 0; i < n; i++) {
        const ax = near[i * 2]
        const ay = near[i * 2 + 1]
        const fade = 1 - Math.hypot(ax - mx, ay - my) / LINK_R
        if (fade <= 0) continue
        let b1 = -1
        let b2 = -1
        let d1 = 1e9
        let d2 = 1e9
        for (let j = 0; j < n; j++) {
          if (j === i) continue
          const d = Math.hypot(near[j * 2] - ax, near[j * 2 + 1] - ay)
          if (d < d1) {
            d2 = d1
            b2 = b1
            d1 = d
            b1 = j
          } else if (d < d2) {
            d2 = d
            b2 = j
          }
        }
        for (const [j, d] of [
          [b1, d1],
          [b2, d2],
        ]) {
          if (j < 0 || d > 150) continue
          c.globalAlpha = fade * (0.15 + 0.6 * (1 - d / 150))
          c.strokeStyle = 'rgb(170,200,255)'
          c.beginPath()
          c.moveTo(ax, ay)
          c.lineTo(near[j * 2], near[j * 2 + 1])
          c.stroke()
        }
      }
    }

    // shooting stars
    if (now > nextShoot) {
      const fromRight = Math.random() < 0.5
      const ang = rand(0.25, 0.5)
      shoots.push({
        x: fromRight ? rand(W * 0.5, W * 1.05) : rand(W * 0.1, W * 0.7),
        y: rand(-20, H * 0.25),
        dx: (fromRight ? -1 : 1) * Math.cos(ang),
        dy: Math.sin(ang),
        t0: now,
      })
      nextShoot = now + rand(4000, 9000)
    }
    for (let i = shoots.length - 1; i >= 0; i--) {
      const s = shoots[i]
      const u = (now - s.t0) / 950
      if (u > 1) {
        shoots.splice(i, 1)
        continue
      }
      const head = 900 * (1 - Math.pow(1 - u, 3))
      const hx = s.x + s.dx * head
      const hy = s.y + s.dy * head
      const tail = 240
      const g = c.createLinearGradient(hx, hy, hx - s.dx * tail, hy - s.dy * tail)
      g.addColorStop(0, 'rgba(240,244,255,.95)')
      g.addColorStop(1, 'rgba(160,180,255,0)')
      c.globalAlpha = 1 - u * u * u
      c.strokeStyle = g
      c.lineWidth = 1.6
      c.beginPath()
      c.moveTo(hx, hy)
      c.lineTo(hx - s.dx * tail, hy - s.dy * tail)
      c.stroke()
      c.drawImage(sprite!, hx - 9, hy - 9, 18, 18)
    }

    // click ripples
    for (let i = ripples.length - 1; i >= 0; i--) {
      const r = ripples[i]
      const age = (now - r.t0) / 1400
      if (age > 1) {
        ripples.splice(i, 1)
        continue
      }
      const rr = 520 * Math.pow(age, 0.6)
      c.lineWidth = 1.5
      c.strokeStyle = 'rgb(160,190,255)'
      for (const [k, a] of [
        [1, 0.75],
        [0.72, 0.4],
      ]) {
        c.globalAlpha = a * (1 - age)
        c.beginPath()
        c.arc(r.x, r.y, rr * k, 0, Math.PI * 2)
        c.stroke()
      }
    }
    c.globalAlpha = 1
  }

  function loop(now: number) {
    raf = requestAnimationFrame(loop)
    if (now - last < FRAME_MS) return
    last = now
    frame(now)
  }
  function start() {
    cancelAnimationFrame(raf)
    if (still()) {
      frame(performance.now())
      return
    }
    raf = requestAnimationFrame(loop)
  }
  function stop() {
    cancelAnimationFrame(raf)
    raf = 0
  }

  let resizeTimer = 0
  window.addEventListener(
    'resize',
    () => {
      clearTimeout(resizeTimer)
      resizeTimer = window.setTimeout(() => {
        resize()
        if (still()) frame(performance.now())
      }, 150)
    },
    { passive: true },
  )
  document.addEventListener('visibilitychange', () => (document.hidden ? stop() : start()))
  motion.addEventListener?.('change', start)
  if (finePointer) {
    window.addEventListener(
      'pointermove',
      e => {
        mx = e.clientX
        my = e.clientY
        tx = e.clientX / W
        ty = e.clientY / H
      },
      { passive: true },
    )
    document.addEventListener('pointerleave', () => {
      mx = my = -1e4
    })
    // A click on empty space (not on a control or text) sends a ripple through the stars.
    window.addEventListener(
      'pointerdown',
      e => {
        if (still() || e.button !== 0) return
        const el = e.target as Element | null
        if (!el || el.closest('a,button,input,textarea,select,label,summary,[role=button],[contenteditable],#side-bar,#main-content,#footer,#mw-reader-tools,#top-bar,#login-status,#search-top-box')) return
        if (ripples.length < 3) ripples.push({ x: e.clientX, y: e.clientY, t0: performance.now() })
      },
      { passive: true },
    )
  }

  resize()
  start()
  requestAnimationFrame(() => canvas.classList.add('on'))
}
