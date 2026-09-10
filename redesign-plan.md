# Dashboard redesign, implementation plan

Companion to `DESIGN.md` (what to build) and `API.md` (what the data is). This document is
sequence and acceptance only. Where a decision is already made, this plan points at the section
instead of repeating it. If the two ever disagree, `DESIGN.md` wins on look and behavior,
`API.md` wins on data.

## Sequencing logic

Three rules drive the order below.

0. **Redesign in place, do not rewrite.** The stack stays htmx, per `DESIGN.md` §14. This is a
   visual and interaction rebuild of an existing working app, not a greenfield project. Templates
   get restructured, the CSS is replaced wholesale, and two small JS modules are added. The
   socket plumbing that already works keeps working.
1. **Fixture before socket.** A saved `/snapshot` response drives every view until M3. Debugging
   layout and live data at the same time doubles the work. `API.md` §7 has the capture command.
2. **Grammar before surface.** The row shape (`DESIGN.md` §5.2) and the dot graphs (§3) are used
   by every view. Build them once, early, or they get reinvented three times inconsistently.
3. **Backend track runs in parallel.** Two things in `DESIGN.md` cannot be built from the agent
   alone: the token proxy (`API.md` §2) and alert history (§5.4, §5.5). Both are backend work.
   They start at M0 so they are ready when the frontend needs them.

All work happens on `main`. Each milestone replaces the old interface in place, so there is no
second branch and no cutover.

---

## M0. Foundation

**Goal:** an empty app that already looks like the product.

- Stack is settled: htmx stays, per §14. Measured round trip is 183ms average, 260ms worst case,
  which is fine for the server-side interactions in §14 and is why sort, filter and selection can
  stay as round trips. Two things are local because they cannot afford it: the dot graphs and the
  command palette. Record the measurement in the repo README so the next person does not
  relitigate it.
- Token system as CSS custom properties, both themes, per §2. One source file, no hardcoded
  colors anywhere else in the codebase from this point on. The old stylesheet is deleted, not
  extended.
- Fonts self-hosted and subset, per §2 and §14.
- App shell: sidebar, header, main, inspector slot, per §4. Nav routes to four empty views.
- Theme switching via `data-theme`, following `prefers-color-scheme`, persisted.
- URL-as-state via `hx-push-url`, per §14. Even with nothing to store yet, retrofitting this
  later means touching every template.

**Exit:** all four routes reachable, sidebar collapse works, theme toggle works, no hardcoded
color or font-size outside the token file. A grep for `#` in component styles returns nothing.

**Risk:** keeping fragments of the old CSS "for now". The redesign is the point; a half-replaced
stylesheet produces a dashboard that looks like neither design.

---

## M1. Table grammar

**Goal:** one row component that every table uses.

- Build the Containers table from a fixture, per §5.2. Row anatomy, the status glyph table,
  the name-stripping rule, the memory limit rule, sort, filter, the segmented state control.
- Extract the row and table into something the Processes view can reuse with different columns.
- Processes view from the same fixture, per §5.3, including the default sort by memory and the
  mono treatment for numeric users.

**Exit:** both tables render from a fixture, sort and filter work, keyboard `j`/`k` moves
selection, sort choice survives reload. The name-stripping rule is unit tested against the real
Coolify names in the fixture, including the bare-hash case and the collision case in §5.2.

**Risk:** the two tables drifting into two components. If Processes needs a change the shared row
cannot express, change the shared row.

---

## M2. Dot graph engine

**Goal:** the four graph primitives from §3, on canvas, driven by a plain array.

- Sparkline, meter, mirrored sparkline, segmented bar. Each takes a ring buffer and a token set.
- Theme awareness per §14: read the CSS variables, repaint on theme change.
- Threshold coloring, including the history rule in §3 (a past spike stays red until it scrolls
  off).
- A dev page rendering all four against synthetic data at 2s cadence: a ramp, a sawtooth, a
  spike, a flatline, and a series with gaps.

**Exit:** the dev page runs at 60fps with 40 sparklines mounted. Theme switch repaints correctly.
Gaps render as empty columns, per §8.

**Risk:** reaching for a charting library. §13 explains why not. If canvas performance is the
worry, the dev page is the test, not a library swap.

---

## M3. Live data

**Goal:** the fixture goes away.

- Server-side snapshot diffing per §14: hold the previous snapshot, compare, emit `hx-swap-oob`
  fragments only for rows that changed. This is the milestone's real work and the reason the
  process table does not repaint on a cpu tick.
- Swap targets defined for every live region: the four overview numbers, cores, network, swap,
  each table row keyed by container id or pid, the sidebar alert count.
- Reconnect via the extension's `ws.reconnect`, then verify the terminal-vs-retryable
  distinction in `API.md` §4 still holds. A 401 must not retry-loop; if the extension retries
  unconditionally, add a close listener.
- The graph JS module from M2 wired to its own listener on the same socket, ring buffers filling.
- Connection states in the header, per §8, all five.
- Pause via `htmx:wsBeforeMessage` and `preventDefault()`, per §14. The graph module reads the
  same flag.
- First paint server-rendered from `GET /snapshot`, including the 503 case, per §8.
- Frame-gap detection, per §8.

**Exit:** the dashboard runs live for an hour without a memory climb. Killing the agent shows
`reconnecting` with a countdown, restarting it recovers without a page reload. Pause holds a
stable table. Throttling the network in devtools produces `stale`, not a crash.

**Do now, not later:** the diff granularity. A server that re-renders the whole table body every
2s will work and will feel exactly like the dashboard being replaced. Row-level OOB swaps are the
requirement, and retrofitting them after the templates are built means restructuring all of them.

