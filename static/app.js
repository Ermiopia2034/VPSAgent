// Shell behaviour, design.md sections 4, 5.2, 6 and 7: theme, density, sidebar, the header clock,
// row selection, the inspector, the keyboard and the command palette. The head script in
// layout.html applies the saved values before first paint. Handlers are on document and look
// elements up when they run, because a history restore replaces the body.
const root = document.documentElement.dataset
const light = matchMedia("(prefers-color-scheme: light)")
const still = matchMedia("(prefers-reduced-motion: reduce)")
const $ = (id) => document.getElementById(id)

function save(key, value) {
  root[key] = value
  try { localStorage.setItem(key, value) } catch {}
}

// A theme that matches the system is not saved, so the page follows the system again.
function toggleTheme() {
  save("theme", root.theme === "light" ? "dark" : "light")
  if (root.theme === (light.matches ? "light" : "dark")) {
    try { localStorage.removeItem("theme") } catch {}
  }
}

light.addEventListener("change", (e) => {
  try { if (localStorage.getItem("theme")) return } catch {}
  root.theme = e.matches ? "light" : "dark"
})

// -- selection and inspector --------------------------------------------------------------

// A row or an alert has data-sel="<kind>:<key>". The selection is kept by that value, so it
// survives a sort, a filter or a live swap of the row.
let selected = null
const rows = () => [...document.querySelectorAll("#main [data-sel]")]
const row = (sel) => rows().find((r) => r.dataset.sel === sel)
const current = () => document.querySelector("#main [data-sel][aria-current]")
const closed = () => sliding > 0 || ($("inspector")?.hidden ?? true)

function select(r) {
  current()?.removeAttribute("aria-current")
  selected = r?.dataset.sel ?? null
  r?.setAttribute("aria-current", "true")
  r?.scrollIntoView({ block: "nearest" })
}

// inspect opens sel in the inspector, or closes it for "". The URL carries sel (design.md
// section 14): an open adds a history entry, a move or a close replaces it. htmx restores an
// entry on Back only when its state says htmx, as it marks an entry before its own push. The
// request brings the view with the new sel for the socket. hx-sync on the inspector aborts an
// older request.
// A close slides the panel out first (design.md section 10), and the request waits for the
// slide, because the response would replace the panel and cut it short.
let opening = false, sliding = 0
function inspect(sel, push) {
  const u = new URL(location)
  sel ? u.searchParams.set("sel", sel) : u.searchParams.delete("sel")
  if (push) history.replaceState({ htmx: true }, "", location.href)
  history[push ? "pushState" : "replaceState"]({ htmx: true }, "", u)
  const insp = $("inspector")
  const load = () => htmx.ajax("GET", u.pathname + u.search, { source: "#inspector", target: "#inspector", select: "#inspector", swap: "outerHTML" })
  clearTimeout(sliding)
  sliding = 0
  if (sel) {
    opening = closed() // only an open from closed slides in: not a move with j or k
    insp.classList.remove("out")
    return load()
  }
  insp.classList.remove("in")
  insp.querySelector("[name=sel]")?.remove() // the filter form must not send the old sel
  if (still.matches) {
    insp.hidden = true
    return load()
  }
  insp.classList.add("out")
  sliding = setTimeout(() => {
    insp.hidden = true
    insp.classList.remove("out")
    sliding = 0
    load()
  }, 140)
}

const show = (sel) => (closed() || $("inspector").querySelector("[name=sel]").value !== sel) && inspect(sel, true)

// go loads a view as a nav link does: main, the nav and the inspector, with a history entry.
const go = (url) => htmx.ajax("GET", url, { source: "#nav", target: "#main", select: "#main", swap: "outerHTML" })

document.addEventListener("htmx:load", ({ target: el }) => {
  if (el.classList?.contains("toast")) return toast(el)
  const insp = el.id === "inspector" ? el : el.querySelector?.("#inspector")
  const sel = insp?.querySelector("[name=sel]")?.value
  if (sel) selected = sel
  if (insp) {
    insp.classList.toggle("in", opening && !insp.hidden && !still.matches)
    opening = false
  }
  // Rows can share a sel, as the events of one container in Activity, so the marked row stays while it has the selection.
  let r = current()
  if (r?.dataset.sel !== selected) {
    r?.removeAttribute("aria-current")
    r = selected && row(selected)
    r?.setAttribute("aria-current", "true")
  }
  if (!el.matches?.("body, .app, #main")) return
  showHint(false)
  // A new page or view scrolls to the selected row, and forgets a selection that it does not show.
  if (r) r.scrollIntoView({ block: "nearest" })
  else selected = null
})

// Esc dismisses the toasts (design.md section 9), then closes the inspector, then clears the filter,
// then clears the selection (design.md section 7).
function escape() {
  const filter = $("filter"), toasts = document.querySelectorAll("#toasts .toast:not(.out)")
  if (toasts.length) return toasts.forEach(dismiss)
  if (!closed()) return inspect("", false)
  if (document.activeElement === filter) filter.blur()
  if (filter?.value) {
    filter.value = ""
    filter.form.requestSubmit()
  } else select(null)
}

