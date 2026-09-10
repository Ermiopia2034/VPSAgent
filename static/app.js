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

document.addEventListener("click", (e) => {
  const action = e.target.closest("[data-action]")?.dataset.action
  if (action === "theme") toggleTheme()
  if (action === "density") save("density", root.density === "compact" ? "default" : "compact")
})

document.addEventListener("keydown", (e) => {
  if (e.ctrlKey || e.metaKey || e.altKey || e.target.closest("input, textarea, select, [contenteditable]")) return
  if (e.key === "[") save("sidebar", "collapsed")
  if (e.key === "]") save("sidebar", "open")
})

// The server renders its wall clock. The skew carries it forward between page loads.
const wall = document.querySelector("[data-wall]")
const skew = wall ? wall.dataset.wall - Date.now() : 0
setInterval(() => {
  const el = document.querySelector("[data-wall]")
  if (el) el.textContent = new Date(Date.now() + skew).toISOString().slice(11, 16)
}, 1000)
