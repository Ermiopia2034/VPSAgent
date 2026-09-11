// Live data, design.md sections 8 and 14. The socket (ws-connect on body, see live.go) sends
// HTML fragments, tagged with the view they were rendered for, that htmx swaps, and JSON with
// graph frames and the agent connection, that this module reads. It also keeps the live dot,
// pause, and the order of live table rows.
import { Ring, mount, paint, sparkline, mirror, meter, bar } from "./graphs.js"

const HISTORY = 150 // frames per series, as many as the server replays on connect
const rings = new Map()
const ring = (key) => rings.get(key) ?? rings.set(key, new Ring(HISTORY)).get(key)
const graphs = { sparkline, mirror, meter, bar }

// A canvas names its graph: data-graph="sparkline" data-series="cpu" data-max="100".
function mountGraphs(root) {
  const num = (v) => (v == null ? undefined : +v)
  for (const c of root.querySelectorAll("canvas[data-graph]")) {
    const d = c.dataset
    mount(c, graphs[d.graph](...d.series.split(" ").map(ring), { max: +d.max || 0, threshold: num(d.threshold), tick: num(d.tick) }))
  }
}

let last = 0, seenAt = 0, iv = 2000
const deltas = []

// frame pushes one snapshot into the rings. The interval is measured from ts, and a gap over
// 1.5 intervals is an empty column for each frame that did not arrive (design.md section 8).
function frame(f) {
  if (f.ts <= last) return // a replay after a reconnect repeats frames
  if (last) {
    const d = f.ts - last
    deltas.push(d)
    if (deltas.length > 9) deltas.shift()
    iv = [...deltas].sort((a, b) => a - b)[deltas.length >> 1]
    if (d > 1.5 * iv) for (let n = Math.min(Math.round(d / iv) - 1, HISTORY); n > 0; n--) rings.forEach((r) => r.push(null))
  }
  last = f.ts
  for (const [key, r] of rings) {
    r.gone = key in f.s ? 0 : (r.gone ?? 0) + 1
    if (r.gone > HISTORY) rings.delete(key) // gone for the whole history: a removed container
    else if (r.gone) r.push(null)
  }
  for (const key in f.s) ring(key).push(f.s[key])
}

let paused = false, seq = 0, view, socket, open, server = {}, retryAt = 0, focused

// sync tells the server which view this page shows. From here on, fragments for an older
// view are dropped, and the server sends every region of this one again. A closed socket
// would queue the message and send it after the newer one of wsOpen, so it waits for wsOpen.
function sync() {
  if (open && view) socket.send(`${++seq} ${view}`)
}

document.addEventListener("htmx:wsBeforeMessage", (e) => {
  const msg = e.detail.message
  if (msg[0] !== "{") {
    if (paused || !msg.startsWith(`<!--${seq}-->`)) e.preventDefault()
    else focused = document.activeElement?.id
    return
  }
  e.preventDefault()
  const { conn, frames } = JSON.parse(msg)
  if (conn) {
    server = { ...conn, at: Date.now() + conn.retry }
    if (conn.auth && !document.getElementById("auth")) htmx.ajax("GET", location.href, { target: "#main", select: "#main", swap: "outerHTML" })
  }
  const before = last
  frames?.forEach(frame)
  if (last > before) {
    seenAt = Date.now()
    if (!paused) paint()
  }
  render()
})

// A swap replaces a focused control, such as a copy control in the inspector. The new control
// with the same id gets the focus back, so a keyboard user does not lose their place.
document.addEventListener("htmx:wsAfterMessage", () => {
  if (focused && document.activeElement === document.body) document.getElementById(focused)?.focus({ preventScroll: true })
})

document.addEventListener("htmx:wsOpen", (e) => {
  socket = e.detail.socketWrapper
  open = true
  sync()
})

document.addEventListener("htmx:wsClose", (e) => {
  open = false
  const code = e.detail.event.code
  if (code === 4001) location.reload() // the session ended, and the page asks to sign in
  // The extension retries only an abnormal close. A proxy that goes away cleanly must not end the page.
  else if (![1006, 1011, 1012, 1013].includes(code)) setTimeout(e.detail.socketWrapper.reconnect, htmx.config.wsReconnectDelay(0))
  render()
})

