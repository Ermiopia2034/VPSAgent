# dash.gafattechnologies.com, design spec

A UI/UX specification for rebuilding the vpsagent dashboard. Read alongside `API.md`, which
defines the data. This document defines what the person sees and does with it.

## 0. The reference, and why

**Linear** is the reference. Not its logo or its exact colors, its way of working:

- Dense by default. A screen shows a lot, and every pixel earns its place.
- Keyboard first. Everything reachable without a mouse, a command palette for the rest.
- Quiet surfaces, layered by tone instead of by shadow. Borders do the work.
- Status is a small colored dot next to text, never a big colored block.
- One accent color for interaction. Semantic colors only mean something.
- Motion answers the user. Nothing moves on its own except live data.
- Details live in a side inspector that slides in, not in a modal that blocks the page.

It fits this product for a specific reason: the primary user lives in btop and zellij. The
htmx version failed on feel, not on data. A Linear-grade interface gives the terminal person a
GUI they will not resent, and it gives the phone at 2am a screen that says what is wrong in
one glance.

Where this spec adds something Linear does not have, it takes it from btop: the dot-matrix
graph language. That is the one memorable element. Everything else stays disciplined.

## 1. Who and what for

One host, one operator, several devices. Jobs, in priority order:

1. **Glance.** Is anything wrong right now. Answered in under a second from any screen size.
2. **Locate.** Which container or process is causing the number I just saw.
3. **Watch.** Leave it open on a second monitor and notice change peripherally.
4. **Read back.** What happened at 03:12 when the push notification arrived.

The four views map to those jobs: Overview, Containers and Processes, the dot graphs everywhere,
and Activity.

## 2. Tokens

### Color, dark (default)

The base is a neutral near-black, deliberately not black. Surfaces step up in lightness, never
in shadow. There is no hue in the base: an instrument that is tinted reads as a product, and a
tint next to `warn` makes the eye argue about which one is the status.

| Token | Hex | Use |
|---|---|---|
| `canvas` | `#0E0F11` | page background |
| `surface` | `#16181B` | panels, sidebar, inspector |
| `surface-2` | `#1F2226` | hovered rows, selected rows, inputs |
| `border` | `#2A2E33` | all dividers and panel edges |
| `border-strong` | `#3B4048` | focused inputs, active tab underline |
| `text` | `#EDEEF0` | primary |
| `text-2` | `#9DA2AA` | secondary, labels, timestamps |
| `text-3` | `#6B7078` | disabled, placeholders, de-emphasized numbers |
| `accent` | `#FFFFFF` | focus ring, links, selection, active nav, the command palette highlight |
| `ok` | `#57C989` | healthy, running, resolved |
| `warn` | `#E8B454` | warn severity, `starting`, load approaching limit |
| `crit` | `#EF6B6B` | crit severity, exited non-zero, unhealthy, OOM |

Status colors are reserved. They never decorate. If a thing is not a status, it is not green,
amber or red. The accent is white, so those three are the only hues on the screen, and the
accent is the only thing that means "you can click this": a focus ring, a 2px bar at the left
edge of the active row, a white button, or the palette highlight at 15%.

The accent carries no hue, so a link cannot be a colour. Links are underlined, 2px below the
baseline. Colour was never allowed to be the only carrier anyway.

### Color, light

Same structure, for daytime and for people who reject dark themes. Toggled from the palette,
follows `prefers-color-scheme` by default.

| Token | Hex |
|---|---|
| `canvas` | `#FAFAFA` |
| `surface` | `#FFFFFF` |
| `surface-2` | `#F1F2F4` |
| `border` | `#E3E4E8` |
| `border-strong` | `#C6C8CE` |
| `text` | `#191A1C` |
| `text-2` | `#5B5E66` |
| `text-3` | `#8A8E97` |
| `accent` | `#18181B` |
| `ok` | `#1E9E5A` |
| `warn` | `#B87A12` |
| `crit` | `#C93B3B` |