**Risk:** two owners of one DOM subtree. The server owns row content, the JS module owns canvas
inside those rows. Rows must be keyed by container id or pid, and a swap must not destroy a
canvas that the module still holds a reference to. Re-acquire canvas references on
`htmx:afterSettle`, or keep the graphs outside the swapped region.

---

## M4. Selection, inspector, palette

**Goal:** the product becomes navigable without a mouse.

- Inspector per §6, all three variants. The container variant's "recent activity" section can
  render from the live feed only until M5.
- Full shortcut map per §7, plus the `?` sheet.
- Command palette per §7: fuzzy search over containers, processes, views, commands.
- The `Esc` cascade in §7 (inspector, then filter, then selection). It is three behaviors on one
  key and it is easy to get subtly wrong.
- Selection edge case from §5.3: a selected process that leaves the top 40.

**Exit:** every action in the shortcut table works. The palette finds a container by partial name,
by full Coolify name, and by image. Tab order through the shell is sane and focus is visible
everywhere, per §0's quality floor in the skill of the design doc's §13 list.

---

## M5. Alerts and activity

**Goal:** history, which the agent does not have.

Depends on backend track B below. Do not start the frontend half until B ships.

- Activity feed per §5.4: backend for history, socket for new rows, day grouping, the one fade-in.
- Alerts views per §5.5: active keyed by `key` with in-place updates, the reminder rule, the 30s
  resolve linger, paginated history.
- Live alert behavior per §9: sidebar count, toast stack, row glyph update. Nothing else.
- Wire the inspector's recent-activity section to the backend.

**Exit:** trigger `docker run --rm --name test-crash alpine sh -c 'exit 3'` and watch, in order:
the event rows in Activity, the `container_crash` toast, the sidebar count. Reload the page and
the crash is still in the feed. That last part is what proves the backend path, since the socket
has no replay.

**Risk:** treating one-shot rules as state rows. `API.md` §3.3 lists which rules never resolve.
A `container_crash` row that sits in "active" forever is the bug this note prevents.

---

## M6. Responsive

**Goal:** the 2am phone screen.

- Three layouts per §11.
- Phone-specific: bottom tabs, two-line list rows, full-screen inspector sheet, the long-press
  pause and its one-time hint.
- Verify the dot graphs at phone pixel density. The 4px pitch was chosen for desktop and may need
  a device-pixel-ratio pass.

**Exit:** tested on a real phone over the real domain, not just a devtools viewport. The Overview
answers "is anything wrong" without scrolling. A crash alert arriving while the phone screen is
on behaves per §9.

**Risk:** treating phone as a scaled-down desktop. §11 is explicit that it is the primary layout
for the most important job.

---

## M7. Polish

**Goal:** remove the tells.

- Motion budget per §10, and nothing outside it. Audit for stray transitions.
- `prefers-reduced-motion` per §10.
- Copy pass per §12: every label, empty state, and error rewritten against the rules there.
- Read §13 as a checklist and fix anything that crept in.
- Accessibility: keyboard focus visible, color never the only carrier (the glyph table in §5.2
  is the mechanism), contrast checked in both themes.
- Empty and degraded states per §8: no containers, no swap, agent starting, auth failed.

**Exit:** a side-by-side against the current dashboard at the same moment, on the same data, on
desktop and phone. If the answer to "which is better" needs discussion, something in §13 was
missed.

---

## M8. Cleanup

All work is on `main`, so each milestone is live when it deploys. There is nothing to cut over.

- If a live-data bug appears only under real load, which is the failure mode the row-level OOB
  diffing in M3 could plausibly introduce, redeploy `725c4ca`, the last commit before the
  redesign, while the fix is made.
- Delete the fixture-driven dev pages, or keep them behind a route and document them. They are
  useful for the next redesign.

---

## Backend track, parallel

### Track A. Token proxy

Blocks the web dashboard shipping to anything but your own machine. Start at M0, needed by M3.

`API.md` §2 explains why and gives two options. Option 1, one upstream socket fanned out to
session-authenticated browser clients, needs no agent change. With htmx this is not an extra
layer: the dashboard server is already the thing rendering fragments, so it holds the token, keeps
one upstream connection to the agent, and the browser never sees either.

That is a real advantage of staying htmx here. A client-rendered dashboard would have needed a
proxy built specifically to hide the token. This one needs the server it already has.

**Exit:** the page source contains no agent token, and the dashboard works with the agent
unreachable from the public internet.

### Track B. Webhook receiver and alert store

Blocks M5. Start at M0.

- Endpoint accepting the alert JSON in `API.md` §3.3, authenticated with `WEBHOOK_TOKEN`.
- Persist events and alerts. Deduplicate on `key` per the agent-restart caveat in `API.md` §8.
- Read APIs: activity feed paginated by day, alert history filterable by rule and severity,
  recent activity for one container.
- Set `WEBHOOK_URL` in `/etc/vpsagent.env` and restart the agent. It is currently unset, so
  nothing is being recorded today. Every hour before this ships is an hour of history lost.

**Exit:** a crash triggered on the server appears in the read API within a second and survives a
dashboard reload.

---

## Ordering summary

```
M0 ──── M1 ──── M2 ──── M3 ──── M4 ──── M5 ──── M6 ──── M7 ──── M8
 │                       ▲               ▲
 ├── Track A ────────────┘               │
 └── Track B ────────────────────────────┘
```

M1 and M2 can run in parallel if two people are on it. M2 is the only milestone that is entirely
client-side JS, so it is also the easiest to hand to someone else. Everything else is a chain.

## Definition of done, per milestone

A milestone is done when it is deployed somewhere reachable, not when it works locally. The dot
graphs at real network latency, the phone layout on a real phone, the reconnect logic against a
real `systemctl restart vpsagent`. Local-only completion has hidden every interesting bug in this
project so far.
