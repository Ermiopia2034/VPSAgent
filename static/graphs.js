// Dot graphs, design.md section 3: sparkline, mirrored sparkline, meter and segmented bar.
// A graph is one canvas and a draw function over a Ring. CSS sets the canvas size, and the
// grid of 2px dots on a 4px pitch fills it, so a wider sparkline shows more history.
// paint(canvas) draws a graph again on the next animation frame. A change of size or theme
// draws it again at once. This module does not know htmx or the socket; live.js feeds it.

const PITCH = 4
const DOT = 2

// A phone has a fractional device pixel ratio, 2.625 on many, so a 2px dot on a 4px pitch would
// land between device pixels and blur. K is the device pixels of one css pixel on the canvas
// being drawn, and box gives a rect whose edges are whole device pixels, in css pixels.
let K = 1
const q = (v) => Math.round(v * K) / K
const box = (x, y, w, h) => [q(x), q(y), q(x + w) - q(x), q(y + h) - q(y)]

// Ring keeps the last values of one series. null is a frame that did not arrive. It draws
// as an empty column, because a gap is data (design.md section 8).
export class Ring {
  constructor(size) {
    this.buf = new Array(size)
    this.n = 0
  }

  push(v) {
    this.buf[this.n++ % this.buf.length] = v
  }

  // last(k) is the value k frames before the newest, undefined if there is none.
  last(k = 0) {
    return k < Math.min(this.n, this.buf.length) ? this.buf[(this.n - 1 - k) % this.buf.length] : undefined
  }
}

const draws = new Map() // canvas -> draw(ctx, width, height, tokens)
const dirty = new Set()
const sized = new ResizeObserver((entries) => redraw(entries.map((e) => e.target)))
let tokens

// mount draws a graph on a canvas, and draws it again after each paint(canvas).
export function mount(canvas, draw) {
  draws.set(canvas, draw)
  sized.observe(canvas) // the first observation draws it
}

// paint() with no canvas draws every graph again.
export function paint(canvas) {
  if (!dirty.size) requestAnimationFrame(() => redraw([]))
  for (const c of canvas ? [canvas] : draws.keys()) dirty.add(c)
}

function redraw(canvases) {
  for (const c of canvases) dirty.add(c)
  tokens ??= readTokens()
  const todo = [...dirty]
  dirty.clear()
  for (const canvas of todo) {
    const draw = draws.get(canvas)
    if (!draw || !canvas.isConnected) {
      draws.delete(canvas) // a swap removed it
      sized.unobserve(canvas)
      continue
    }
    const dpr = devicePixelRatio, w = canvas.clientWidth, h = canvas.clientHeight
    const W = Math.round(w * dpr), H = Math.round(h * dpr), ctx = canvas.getContext("2d")
    if (!W || !H) continue // a canvas in a hidden view has no size to draw on
    if (canvas.width !== W || canvas.height !== H) Object.assign(canvas, { width: W, height: H })
    ctx.resetTransform()
    ctx.clearRect(0, 0, W, H)
    K = W / w // the exact scale of the backing store, so a snapped edge is a device pixel edge
    ctx.scale(K, K)
    draw(ctx, w, h, tokens)
  }
}

// The colours are the tokens of tokens.css. They change with data-theme (design.md section 14).
function readTokens() {
  const css = getComputedStyle(document.documentElement), v = (name) => css.getPropertyValue(name).trim()
  return { text2: v("--text-2"), border: v("--border"), crit: v("--crit") }
}

new MutationObserver(() => {
  tokens = readTokens()
  redraw(draws.keys())
}).observe(document.documentElement, { attributeFilter: ["data-theme"] })

// spark draws sparkline columns, newest at the right edge: the dot at the row of the value in
// text-2, the dots below it at 30 %, none above. A lane is [ring, y of row 0, -1 up or 1 down],
// and the lanes share one scale. A value at or above threshold is crit until it scrolls off.
function spark(ctx, w, t, lanes, rows, max, threshold = Infinity) {
  const cols = Math.floor((w + DOT) / PITCH), fill = new Path2D(), dots = new Path2D(), hot = new Path2D()
  let scale = max // a percentage keeps 0..100, a rate grows to the highest value in view
  for (const [ring] of lanes) for (let k = 0; k < cols; k++) scale = Math.max(scale, ring.last(k) ?? 0)
  for (const [ring, y0, dir] of lanes) {
    for (let k = 0; k < cols; k++) {
      const v = ring.last(k), x = w - DOT - k * PITCH
      if (v == null) continue
      const row = Math.min(rows - 1, Math.floor((Math.max(0, v) / (scale || 1)) * rows))
      for (let r = 0; r < row; r++) fill.rect(...box(x, y0 + dir * r * PITCH, DOT, DOT))
      ;(v >= threshold ? hot : dots).rect(...box(x, y0 + dir * row * PITCH, DOT, DOT))
    }
  }
  ctx.fillStyle = t.text2
  ctx.globalAlpha = 0.3
  ctx.fill(fill)
  ctx.globalAlpha = 1
  ctx.fill(dots)
  ctx.fillStyle = t.crit
  ctx.fill(hot)
}

const rowsIn = (h) => Math.floor((h + DOT) / PITCH)

// sparkline options: max is the lowest top of the scale (100 for a percentage), threshold
// the value that turns a column crit.
export const sparkline = (ring, { max = 0, threshold } = {}) => (ctx, w, h, t) =>
  spark(ctx, w, t, [[ring, h - DOT, -1]], rowsIn(h), max, threshold)

// mirror is the network graph: receive grows up from the centre, transmit grows down.
export const mirror = (rx, tx, { max = 0 } = {}) => (ctx, w, h, t) => {
  const half = rowsIn(h) >> 1
  spark(ctx, w, t, [[rx, (half - 1) * PITCH, -1], [tx, half * PITCH, 1]], half, max)
}

// meter is one core: a row lit from the bottom for each 10 %. The top row is crit, so a
// pegged core differs from a busy one. The rows that are not lit show the track.
export const meter = (ring) => (ctx, w, h, t) => {
  const rows = rowsIn(h), lit = Math.round(((ring.last() ?? 0) / 100) * rows)
  for (let r = 0; r < rows; r++) {
    ctx.fillStyle = r >= lit ? t.border : r === rows - 1 ? t.crit : t.text2
    ctx.fillRect(...box(0, h - DOT - r * PITCH, DOT, DOT))
  }
}

// bar is a composition with no history: the newest [used, cached, buffers] in percent, on a
// border track, at three opacities. tick marks an alert threshold in percent.
export const bar = (ring, { tick } = {}) => (ctx, w, h, t) => {
  ctx.fillStyle = t.border
  ctx.fillRect(0, 0, w, h)
  ctx.fillStyle = t.text2
  let x = 0, sum = 0
  ;(ring.last() ?? []).forEach((pct, i) => {
    const end = Math.min(w, Math.round((w * (sum += Math.max(0, pct))) / 100))
    ctx.globalAlpha = [1, 0.45, 0.25][i]
    ctx.fillRect(...box(x, 0, end - x, h))
    x = end
  })
  ctx.globalAlpha = 1
  if (tick != null) {
    ctx.fillStyle = t.crit
    ctx.fillRect(...box(Math.round((w * tick) / 100), 0, 1, h))
  }
}