### Type

Two faces from one family, so they agree on x-height and weight: **IBM Plex Sans** for
everything, **IBM Plex Mono** only for strings that are actually code. Both are open source and
self-hosted from the dashboard's own origin. No third-party font requests.

| Role | Face | Size / line | Weight |
|---|---|---|---|
| body, table cells, labels | Sans | 13 / 1.45 | 400 |
| emphasized cell, row title | Sans | 13 / 1.45 | 500 |
| small (timestamps, units, secondary meta) | Sans | 11.5 / 1.4 | 400 |
| section title | Sans | 15 / 1.3 | 500 |
| page title | Sans | 18 / 1.25 | 500 |
| the four overview numbers | Sans | 28 / 1.1 | 500 |
| command lines, image tags, container ids, hostnames | Mono | 12 / 1.5 | 400 |

Every number in the interface sets `font-variant-numeric: tabular-nums` so columns of values do
not jitter as digits change twice a second. This one line does more for the "feels alive but
calm" quality than any animation.

No uppercase labels anywhere. Sentence case throughout. Labels sit beside values, not above them
in a smaller eyebrow, unless the layout genuinely stacks.

### Spacing, shape, elevation

- 4px grid. Common gaps: 4, 8, 12, 16, 24.
- Table row height 32px. Overview stat blocks 88px tall.
- Radii: 4px on controls and pills, 6px on panels. Nothing larger.
- No drop shadows on surfaces. Layering comes from `surface` on `canvas` and a 1px `border`.
  The only shadowed elements are the command palette and popovers, which float above content:
  `0 8px 24px rgba(0,0,0,0.35)` dark, `0 8px 24px rgba(25,26,28,0.12)` light.
- Sidebar 220px. Inspector 380px. Both collapsible.

## 3. The signature element: dot graphs

btop draws with braille dots. This dashboard draws with a dot grid. Every time-series in the
product, and every meter, uses the same construction, which is what makes the screen read as
one system instead of a collection of chart widgets.

**Sparkline.** A grid of 2px dots on a 4px pitch, 8 rows tall (30px including padding), one
column per snapshot, newest at the right edge. For a given column, the dot at the value's row is
drawn at full opacity in `text-2`, the dots below it at 30% opacity, the dots above it not at all.
Width sets the history: a 240px sparkline holds 60 columns, two minutes at the 2s interval.

```
· · · · · · · · · · · ● · · ·        ← 8 rows
· · · · · · · · ● ● ● ○ ● · ·
· · · · · ● ● ● ○ ○ ○ ○ ○ ● ●
· · · ● ● ○ ○ ○ ○ ○ ○ ○ ○ ○ ○
● ● ● ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○
○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○
○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○
○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○ ○
      ● = value dot   ○ = fill at 30%   · = empty
```

When the series crosses its threshold (disk 90%, load `cores * 1.5`), the value dots for those
columns switch to `crit`. History stays honest: a spike ten seconds ago is still red ten seconds
later, until it scrolls off.

**Meter.** The same dots stacked vertically, 10 rows, one column. Rows lit from the bottom equal
the percentage in tens. Row 10 alone is drawn in `crit`, so a pegged core is visibly different
from a busy one. Six cores make six columns, side by side, 14px apart. This is the per-core
display on Overview.

```
·  ·  ·  ·  ·  ·
·  ·  ·  ·  ·  ·
·  ·  ·  ·  ·  ·
·  ·  ·  ●  ·  ·
·  ·  ●  ●  ·  ·
●  ●  ●  ●  ·  ●
●  ●  ●  ●  ●  ●
●  ●  ●  ●  ●  ●
●  ●  ●  ●  ●  ●
●  ●  ●  ●  ●  ●
C0 C1 C2 C3 C4 C5
```

**Mirrored sparkline.** Network only. Receive grows upward from a center line, transmit grows
downward, 5 rows each. One glance shows direction and volume.