// The phone hint of design.md section 11: the long press that pauses is not discoverable, so the
// Containers list says it once, on a touch screen only.
function showHint(hide) {
  const el = $("hint")
  if (!el || !matchMedia("(pointer: coarse)").matches) return
  if (hide) try { localStorage.setItem("hint", "seen") } catch {}
  let seen = hide
  try { seen = seen || !!localStorage.getItem("hint") } catch {}
  el.hidden = seen
}

// copy writes text to the clipboard, and the control that asked shows a check for a moment.
function copy(text, btn) {
  navigator.clipboard?.writeText(text).then(() => {
    btn?.setAttribute("data-copied", "")
    setTimeout(() => btn?.removeAttribute("data-copied"), 1200)
  })
}

// -- toasts, design.md section 9 -------------------------------------------------------------

// A toast stays 8 s, or until a click or Esc. A fourth toast folds the stack into one line.
function toast(t) {
  const box = $("toasts"), shown = [...box.querySelectorAll(".toast:not(.out)")]
  if (shown.length > 3 || box.querySelector(".sum:not(.out)")) {
    const sum = box.querySelector(".sum:not(.out)") ?? box.appendChild(tag("div", "toast sum", ""))
    const folded = shown.filter((x) => x !== sum)
    sum.n = (sum.n ?? 0) + folded.length
    sum.className = `toast sum ${shown.some((x) => x.classList.contains("crit")) ? "crit" : "warn"}`
    sum.replaceChildren(tag("p", "", `${sum.n} new alerts`), Object.assign(tag("button", "link", "view all"), { type: "button" }))
    sum.lastChild.dataset.go = "/alerts"
    folded.forEach((x) => x.remove())
    t = sum
  }
  clearTimeout(t.timer)
  t.timer = setTimeout(() => dismiss(t), 8000)
}

function dismiss(t) {
  t.classList.add("out")
  setTimeout(() => t.remove(), 120)
}

document.addEventListener("click", (e) => {
  const t = e.target, action = t.closest("[data-action]")?.dataset.action
  if (t.closest(".toast")) dismiss(t.closest(".toast")) // then a link in it runs below
  if (t.localName === "dialog") return t.close() // a click on the backdrop
  if (t.classList?.contains("app")) return closed() || inspect("", false) // the scrim under 1280px
  if (action === "hint") return showHint(true)
  if (t.closest("[role=option]")) $("palette").close() // then the option runs below, like any control
  if (action === "theme") toggleTheme()
  if (action === "density") save("density", root.density === "compact" ? "default" : "compact")
  if (action === "palette") togglePalette()
  if (action === "keys") $("keys")?.showModal()
  if (action === "close") inspect("", false)
  if (action === "copy-snapshot") fetch("/snapshot").then((r) => r.text()).then((s) => navigator.clipboard?.writeText(s))
  if (action === "api-docs") window.open("/docs/api", "_blank", "noopener")
  const el = t.closest("[data-copy], [data-inspect], [data-go], #main [data-sel]")
  const d = el?.dataset ?? {}
  if (d.copy) copy(d.copy, el)
  else if (d.inspect) inspect(d.inspect, true)
  else if (d.go) go(d.go)
  else if (d.sel) {
    select(el)
    show(d.sel)
  }
})

document.addEventListener("keydown", (e) => {
  const mod = e.metaKey || e.ctrlKey, key = e.key?.toLowerCase() // autofill sends a keydown without a key
  if (mod && key === "k") {
    e.preventDefault()
    return togglePalette()
  }
  if (mod && e.shiftKey && key === "l") {
    e.preventDefault()
    return toggleTheme()
  }
  if (e.target.id === "palette-q") return paletteKey(e)
  if (mod || e.altKey || document.querySelector("dialog[open]")) return // an open dialog closes on Esc by itself
  if (e.key === "Escape") {
    e.preventDefault() // also keeps a search field from clearing itself
    return escape()
  }
  if (e.target.closest("input:not([type=radio]), textarea, select, [contenteditable]")) return
  const view = { 1: "overview", 2: "containers", 3: "processes", 4: "activity" }[e.key]
  if (view) $("nav-" + view)?.click()
  else if (e.key === "[" || e.key === "]") save("sidebar", e.key === "[" ? "collapsed" : "open")
  else if (e.key === "/" && $("filter")) {
    e.preventDefault()
    $("filter").focus()
  } else if (e.key === "?") $("keys")?.showModal()
  else if (e.key === "c" && selected) copy(selected.slice(selected.indexOf(":") + 1), closed() ? current()?.querySelector(".copy") : $("insp-copy"))
  else if (e.key === "Enter" && selected && !e.target.closest("a, button")) show(selected)
  else if (e.key === "j" || e.key === "k") {
    const all = rows(), was = selected, i = all.indexOf(current()) + (e.key === "j" ? 1 : -1)
    const r = all[Math.min(Math.max(i, 0), all.length - 1)]
    if (!r || r === current()) return
    select(r)
    if (!closed() && selected !== was) inspect(selected, false) // the inspector follows the selection
  }
})