// The backoff of apidoc.md section 4, kept so the dot can count down.
htmx.config.wsReconnectDelay = (n) => {
  const d = Math.min(30000, 1000 * 2 ** n) * (0.5 + Math.random() / 2)
  retryAt = Date.now() + d
  return d
}

htmx.onLoad((el) => {
  mountGraphs(el)
  const v = [el, ...el.querySelectorAll("[data-view]")].findLast((x) => x.dataset?.view)
  if (v) {
    view = v.dataset.view
    sync()
  }
  if (el.dataset?.order) reorder(el)
  fade(el)
})

// A feed row that the socket brings, and that this page did not show before, is a new entry. It
// fades in (design.md section 5.4). A changed row comes again without a fade, and a new page or a
// filter shows its rows at once.
const seen = new Set()
function fade(el) {
  const socket = el.matches(".feed tbody, .feed tr")
  for (const tr of el.matches(".feed tr") ? [el] : el.querySelectorAll(".feed tr")) {
    if (socket && !seen.has(tr.id)) tr.classList.add("new")
    seen.add(tr.id)
  }
}

// reorder puts the rows of a live table in the order the server sent, see diff in live.go. A
// changed row arrives at the end of its table. Only rows out of place move.
function reorder(order) {
  const body = document.getElementById(order.id.replace(/-order$/, ""))
  let at = body.firstElementChild
  for (const id of order.dataset.order.split(" ")) {
    const row = document.getElementById(id)
    if (row === at) at = at.nextElementSibling
    else if (row) body.insertBefore(row, at)
  }
}

// Pause keeps the socket and stops painting, design.md section 5.1. The rings still fill.
function togglePause() {
  paused = !paused
  if (!paused) {
    paint()
    sync()
  }
  render()
}

// Phone has no Space key, so a long press on the live dot pauses (design.md section 11). A tap
// must not: a thumb that lands on the header while reading would stop the page. Only pointerup
// cancels the press. A browser sends pointercancel when it takes the gesture for its own long
// press, at about the time the press is due, and that cancelled every second press. The header
// does not scroll, so there is no other reason for a cancel on the dot.
let hold, coarse = false
document.addEventListener("pointerdown", (e) => {
  if (!e.target.closest("#live") || !matchMedia("(pointer: coarse)").matches) return
  coarse = true
  hold = setTimeout(togglePause, 400)
})
document.addEventListener("pointerup", () => clearTimeout(hold))
document.addEventListener("contextmenu", (e) => {
  if (e.target.closest("#live")) e.preventDefault() // the long press is the control, not a menu
})

document.addEventListener("click", (e) => {
  const action = e.target.closest("[data-action]")?.dataset.action
  if (action === "pause") {
    if (!coarse) togglePause()
    coarse = false
  }
  // The reconnect command of the palette. An open socket asks the server to dial the agent now. A
  // closed one reloads: the extension already waits to reconnect, and a second reconnect beside
  // its timer would close each new socket in turn.
  if (action === "reconnect" && open) htmx.ajax("POST", "/reconnect", { target: "#main", select: "#main", swap: "outerHTML" })
  else if (action === "reconnect") location.reload()
})

document.addEventListener("keydown", (e) => {
  if (e.key !== " " || e.ctrlKey || e.metaKey || e.altKey || e.target.closest("button, a, input, select, textarea, [contenteditable], dialog")) return
  e.preventDefault()
  togglePause()
})

// The live dot, design.md section 8. Stale and reconnecting keep the last frame on screen,
// and the numbers lose their ink.
function render() {
  const el = document.getElementById("live")
  if (!el || open === undefined) return // until the socket opens, the state from the server stands
  const wait = (at) => {
    const s = Math.ceil((at - Date.now()) / 1000)
    return s > 0 ? `reconnecting in ${s}s` : "reconnecting"
  }
  const [dot, word] = paused ? ["ring dim", "paused, frames buffered"]
    : !open ? ["warn ring", wait(retryAt)]
    : server.auth ? ["crit", "disconnected"]
    : !server.up ? ["warn ring", wait(server.at)]
    : Date.now() - seenAt > 2 * iv ? ["warn half", "stale"]
    : ["ok", "live"]
  el.firstChild.className = `dot ${dot}`
  el.lastChild.textContent = word
  document.documentElement.dataset.ink = /^(stale|reconnecting)/.test(word) ? "off" : "on"
}
setInterval(render, 1000)