**Segmented bar.** For memory and disk, where the composition matters more than the history. A
4px tall bar, `border` as the track, segments in `text-2` at three opacities: used at 100%,
cached at 45%, buffers at 25%. Free is the empty track. A 1px `crit` tick marks the alert
threshold on disks. No history on bars; the sparkline beside them has it.

Implementation is a single `<canvas>` per graph, redrawn on each frame with the ring buffer from
`API.md` section 5. SVG with 480 circles per sparkline will not survive 32 containers.

Everything below this section is quiet on purpose. The dots are the accessory. There is one.

## 4. Structure

```
┌────────┬───────────────────────────────────────────────┬──────────────┐
│        │ ● live   mail.gafattechnologies.com   up 45d  │              │
│ Gafat  ├───────────────────────────────────────────────┤              │
│        │                                               │              │
│ Over.. │                                               │  inspector   │
│ Contai.│                                               │  (closed by  │
│ Proces.│               main view                       │   default,   │
│ Activ. │                                               │   380px when │
│        │                                               │   open)      │
│        │                                               │              │
│ 2 alerts│                                              │              │
│        │                                               │              │
│ ⌘K     │                                               │              │
└────────┴───────────────────────────────────────────────┴──────────────┘
```

**Sidebar, 220px.** Wordmark top-left, then four navigation rows, each 32px, icon plus label,
with the active one on `surface-2` and a 2px `accent` bar at its left edge. Beneath them, an
alerts row that shows the count of active alerts with a `crit` or `warn` dot, and is itself the
route into the alerts list. At the bottom, a single row reading "Search and commands" with a
`⌘K` hint, plus the theme and density toggles as icon buttons. Collapses to 48px icon-only
with `[`, expands with `]`.

**Header, 40px.** One line, left aligned: a live-status dot with its word, the hostname in mono,
uptime, and at the far right the current time in the server's timezone with a small "server
time" label. The live dot is the connection state, see section 8. There is no page title in the
header; the main view carries its own.

**Main view.** Scrolls independently. 24px padding. Content left aligned to a max width of
1280px; beyond that the view pads out rather than stretching tables to unreadable lengths.

**Inspector, 380px.** Slides in from the right when a row is selected, over the main view on
narrow screens, beside it on wide. Closes with `Esc` or by selecting nothing. Content depends on
what is selected, see section 6.

**Command palette.** Centered, 560px wide, opens with `⌘K` / `Ctrl+K`. Fuzzy search across
containers, processes, views and commands. Section 7.

## 5. Views

### 5.1 Overview

The glance view. Answers "is anything wrong" in the top 88px, then gives the shape of the
machine below.

```
 Overview                                                  paused ⎵   density ▾

 ┌ cpu ──────────────┐ ┌ memory ───────────┐ ┌ disk / ───────────┐ ┌ load ────────┐
 │ 16.9%             │ │ 49.1%             │ │ 22.6%             │ │ 0.47         │
 │ ·····●●●···●●●●·  │ │ ▇▇▇▇▇▇▇▇▇▓▓▓▓░░░░ │ │ ▇▇▇▇░░░░░░░░░░│░░ │ │ 0.84  0.97   │
 │ ·····○○○···○○○○·  │ │ 5.7 GiB of 11.7   │ │ 43.6 of 192.7 GiB │ │ ····●●··●··· │
 └───────────────────┘ └───────────────────┘ └───────────────────┘ └──────────────┘

 Cores                    Network eth0                  Swap
 · · · · · ·              ○○○●●●○○○○○●●                 ▇░░░░░░░░░░░░░░░░░
 · · ● · · ·              ────────────── 7.2 KB/s ↓     8 MiB of 8 GiB
 ● ● ● ● · ●              ○○○○○○○○●●○○○ 5.6 KB/s ↑
 ● ● ● ● ● ●
 C0 C1 C2 C3 C4 C5

 Containers                                          32 running · 0 stopped   view all

 ●  n8n                 healthy    0.4%  ▁▁▂▁▁▁▁▁▂▁     429 MiB  of 2 GiB
 ●  core                healthy   14.9%  ▂▃▅▃▂▃▄▅▃▂     170 MiB
 ●  open-webui          healthy    0.3%  ▁▁▁▁▁▁▁▁▁▁     725 MiB
 ○  worker-2                       0.9%  ▁▁▁▂▁▁▁▁▁▁     120 MiB
 ●  coolify-proxy       healthy    3.1%  ▂▂▂▂▃▂▂▂▂▂      61 MiB
    … 27 more

 Alerts                                                                  view all
 ●  disk_high   disk / at 91%                     firing   12 min
 ○  load_high   load1 2.1 (limit 9.0)             resolved 2 h
```

