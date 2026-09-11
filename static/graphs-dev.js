// The dot graph dev page, redesign-plan.md M2: each graph of graphs.js against synthetic data
// at the 2 s cadence, and 40 sparklines to check the frame rate. Served at /dev/graphs.
import { Ring, mount, paint, sparkline, mirror, meter, bar } from "./graphs.js"

const HISTORY = 320 // frames: the widest sparkline, 1280px, has 320 columns
const feeds = [] // feed(n) pushes frame n into the rings of one graph
const canvases = []

function add(parent, kind, caption, graph, feed) {
  const fig = document.createElement("figure")
  const canvas = Object.assign(document.createElement("canvas"), { className: kind })
  fig.append(canvas)
  if (caption) fig.append(Object.assign(document.createElement("figcaption"), { textContent: caption }))
  document.getElementById(parent).append(fig)
  mount(canvas, graph)
  canvases.push(canvas)
  feeds.push(feed)
}

const wave = (n, period) => 50 + 45 * Math.sin((2 * Math.PI * n) / period)
const walk = (v) => () => (v = Math.min(100, Math.max(0, v + (Math.random() - 0.5) * 20)))

function spark(parent, caption, value, opts) {
  const ring = new Ring(HISTORY)
  add(parent, "spark", caption, sparkline(ring, opts), (n) => ring.push(value(n)))
}

const pct = { max: 100 }
const hot = { max: 100, threshold: 90 }
spark("sparklines", "ramp", (n) => (n % 120) / 1.2, pct)
spark("sparklines", "sawtooth", (n) => (n % 15) * 7, pct)
spark("sparklines", "spike, crit from 90", (n) => (n % 25 ? 12 : 96), hot)
spark("sparklines", "flatline at 0", () => 0, pct)
spark("sparklines", "gaps", (n) => (n % 13 < 2 || n % 7 === 3 ? null : wave(n, 20)), pct)
spark("wide", "random walk, crit from 90, full width: resize the window to change the history", walk(50), hot)
for (let i = 0; i < 40; i++) spark("many", "", walk(Math.random() * 100), hot)

{
  const rx = new Ring(HISTORY), tx = new Ring(HISTORY)
  add("mirrors", "mirror", "receive up, transmit down, with gaps", mirror(rx, tx, { max: 1000 }), (n) => {
    const gap = n % 23 < 2
    rx.push(gap ? null : 120 * wave(n, 30))
    tx.push(gap ? null : 1000 + Math.random() * 2000)
  })
}

// Core 0 stays idle and core 5 stays pegged, the others wander.
;[0, 16, 45, 73, 94, 100].forEach((start, i) => {
  const ring = new Ring(1), value = i % 5 ? walk(start) : () => start
  add("meters", "meter", String(i), meter(ring), () => ring.push(value()))
})

function segments(caption, value, opts) {
  const ring = new Ring(1)
  add("bars", "bar", caption, bar(ring, opts), () => ring.push(value()))
}
segments("memory: used, cached, buffers", () => [45 + Math.random() * 8, 30, 6])
segments("disk at 23 %, tick at 90", () => [22.6], { tick: 90 })
segments("disk at 93 %, tick at 90", () => [93], { tick: 90 })

let n = 0
function step() {
  for (const feed of feeds) feed(n)
  n++
}
while (n < HISTORY) step() // history first, so each graph starts full
setInterval(() => {
  step()
  canvases.forEach(paint)
}, 2000)

// The exit check of M2 is 60 fps with 40 sparklines. The slowest frame shows a stall at a redraw.
const out = document.getElementById("fps")
let frames = 0, slowest = 0, last = performance.now(), since = last
requestAnimationFrame(function tick(now) {
  frames++
  slowest = Math.max(slowest, now - last)
  last = now
  if (now - since >= 2000) {
    out.textContent = `${Math.round((frames * 1000) / (now - since))} fps, slowest frame ${Math.round(slowest)} ms`
    frames = slowest = 0
    since = now
  }
  requestAnimationFrame(tick)
})
