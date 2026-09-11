// Shell behaviour, design.md sections 2, 4 and 14: theme, density, sidebar and the header
// clock. The head script in layout.html applies the saved values before first paint.
const root = document.documentElement.dataset
const light = matchMedia("(prefers-color-scheme: light)")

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

// Row selection, design.md section 5.2. It is kept by row key (container id or pid), so the
// row stays selected when a sort, a filter or a live frame replaces the table or the row.
let selected = null

function select(row) {
  if (!row) return
  document.querySelector("#grid tr[aria-current]")?.removeAttribute("aria-current")
  row.setAttribute("aria-current", "true")
  row.scrollIntoView({ block: "nearest" })
  selected = row.dataset.key
}

document.addEventListener("htmx:load", () => {
  if (selected) document.querySelector(`#grid tr[data-key="${CSS.escape(selected)}"]`)?.setAttribute("aria-current", "true")
})

document.addEventListener("click", (e) => {
  const action = e.target.closest("[data-action]")?.dataset.action
  if (action === "theme") toggleTheme()
  if (action === "density") save("density", root.density === "compact" ? "default" : "compact")
  select(e.target.closest("#grid tr[data-key]"))
})

document.addEventListener("keydown", (e) => {
  if (e.ctrlKey || e.metaKey || e.altKey || e.target.closest("input:not([type=radio]), textarea, select, [contenteditable]")) return
  if (e.key === "[") save("sidebar", "collapsed")
  if (e.key === "]") save("sidebar", "open")
  if (e.key === "/" && document.getElementById("filter")) {
    e.preventDefault()
    document.getElementById("filter").focus()
  }
  if (e.key === "j" || e.key === "k") {
    const rows = [...document.querySelectorAll("#grid tr[data-key]")]
    const i = rows.findIndex((r) => r.dataset.key === selected) + (e.key === "j" ? 1 : -1)
    select(rows[Math.min(Math.max(i, 0), rows.length - 1)])
  }
})

// The server renders its wall clock. The skew carries it forward between page loads.
const wall = document.querySelector("[data-wall]")
const skew = wall ? wall.dataset.wall - Date.now() : 0
setInterval(() => {
  const el = document.querySelector("[data-wall]")
  if (el) el.textContent = new Date(Date.now() + skew).toISOString().slice(11, 16)
}, 1000)