**The four numbers.** cpu, memory, disk (root mount), load1. 28px tabular numerals, the label
beside the number in `text-2`, a sparkline or segmented bar beneath, a one-line detail in small
text. These four are the only large type in the product. When one is in a firing alert its
number turns `crit` and the block gets a 1px `crit` border. Nothing pulses.

**Cores, network, swap** share one row beneath. Cores is the meter stack. Network is the mirrored
sparkline with rates as text beside it. Swap is a bar; when `swap_total` is 0 the block reads
"no swap" in `text-3`.

**Containers** shows the top five by CPU, then "… N more" as a link. Row format is the same as
the Containers view, section 5.2, so the eye learns one row shape.

**Alerts** shows active first, then anything resolved in the last hour, capped at five.

**Paused.** The header carries a pause toggle, `Space` as the shortcut. Paused keeps the socket
open and stops repainting. The live dot turns to a hollow ring and the header reads "paused,
frames buffered". Unpause paints the latest frame. This is the btop pause, and the most-used
control after navigation, because reading a sorted table that re-sorts twice a second is
impossible.

### 5.2 Containers

```
 Containers                              ⌕ filter (/)     all ▾  running  stopped  unhealthy

    name              image                  state    health     cpu       mem            up
 ●  n8n               n8nio/n8n:latest       running  healthy    0.4% ▁▂▁  429 MiB /2 GiB  2 w
 ●  core              core:local             running  healthy   14.9% ▂▅▃  170 MiB         2 d
 ●  clamav            clamav/clamav:1.5      running  healthy    1.0% ▁▁▁  951 MiB         5 d
 ○  worker-2          backend:local          running             0.9% ▁▂▁  120 MiB         5 d
 ●  postgres          postgres:18            running  healthy    2.4% ▂▂▂  127 MiB         5 d
 ●  api               backend:local          running  healthy    3.2% ▂▃▂  316 MiB         5 d
 ✕  vpsagent-test     alpine                 exited            code 3                       3 h
```

**Row anatomy, 32px.** Status glyph, name, image in mono, state, health, cpu with a 10-column
mini sparkline, memory, uptime. The glyph encodes the pair of state and health:

| glyph | color | meaning |
|---|---|---|
| ● filled | `ok` | running and healthy |
| ○ ring | `text-2` | running, no healthcheck defined |
| ◐ half | `warn` | running, healthcheck starting |
| ● filled | `crit` | running and unhealthy |
| ✕ | `crit` | exited non-zero, or dead |
| ○ ring | `text-3` | exited zero, paused, created |
| ↻ | `warn` | restarting |

Color is never the only carrier. The glyph shape changes with the state, and the state and
health columns say it in words.

**Names.** Coolify appends a hash and a timestamp: `core-krvfkyt042xgfnky6r5gyh32-193007933683`.
The row shows `core`. The rule: strip a trailing `-[a-z0-9]{24}-\d{12}` and, failing that, a
trailing `-[a-z0-9]{24}`. Bare hashes like `rolw5vj4pq2v65f3te66kxkj` stay as they are, shown
in mono. The full name is always in the inspector and in the row's tooltip. Two containers that
strip to the same display name keep their suffix.