// -- command palette, design.md section 7 --------------------------------------------------

// /palette lists containers, processes and alerts. The list loads with the page and again at
// each open, and matching is local, so a key press does not wait for a round trip.
let listed = []
const load = () => fetch("/palette").then((r) => r.json()).then((l) => {
  const changed = JSON.stringify(l) !== JSON.stringify(listed)
  listed = l
  if (changed && $("palette")?.open) results()
}, () => {})
load()

const mac = /Mac/.test(navigator.userAgent)
const views = [["Overview", "/", "1"], ["Containers", "/containers", "2"], ["Processes", "/processes", "3"], ["Activity", "/activity", "4"], ["Alerts", "/alerts"]]
  .map(([title, path, key]) => ({ group: "views", title, go: path, key }))
const commands = [["Pause or resume", "pause", "Space"], ["Light or dark theme", "theme", mac ? "⌘⇧L" : "Ctrl Shift L"], ["Density", "density"],
  ["Filter to unhealthy", "/containers?state=unhealthy"], ["Filter to stopped", "/containers?state=stopped"],
  ["Copy snapshot as JSON", "copy-snapshot"], ["Reconnect", "reconnect"], ["Open API docs", "api-docs"], ["Keyboard shortcuts", "keys", "?"]]
  .map(([title, run, key]) => ({ group: "commands", title, key, ...(run[0] === "/" ? { go: run } : { action: run }) }))

function togglePalette() {
  if (!$("palette") || $("palette").open) return $("palette")?.close() // the dev page has no palette
  $("palette-q").value = ""
  $("palette").showModal()
  results()
  load()
}

// rank is how well q matches an item: 3 the title starts with q, 2 the title or a key contains q,
// 1 the title has the letters of q in order, 0 no match. Keys such as a full Coolify name or a
// command line match only as text, because their hashes hold the letters of almost any query.
function rank(q, it) {
  const title = it.title.toLowerCase()
  if (title.startsWith(q)) return 3
  if ([title, ...(it.keys ?? [])].some((k) => k.toLowerCase().includes(q))) return 2
  let i = 0
  for (const ch of title) if (ch === q[i]) i++
  return +(i === q.length)
}

function tag(name, className, text, role) {
  const el = Object.assign(document.createElement(name), { className, textContent: text })
  if (role) el.setAttribute("role", role)
  return el
}

// results lists the matches by group, five at most for containers, processes and alerts. An
// empty query lists the views and commands.
function results() {
  const q = $("palette-q").value.trim().toLowerCase(), list = $("palette-list")
  list.replaceChildren()
  for (const group of ["containers", "processes", "alerts", "views", "commands"]) {
    const fixed = group === "views" || group === "commands"
    const hits = [...listed, ...views, ...commands].filter((it) => it.group === group)
      .map((it) => [q ? rank(q, it) : +fixed, it]).filter(([r]) => r)
      .sort((a, b) => b[0] - a[0]).slice(0, fixed ? undefined : 5)
    if (hits.length) list.append(tag("li", "group", group, "presentation"), ...hits.map(([, it]) => option(it)))
  }
  if (!list.children.length) list.append(tag("li", "group", "Nothing matches.", "presentation"))
  move(1)
}

// An option carries the data attributes that the click handler runs.
let options = 0
function option(it) {
  const li = tag("li", "", "", "option")
  li.id = "opt-" + ++options
  if (it.go) li.dataset.go = it.go
  else if (it.sel) li.dataset.inspect = it.sel // an alert opens beside the current view
  else li.dataset.action = it.action
  li.append(tag("span", it.mono ? "mono" : "", it.title), tag("span", it.group === "alerts" ? "dim" : "dim mono", it.detail ?? ""))
  if (it.key) li.append(tag("kbd", "", it.key))
  return li
}

// move highlights the option d steps from the highlighted one, and wraps.
function move(d) {
  const opts = [...document.querySelectorAll("#palette-list [role=option]")]
  const i = opts.findIndex((o) => o.hasAttribute("aria-selected"))
  opts[i]?.removeAttribute("aria-selected")
  const next = opts[(i + d + opts.length) % opts.length]
  next?.setAttribute("aria-selected", "true")
  next?.scrollIntoView({ block: "nearest" })
  $("palette-q").setAttribute("aria-activedescendant", next?.id ?? "")
}

function paletteKey(e) {
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.preventDefault()
    move(e.key === "ArrowDown" ? 1 : -1)
  } else if (e.key === "Enter") {
    e.preventDefault() // the focus goes back to the control that opened the palette, and Enter must not press it
    document.querySelector("#palette-list [aria-selected]")?.click()
  }
}

document.addEventListener("input", (e) => {
  if (e.target.id === "palette-q") results()
})

// The server renders its wall clock. The skew carries it forward between page loads.
const wall = document.querySelector("[data-wall]")
const skew = wall ? wall.dataset.wall - Date.now() : 0
setInterval(() => {
  const el = document.querySelector("[data-wall]")
  if (el) el.textContent = new Date(Date.now() + skew).toISOString().slice(11, 16)
}, 1000)