**Memory.** Shows `used / limit` only when `limit < host total`. Otherwise just `used`. The
ratio bar is omitted for unlimited containers rather than drawn at 3%, because a 3% bar for
every container is a lie about headroom.

**Sorting.** Click a column header. The default is cpu descending, which re-sorts every 5s and is
the reason Pause exists. Sort by name for a stable view. The sort choice persists in local
storage. Sort indicator is a small `text-2` caret in the header, no icons.

**Filter.** `/` focuses the filter field. It matches name and image. The segmented control
beside it filters on state; the counts in each segment update live. The filter is a URL query
param so a filtered view can be linked.

**Selection.** `j` / `k` move, `Enter` opens the inspector, click does both. The selected row is
`surface-2` with a 2px `accent` bar at its left edge, the same treatment as active nav. Hover is
a lighter `surface-2` at 60%. Hover reveals a copy-id action at the row's right edge; nothing
else is hidden behind hover.

### 5.3 Processes

Same table grammar. Columns: pid, name, user, cpu, memory, threads, command. Command is mono,
single line, truncated with an ellipsis at the cell edge, full text in the inspector.

Sorted by memory by default, not cpu. Memory is stable, cpu jitters, and the process table exists
mostly for "what is eating RAM". The header explains this in one line of `text-2` under the
title: "Top 40 by CPU from the agent, shown by memory. Sort by cpu to see the live view."

Users that are bare UIDs (`9999`, `10001`) render in mono. The eye learns that mono in that
column means "inside a container".

A process that leaves the top 40 between frames vanishes from the list. Rows do not animate out.
The selected row, if it vanishes, keeps the inspector open with a small "no longer in the top 40"
line under the title, and the inspector's live values stop updating. Selection is by pid.

### 5.4 Activity

A single chronological feed of events and alerts, newest at the top, grouped by day with a sticky
day header.

```
 Activity                                                   events  alerts  both

 Today
 03:12:41  ●  container_crash   n8n exited with code 137                          crit
 03:12:40     die               n8n                       exitCode 137
 03:12:44     start             n8n
 03:12:58     health            n8n                       starting
 03:13:22     health            n8n                       healthy
 03:13:30  ○  container_down    resolved: n8n is down                             crit

 Yesterday
 22:04:10  ●  disk_high         disk / at 91%                                    crit
 21:40:00     start             test-crash
```

Alerts get the status glyph, events do not. A `die` with `exitCode` 0 is plain text. Clicking a
row with a container name selects that container and opens the inspector.

The feed's history comes from your backend, not from the socket, because the socket has no
replay and drops frames under load. The socket only prepends new rows as they arrive, with a
single 200ms fade-in on the new row. That is the only entrance animation in the product.

### 5.5 Alerts

Reachable from the sidebar alerts row. Two lists: active, then history.

Active is keyed by `key`. One row per key, updated in place. A reminder (`still:`) does not
create a row, it updates the "for" duration. A resolve moves the row to history with a 30s
lingering state in `ok` so the eye sees it clear, then it drops into the history list on the
next render after that.

History is paginated from the backend, filterable by rule and severity.

## 6. Inspector

380px, `surface`, 1px `border` on its left. Header with the display name in 15px, the full name
beneath in mono `text-2`, and a close control. Body is a definition list, label left in `text-2`,
value right, 28px rows.

**Container.** id (copyable), image, state and health with glyph, status string from docker
verbatim, memory with the same limit rule, a 240px cpu sparkline, a 240px memory sparkline,
then a "Recent activity" section with the last ten events and alerts for this container, pulled
from the Activity feed. No actions. The agent is read-only and the inspector is honest about it.

**Process.** pid, user, threads, rss, cpu sparkline, and the command line in a mono block that
wraps, with a copy control. The parent container, if the pid can be attributed to one, is a
future field; the agent does not provide it today, so the inspector does not pretend.

**Alert.** rule, key, severity, first fired, last seen, the full message history for that key
(fire, reminders, resolve) as a short timeline, and a link to the container when the key names
one.

## 7. Keyboard and command palette

All shortcuts are single keys with no modifier unless they must be global. They are shown in the
palette beside each command, and in a "keyboard shortcuts" sheet on `?`.

| key | action |
|---|---|
| `1` `2` `3` `4` | Overview, Containers, Processes, Activity |
| `j` / `k` | next / previous row |
| `Enter` | open inspector for the selected row |
| `Esc` | close inspector, then clear filter, then clear selection |
| `/` | focus filter |
| `Space` | pause / resume painting |
| `[` / `]` | collapse / expand sidebar |
| `c` | copy selected id or pid |
| `?` | shortcuts sheet |
| `⌘K` / `Ctrl+K` | command palette |
| `⌘⇧L` | toggle light / dark |

**Palette.** One input, results grouped: containers, processes, alerts, views, commands. Typing
`n8n` shows the container first. `Enter` on a container selects it in the Containers view and
opens the inspector. Commands include: pause, theme, density, filter to unhealthy, filter to
stopped, copy snapshot as JSON, reconnect, open API docs. Results are fuzzy matched on display
name, full name and image. The palette is the only place with a `⌘` glyph in the UI.

The highlighted result is `accent` at 15% opacity as a row background with `text` at full weight.
`↑` `↓` move, `Enter` runs, `Esc` closes.

## 8. Connection and data states

The live dot in the header is the single source of truth. Its states, from `API.md` section 4:

| dot | word | condition |
|---|---|---|
| ● `ok` | live | frame received within 2× the interval |
| ◐ `warn` | stale | no frame for 2× to 5× the interval, socket still open |
| ○ ring `text-2` | paused | user paused |
| ○ ring `warn`, no fill | reconnecting | socket closed, backoff in progress. Word includes the countdown: "reconnecting in 4s" |
| ● `crit` | disconnected | terminal failure, 401 or 403, or backoff cap reached with the user asked to retry |

Stale and reconnecting keep the last frame on screen, with every number switched to `text-3`
so it reads as history rather than as now. Nothing is greyed with an overlay; the values simply
lose their ink. When a frame arrives the ink returns, with no transition.

**First load.** `GET /snapshot` paints the page in one shot before the socket opens. The gap
between navigation and first paint is a blank `canvas` with the sidebar, no skeleton screens.
If `/snapshot` returns 503, the page reads "Agent is starting" in the main view with a retry in
3s, automatically.

**401 or 403.** The main view is replaced by one sentence in `text` and one in `text-2`:
"The dashboard could not authenticate with the agent." then "Sign in again, or check the token
configured on the server." with a "Retry" control. No retry loop.

**Empty containers.** When `containers` is an empty array the Containers view reads "No
containers reported. The agent may not have access to the Docker socket." in the space where
rows would be. The Overview containers block shows the same sentence in one line.

**Dropped frames.** Detected as a `ts` gap greater than 1.5× the interval while the socket is
open. The sparkline leaves an empty column for each missing frame rather than stretching the
neighbors. A gap is data.

## 9. Alerts, live

A new firing alert while the page is open does three things and no more:

1. The sidebar alerts count increments and its dot takes the severity color.
2. A toast appears bottom-right, 360px, `surface` with a 1px border in the severity color, the
   rule in 500 weight, the message beneath, and the container name as a link if there is one.
   It stays 8s, or until dismissed with `Esc` or click. Toasts stack to three; a fourth collapses
   them into "N new alerts, view all".
3. If the alert's subject is visible in the current view, that row's glyph updates on the next
   frame. Nothing scrolls into view on its own.

A resolve produces no toast. The sidebar count decrements and the row does its 30s `ok` linger.
Push notifications are the backend's job and are out of scope here; the dashboard never asks for
browser notification permission.

No sound. Ever.

## 10. Motion

Motion is spent on four things. Anything else is cut.

| what | how |
|---|---|
| live data | dots advance one column per frame, bars and numbers change instantly with no tween. Tweening a value that updates every 2s makes it look wrong. |
| inspector | slides in from the right, 180ms, `cubic-bezier(0.2, 0, 0, 1)`. Slides out in 140ms. |
| activity row | new row fades in over 200ms. |
| toast | fades in and rises 8px over 160ms, fades out over 120ms. |

Hover changes are instant. Selection changes are instant. Sorting is instant; rows do not fly
to their new positions. Page transitions between views are instant.

`prefers-reduced-motion` removes the inspector slide (it appears), the row fade (it appears) and
the toast rise (it fades only). Dot graphs are unaffected by reduced motion because they do not
animate, they repaint.

## 11. Responsive

Three layouts, by width.

**≥ 1280.** As drawn. Sidebar, main, inspector beside.

**768 to 1279.** Sidebar collapses to 48px icons. Inspector overlays the main view from the
right with a `canvas` scrim at 50%. Tables drop the image column and the threads column.

**< 768, phone.** The sidebar becomes a bottom tab bar, 56px, four tabs plus a fifth for alerts
with a count badge. Header shrinks to the live dot and hostname. Overview stacks the four numbers
two by two and puts cores, network and swap in a horizontally scrollable strip. Tables become
lists: each row is two lines, name and glyph on the first, the two most important numbers on the
second, with the sparkline at the right edge. The inspector is a full-screen sheet with a back
control. Tap a row to open it. The command palette opens from a search icon in the header, and
the keyboard shortcuts are irrelevant.

Pause on phone is a long-press on the live dot. It is explained once in a dismissable hint the
first time the Containers list is opened.

The phone layout is the one that gets used at 2am. It is not a downgrade of the desktop layout,
it is the version that answers job number one fastest.

## 12. Writing

Sentence case. Plain verbs. The vocabulary is the agent's vocabulary: container, process, alert,
event, firing, resolved. The interface never says "instance", "workload", "incident" or
"notification" when it means one of those.

Labels name the thing: "cpu", "memory", "disk /", "load". Not "CPU usage", not "Memory
utilization". The unit is in the value, not in the label.

Times: relative under 24h ("12 min", "3 h"), absolute after, in the server's timezone, with the
timezone abbreviation shown once in the header and nowhere else. Uptime as "45d 17:45".

Bytes in binary units with one decimal: "5.7 GiB", "429 MiB", "61 MiB". Rates in decimal
bytes per second: "7.2 KB/s", "1.4 MB/s". This matches `df` and `docker stats` for sizes and
matches every network tool for rates. The mismatch is real and the tools disagree, so the
dashboard follows the tools.

Errors say what happened and what to do, in that order, in two sentences at most. They do not
apologize. Empty states say what would be here and why it is not.

The only place with brand voice is the wordmark. Everything else is an instrument.

## 13. What this spec deliberately avoids

For the developer, so the reasoning survives the handover.

- No cards. Panels are `surface` on `canvas` with a border. The card kit, with one radius and one
  soft shadow on everything, is the look this spec is replacing.
- No uppercase labels, no eyebrow labels above numbers, no `→` on links.
- No gradients, no glow, no blur. A monitoring tool is an instrument, not a landing page.
- No pure black, no tinted base and no coloured accent. The base is a neutral near-black and
  the accent is white, which cannot be confused with a status because it is not a hue at all.
- No chart library. The dot grammar on canvas is smaller, faster and consistent. A charting
  library would bring its own visual language and break the one-system feel.
- No modals. Details go in the inspector, commands go in the palette, confirmations are not
  needed because nothing is destructive.
- No entrance animations on sections, no hover transitions on rows, no skeleton screens.
- No auto-scrolling to new content. The user's viewport is theirs.
- No emoji, no illustrations, no mascot. Empty states are a sentence.

## 14. Implementation notes

**Stack: htmx, plus about 200 lines of vanilla JS.** The existing dashboard stays htmx and gets
redesigned in place. Sections 2 through 13 are stack-neutral and were the actual complaint;
nothing above this line requires a client-side framework.

Round-trip latency to the server is roughly 183ms average, 260ms worst case, measured from Addis
to the Contabo box in Germany. That is a beat on a sort click, not a stall. It is fast enough
for every interaction below that goes to the server, and the two places where it is not fast
enough are called out and handled locally.

Not a full engineering spec, just the constraints that fall out of the design.

### What the server owns

- **Row rendering.** The server holds the previous snapshot, diffs it against the new one, and
  pushes only changed rows as `hx-swap-oob` fragments over the socket. A frame where 3 of 32
  containers moved sends 3 rows, not 32. This is the main reason htmx suits this product: the
  "do not repaint the process table on a cpu tick" requirement is solved by not sending the
  table, rather than by sending it and then working to avoid the render.
- **Sort and filter.** `hx-get` on column headers, `hx-trigger="keyup changed delay:200ms"` on
  the filter field, both swapping the table body. With the debounce, filtering settles about
  400ms after the last keystroke. Acceptable for a 32-row list.
- **Selection and inspector.** `hx-get` into the inspector target, with `hx-push-url` so the URL
  carries selection state.
- **Activity and toasts.** OOB prepend into the feed list and the toast container.

### What the client owns

- **Dot graphs (section 3).** The one part that cannot round-trip. Server-rendered SVG would be
  roughly 480 elements per sparkline, swapped every 2 seconds. This is a standalone JS module,
  around 150 lines: it opens its own listener on the same socket, keeps one ring buffer per
  graph sized to the graph's column count plus a margin, and repaints canvas on
  `requestAnimationFrame`. It does not use htmx and htmx does not need to know it exists.
- **Command palette (section 7).** Fuzzy search at 200ms debounce plus 183ms round trip is about
  400ms per keystroke, and a palette lives on instant feedback. Load the container and process
  names into a JS array on page load and match locally. Around 40 lines. The list is 72 items.
- **Pause (section 5.1).** Listen for `htmx:wsBeforeMessage` and call `preventDefault()`. The
  event is cancelable and cancelling discards the message before any processing, which is
  exactly the pause semantics wanted: socket stays open, DOM stops changing. The graph module
  checks the same flag.
- **Keyboard nav (section 7).** htmx trigger filters handle this without JS:
  `hx-trigger="keyup[key==='j'] from:body"`. Only the `Esc` cascade needs a few lines, since it
  is three behaviors on one key.

### Reconnect

htmx 4's WebSocket extension has reconnect built in via `ws.reconnect`, so the backoff logic
described in `API.md` section 4 is not written by hand. Verify against the version in use, and
confirm the terminal-vs-retryable distinction in that section still holds: a 401 must not
retry-loop. If the extension retries unconditionally, that needs a listener on the close event.

### Everything else

- **Fonts.** Plex Sans 400 and 500, Plex Mono 400, as `woff2` from the dashboard origin, with
  `font-display: swap`. Subset to Latin.
- **Theme.** CSS custom properties for every token in section 2, switched by a `data-theme`
  attribute on `<html>`. The canvas graphs read the variables via `getComputedStyle` on theme
  change.
- **Density toggle.** Two values, default and compact. Compact drops row height to 28px and body
  to 12.5px. It is a single custom property change.
- **URL is state.** View, filter, sort, selected id and inspector open state all live in the query
  string, so any screen is a link and refresh restores it. `hx-push-url` covers most of it.
- **Testing the look.** Build the four views against a saved `/snapshot` fixture first. Then
  connect the socket. Then trigger `docker run --rm alpine sh -c 'exit 3'` and watch a crash
  land in Activity, the toast, and the sidebar count, in that order.
