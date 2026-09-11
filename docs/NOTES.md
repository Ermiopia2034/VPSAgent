# Design notes and open points

Decisions taken while this dashboard was built. The API doc (`../apidoc.md`) is the
source of truth for everything the agent sends.

## Decisions

**The token stays on the server.** The doc, section 2, says a browser must not hold the
agent token. This server keeps one upstream websocket for all viewers and sends the token
in the `Authorization` header, not in `?token=`. A header does not appear in proxy access
logs, browser history, or `Referer`.

**The URL is the state** (design.md section 14). Each view is a real path, and the server
renders the whole page from the URL. A sidebar link gets that page, htmx keeps only `main`
and the nav from it (`hx-select`, `hx-select-oob`) and pushes the URL. A reload or a shared
link shows the same screen. The nav links keep their ids, so htmx keeps the focus on them.

**One token file.** `static/tokens.css` names every colour, font and font size, for both
themes. `TestTokensOnly` fails when another stylesheet names one. Theme, density and the
collapsed sidebar are `data-*` attributes on `<html>`. A script in `<head>` sets them from
`localStorage` before first paint. A theme that matches the system is not saved, so the
page follows the system again. The favicon has its own colour, because a favicon cannot
read CSS variables.

**The palette is achromatic.** design.md section 2 named a slate base with a blue lean and a
periwinkle accent. The base now carries no hue and the accent is white in the dark theme and
near black in the light one, so `ok`, `warn` and `crit` are the only hues on the screen. The
doc holds the new tables. The tokens were measured again in both themes: `text` 16.5:1 dark and
16.7:1 light, `text-2` 7.5:1 and 6.2:1, `text-3` 3.9:1 and 3.2:1 (its role in section 2, see
M7), a `border` 1.30:1 and 1.27:1 against its surface (flag 50), and the accent button 19:1 and
17:1. The favicon cannot read a variable, so it is a mid grey that holds up on a light and on a
dark browser tab.

**Fonts.** The Fontsource Latin subsets of IBM Plex Sans 400 and 500 and Plex Mono 400,
served from `/static/fonts` with the OFL licence. Their digits are already equal width, so
numbers do not move when they change.

**Graphs are drawn in the browser** (M2). `static/graphs.js` draws the four graphs of
design.md section 3 on canvas: `sparkline`, `mirror`, `meter` and `bar`. Each reads a `Ring`
(the last values of one series) and the colours of tokens.css. `mount(canvas, graph)` draws
a graph, and `paint(canvas)` draws it again on the next animation frame. A change of size or
theme draws it again at once. CSS sets the width and height of each canvas, and the dot grid
follows: 30px is 8 rows, 38px is 10, and each 4px of width is one more frame of history.

**One ring per series, not per graph.** design.md section 14 gives each graph its own ring.
But the cpu of one container shows in its row and in the inspector at two widths, so one ring
feeds both, and each graph draws the newest values that fit.

**Scale and threshold.** A sparkline scales to `max`, or to the highest value in view if that
is higher. A percentage uses `max: 100`, a rate scales to its peak. The colour of a value dot
comes from the value in its own column, so a spike stays crit until it scrolls off.

**One canvas per core.** A meter is one column (design.md section 3). Six cores are six
canvases, and CSS puts them 14px apart. A meter lights `round(pct / 10)` rows, so a core at
95 % or more lights row 10, in crit.

**The mirrored sparkline draws no centre line.** Row 0 of receive and row 0 of transmit are
the two middle rows. A zero rate is a band of dots at the centre, and a gap is empty.

**The dev page.** `/dev/graphs` shows each graph against synthetic data at the 2 s cadence:
a ramp, a sawtooth, a spike, a flatline, gaps, and 40 sparklines. It shows the frame rate and
the slowest frame, for the exit check of M2. It is not in the nav.

**Graph history is in memory only.** The store keeps the last 150 graph frames, 5 minutes at
2 s, which is more than the widest graph shows. A restart clears it. A longer history needs a
time series database; that is a new component, so it is not here. Events and alerts go to a
file, see M5.

**Alerts merge on `key`.** Each key has one row, its newest message, updated in place. A row
leaves one hour after its newest message, because the Overview shows alerts resolved in the
last hour. See M5 for one-shot rules and for a firing row that goes silent.

**Two CPU scales are kept apart.** `cpu.total` is 0..100 for the machine. A process or a
container can show more than 100 %, because 100 % is one saturated core. The column
headers carry that note as a tooltip.

**Memory pressure follows `available`.** The colour of the memory card comes from
`available / total`, not from `used_pct`, because Linux cache counts as used but is
reclaimable.

**Container memory limit.** A row shows `used / limit` only when `mem_limit <
host.mem.total`. An unlimited container reports the host RAM as its limit.

**Container names.** A Coolify name such as `core-krvfkyt042xgfnky6r5gyh32-193007933683`
shows as `core` (design.md section 5.2). A bare 24 character hash stays, in mono. Two names
that strip to the same name both show in full. The full name is in the `title` attribute.
design.md does not cover a Coolify application container, `<id>-<12 digits>`, such as the
dashboard itself. It shows as the id, in mono, the same as a bare hash.

**One table grammar** (M1). `table.go` turns containers and processes into the same rows
of cells. `templates/table.html` renders both, and CSS styles a column by its key
(`c-name`, `c-cpu`). A new column is a new cell, not a new template.

**The filter form is outside the swapped table.** A late response must not replace text that
is still being typed. The form replaces the URL (`hx-replace-url`), so typing does not fill
the history. The sort buttons submit the same form, so the URL carries filter, state and
sort together.

**The sort is saved in a cookie, not in `localStorage`.** design.md section 5.2 asks for
local storage, but the server sorts the table and cannot read local storage. A URL with
`sort` sets the cookie. A URL without `sort` uses it. The effect is the same, and the first
paint already has the correct order.

**State counts ignore the filter text.** "stopped" is every state that is not `running`, so
the counts add up to "all".

**j and k move the selection in the browser.** design.md section 14 suggests htmx triggers,
but a round trip for each key press lags. The inspector puts the selection in the URL, see M4.

**The up column and the exit code come from `status`.** apidoc.md section 3.1 says do not
parse `status`, but the agent sends no other source for them. A format that does not match
leaves the cell empty.

**The fixture is synthetic.** `testdata/snapshot.json` follows apidoc.md section 3.1 and uses
the container names in design.md. It has one container for each status glyph, a bare hash,
an application container and a name collision. A real capture has every command line of the server, so do not commit
one. Run `FIXTURE=<file> go run .` to see a capture locally.

**Nothing is hardcoded to 2 s.** live.js measures the frame interval as the median of the
last 9 `ts` differences. "Stale" is no frame for 2 intervals, and a `ts` gap over 1.5
intervals is an empty column for each missing frame (design.md section 8). The doc says the
agent cadence is a server setting.

**Clock offset.** "12 m ago" uses the difference between the agent clock and this clock,
measured once per snapshot, so a clock difference between the two hosts does not show as a
wrong age.

## Live data (M3)

**One socket for each page.** `ws-connect` is on `body`, so a navigation or a history restore
keeps it. The browser sends `"<seq> <url>"` when main or the table changes, where the URL is
the `data-view` of what it shows. The server renders from that URL, not from the sort cookie,
because the socket cannot see a cookie that was set after it opened. The server does not know
what a new page holds, so after each such message it sends every region of the view again.

**The server keeps what each browser shows** (`shown` in live.go) and sends only the regions
that changed. The live regions are the elements with an id in the templates: the sidebar
alerts row, the host, the four overview numbers, the network rates, swap, the container
counts, the overview alerts, the segment counts, and each table row (`<table>-<container id
or pid>`). A canvas stays outside the swapped element where it can. A row swap gives a new
canvas, and live.js mounts it again on `htmx:load`.

**Rows move without a new table body.** design.md does not say what a row-level swap does
when the sort order changes, and a live cpu sort changes it often. The rows go in their own
message (see flag 28), and each row fragment is a tbody wrapper: `delete:#<row id>` for a
changed or gone row, then `beforeend:#rows-<table>` with the new row. A
`<template id="rows-<table>-order" data-order="...">` follows, and live.js moves the rows that
are out of place. Only a table that was or becomes empty swaps its whole body. A busy process
row still changes in most frames, because its cpu value changes.

**Fragments carry their view.** Each HTML message starts with `<!--seq-->`. live.js drops a
message for an older seq, so a frame that was in flight during a sort, a filter or a
navigation cannot undo the swap.

**Graph frames are JSON on the same socket.** Each snapshot is one frame of named series
(`cpu`, `load`, `rx`, `tx`, `mem`, `disk`, `swap`, `core<i>`, `c-<container id>`); a canvas
names its series in `data-series`. The server sends the 150 frames it keeps when a socket
opens, so the graphs are full at once, and live.js skips frames it has. The same messages
carry the agent connection. The socket uses permessage-deflate, because frames repeat their
keys.

**Pause** is the live dot, a button, and `Space`. It drops HTML messages and stops painting;
the rings still fill. Resume paints and asks for the view again, so the server sends every
region.

**The five states of the dot** (design.md section 8) cover two sockets: browser to dashboard,
and dashboard to agent. Either one down reads "reconnecting in Ns", with the countdown of the
one that is down. "Disconnected" is a 401 or 403 from the agent. Stale and reconnecting set
`data-ink="off"` on `<html>`, and the values in main and the header go to `text-3`.

**No page reads "Agent is starting" from a 503 alone.** The agent sends its cached snapshot as
soon as a socket opens, so an open agent socket without a snapshot means the agent just
started. With no agent socket and no snapshot, main says "Connecting to the agent." and the
error. Both poll main every 3 s.

**The two retry rules.** The upstream client retries network errors with backoff, and stops
at 401 or 403. Retry on the page (`POST /reconnect`) dials once more. The browser socket uses
the htmx extension reconnect, with the backoff of apidoc.md section 4.

**Fixture mode shows "stale".** With `FIXTURE`, no frame follows the first, so the dot says
stale after 2 intervals, which is true. Check live behaviour against the agent.

## Selection, inspector and palette (M4)

**The inspector is the `sel` query value**, `<kind>:<key>`: `container:<id>`, `process:<pid>`
or `alert:<key>`. The server renders it with the page, so a reload or a link opens it. An open
adds a history entry, so Back closes it. j and k with the inspector open, and Esc, replace the
entry. A selectable element has `data-sel` with the same value.

**How the inspector loads.** app.js requests the page URL with the new `sel` and keeps only
`#inspector`. `hx-sync="this:replace"` on it aborts an older request, so a fast j and k loads
only the last row. The inspector has `data-view`, so the socket learns the new `sel` as it
learns a new view, and sends the live parts `insp-note`, `insp-facts` and `insp-list`. The
header and the canvases are not live.

**The filter form carries `sel`.** The inspector holds `<input type="hidden" name="sel"
form="query">`, so a filter or a sort keeps the inspector in the URL and in the socket view.
A close removes the input at once.

**A selected item that leaves the store.** When the process, the container or the alert is
gone, the server stops sending `insp-facts` and `insp-list`, so they keep their last values,
and `insp-note` says so, for example "No longer in the top 40." (design.md section 5.3). The
sparkline shows empty columns from then on, because a gap is data.

**Keyboard.** The shortcuts are in app.js. Handlers are on `document` and look up elements
when they run, because a history restore replaces the body. 1 to 4 click the nav links. Esc
closes the inspector, then clears the filter, then clears the selection; in the filter field it
also leaves the field. While a dialog is open, only Ctrl K and Ctrl Shift L work.

**Palette.** `GET /palette` lists the containers, processes and alerts as JSON. app.js loads it
with the page and at each open, and matches locally. Views and commands are in app.js. A result
has the data attributes of a control on the page (`data-go`, `data-inspect`, `data-action`),
and Enter clicks it.

**Copy.** A table row has a copy control at its right edge, shown on hover and not in the tab
order. `c` copies the id or pid of the selection, and the copy control of the row or of the
inspector shows a check for a moment.

**Focus after a live swap.** A live swap replaces the element that has the focus. live.js gives
the focus to the new element with the same id, so a keyboard user does not lose the copy control
of the inspector at each frame.

## Alerts and activity (M5)

**The history file** (redesign-plan.md track B). `DATA_DIR/history.jsonl` has one event or
alert as JSON on each line, in the order they came. The server reads it at start and appends
each new entry. It keeps 20000 entries; at 20001 it writes the newest three quarters to a new
file. A JSON Lines file needs no database and no dependency. Without a writable directory the
server logs the error, and the history stays in memory.

**Repeats.** A reminder (`still:`) and a fire of a key that fires already are repeats. The
second kind comes when the agent restarts while a condition is true (apidoc.md section 8). A
repeat updates the row of its key, and only the alert timeline of the inspector shows it: not
Activity, the alert history, recent activity or a toast. A message with the key and the ts of
one of the newest 500 entries is the copy from the other path, and is dropped.

**One-shot rules are active for one hour.** `container_crash`, `container_oom` and
`restart_loop` never resolve. design.md section 9 and the exit check of M5 increment the
sidebar count for a crash, and the risk note of M5 forbids a crash row that stays active
forever. So a one-shot row is active until one hour after its newest fire. A crash loop is one
row, updated in place. The row shows the age of the newest fire, not "firing".

**A firing row that goes silent leaves after one hour.** The agent sends a reminder each 30
minutes (`ALERT_REPEAT`) while a state alert fires. No message for one hour means a lost
resolve, for example a restart of the agent after the condition cleared. If ops set
`ALERT_REPEAT` over one hour, a firing row leaves between two reminders.

**Pages of 100 entries, not days.** The plan asks for a feed paginated by day, but a restart
loop can make thousands of events in a day. A page is the newest 100 entries older than
`before` (a ts), and the entries at the ts of its last one. Day headers stay. The first page is
live, and it is a window on the newest 100, so its Older link is live too. An older page does
not change.

**A day header is a row** of the feed table, so the row diff of M3 sends and places it like any
row. It sticks at the top of main.

**What a row opens.** In Activity, a row whose container is in the snapshot opens the
container (design.md section 5.4), and another alert row opens the alert. In the alert history
a row opens the alert. A removed container, such as `test-crash`, has no inspector.

**Event colour.** A `die` with exit code 0 is plain text (design.md section 5.4). Another exit
code is crit, 143 is warn (flag 7), and `oom` and `unhealthy` are crit. The colour is on the
kind and the detail. A container name that is a bare hash is mono, as in the table (design.md
section 5.2).

**Rows can share a selection.** The events of one container in Activity have the same
`data-sel`. app.js keeps the marked row while it has the selection, and j and k move by row.

**Toasts** come from the socket, for the first fire of an alert. Each socket keeps the newest
entry it saw. Esc dismisses the toasts before the rest of the Esc cascade. The toast "N new
alerts" has a crit border when one of its toasts was crit.

**Activity and Alerts need no snapshot.** They show the history while the agent is down,
because reading back is their job.

**The Active list** shows the firing rows, then a resolved row for 30 s with an `ok` dot
(design.md section 5.5). A reminder shows the message of its fire, without `still: `.

## Responsive (M6)

**Three layouts, two media queries** (design.md section 11). From 1280px the page is as drawn.
Under 1280px the sidebar is icons only, whatever `[` and `]` said, and the inspector floats over
main. Under 768px the sidebar is the bottom tab bar. The sidebar width is a variable, `--side`,
so a media query sets it without fighting the `data-sidebar` attribute of the collapse keys.

**The scrim is a pseudo-element of the shell.** `.app:has(#inspector:not([hidden]))::after`
covers the viewport under the inspector, so it needs no element and no class to toggle. A click
on it reaches `.app`, and app.js closes the inspector. The phone sheet is full screen, so it
draws no scrim, and its close control shows a back arrow in place of the cross.

**A table row on phone is a grid, not a table row.** The table, its body, its rows and its cells
become blocks, and each row is a two line grid: the glyph and the name, then the two numbers with
the sparkline at the right edge. A cell finds its place by its `c-key` class, so Containers and
Processes share the rules and the feed overrides six of them. A column that does not fit is
`display: none`: image and threads under 1280px, then state, health, up, user and command.

**The header holds the sidebar foot on phone.** Search, theme and sign out are icon buttons in
the header, because the tab bar has the five tabs of design.md section 11 and no room. The clock
and the uptime leave, as that section asks.

**The long press.** Phone has no Space key, so a long press on the live dot pauses. A tap does
not, on a coarse pointer, or a thumb on the header while reading would stop the page. The hint
says it once on the Containers list, and `localStorage` remembers the dismissal.

**A cancelled pointer must not cancel the long press.** A browser sends `pointercancel` when it
takes the gesture for its own long press, at about the time the press is due. The phone check of
M6 showed the effect: the first press paused and the second did nothing, because the cancel
cleared its timer. Only `pointerup` stops the press now, the press is 400 ms, and the dot selects
no text and opens no context menu. The header does not scroll, so a cancel on the dot has no
other cause. The palette keeps "Pause or resume" as the path that needs no gesture.

**Dots are snapped to device pixels.** A phone often has a fractional device pixel ratio, 2.625
on many, and a 2px dot on a 4px pitch then falls between device pixels and blurs. graphs.js
rounds each dot edge to a whole device pixel, so the grid is crisp at any ratio. The pitch can
differ by one device pixel between two columns, which is invisible at that size.

## Polish (M7)

**The inspector slides.** design.md section 10 gives it 180 ms in and 140 ms out, and flag 40
left it for here. Only an open from closed slides: app.js sets a flag before the request and
adds `.in` to the panel that the swap brings, so a first paint, a live swap and a move with j or
k do not replay it. A close slides out first and holds its request for those 140 ms, because the
response replaces the panel and would cut the slide on a fast server. `.app` clips, so the panel
outside the grid adds no scrollbar. `prefers-reduced-motion` removes both, and the panel appears.

**Motion is only the four of section 10.** `TestMotionBudget` reads app.css and fails on an
`animation` or a `transition` outside the inspector, a new feed row and a toast. A stray hover
transition is the tell that M7 is there to remove, and a test finds it sooner than an eye does.

**Contrast, measured in both themes.** `text-3` is 3.2:1 on the light canvas and 3.9:1 on the
dark one, under the 4.5:1 of small text. design.md section 2 gives it to "disabled,
placeholders, de-emphasized", and the same table gives labels to `text-2`. So the key hints, the
filter icon, the segment counts, the core numbers, the palette group names and the copy control
took `text-2`, and `text-3` kept what the doc names for it: the placeholders, "no swap", the
stopped glyph and the lost ink of section 8. The palette itself did not change.

**Focus is visible on every control.** The filter box showed focus with `border-strong` alone,
which is 1.7:1 against its ground, so it takes the accent ring of every other control beside it.
The sign in field had `outline: none` and now uses the ring.

## Cleanup (M8)

**The dev pages stay.** redesign-plan.md M8 gives the choice of deleting them or keeping them
behind a route. `/dev/graphs` and `FIXTURE` are kept, because a graph is judged against a ramp,
a sawtooth, a spike, a flatline and gaps, not against a quiet server, and the next change to
graphs.js would write that page again from nothing. Both need a session, the page is not in the
nav, and it costs 26 lines of template, 85 lines of script and 7 lines of app.css.
`TestDevGraphs` also checks that graphs-dev.js imports only what graphs.js exports: no eye looks
at that page between redesigns, so a renamed export would break it in silence.

**The rollback target is `725c4ca`**, the last commit before the redesign, for a live data fault
that shows under real load only (the row diff of M3). It reads the same environment variables,
so a deploy of it needs no change, and the `/data` volume is simply unused. The README has the
steps.

**A rollback leaves a gap in the history.** `725c4ca` has no history file. It never opens
`DATA_DIR/history.jsonl`, so every entry written before it stays and a deploy of `main` shows
them again, but the events and alerts of the rollback window are only in memory and go with the
container. The alert webhook posts to the old build as well, so an alert of that window is seen
and then lost. That is the cost of the rollback, and it is why the fix comes back to `main`
quickly.

## Flags raised, and what was done

Items 1 to 8 were done in the dashboard before the redesign. M0 removed its templates, the
`/f/*` fragments and the old stylesheet. The decisions stay. Git has that code at `725c4ca`,
for M1, M3 and M5 to read.

1. **The websocket is not a reliable alert path** (doc section 4). A webhook receiver is
   included: `POST /hooks/{WEBHOOK_TOKEN}/alert`. It is off until `WEBHOOK_TOKEN` is set.
   The alert panel shows a note while it is off. That path decodes the body as an alert
   directly, because a webhook payload does not have to carry the `type` field, and it
   writes one log line for each alert it accepts. The agent variable is `WEBHOOK_URL`.
2. **An empty `DASH_PASSWORD` leaves the dashboard open.** The server writes a warning line
   at start, because the data includes command lines and container names for the whole
   server. Sign in attempts are limited to 10 failures per IP per 5 minutes.
3. **A blocked websocket would show an empty page.** The server falls back to
   `GET /snapshot` at each retry while the socket is down. That data shows, but the header
   says reconnecting, because the socket is still down.
4. **401 and 403 do not heal.** The doc says a wrong token or a rejected origin must not
   loop. The client stops, logs the cause, and the header shows the reason.
5. **Disk "Unused" is not `df` "Avail".** The agent sends `total` and `used` only. The
   filesystem reserve makes the difference. The column tooltip says so.
6. **`containers: []` is ambiguous** (doc section 5). It can mean "no containers" or "the
   Docker socket is unreachable". The panel shows both readings.

7. **Exit code 143 is not a crash.** 143 is 128+15, which is SIGTERM. A container that
   obeys a stop request reports 143, not 0. The Docker event feed shows those as
   "stopped, SIGTERM" in amber. The `container_crash` alert still arrives, because the
   agent rule fires on any non-zero exit and the alert text comes from the agent. If those
   alerts are noise, ops can add the container names to `IGNORE_CONTAINERS`, or the rule
   needs a change in the agent.
8. **Only the agent socket sets the connection state.** The first paint uses
   `GET /snapshot`, which can finish after the socket opens. That call does not touch the
   state, so a late fallback cannot change the header while the socket is healthy.
9. **htmx 2 saves page HTML in `localStorage`** at each navigation. For this dashboard that
   HTML holds command lines and container names, and it stays on the device after sign out.
   `historyCacheSize` is 0, so back and forward get the page from the server.
10. **design.md has no place for sign out.** It is an icon button beside the theme and
    density toggles, shown when `DASH_PASSWORD` is set.
11. **The agent sends no timezone.** The header clock uses `TZ` of this server, default UTC.
    Set `TZ` to the timezone of the host.
12. **`⌘K` is for macOS only.** design.md section 4 shows `⌘K` in the sidebar. Other
    systems see `Ctrl K`.
13. **Doc names.** design.md and redesign-plan.md refer to `API.md` and `DESIGN.md`. The
    files are `apidoc.md` and `design.md`.
14. **Byte format.** design.md section 12 shows "429 MiB" and "5.7 GiB". Sizes below GiB have
    no decimal. Sizes from GiB up have one, and a `.0` is removed ("2 GiB").
15. **A meter row that is not lit.** design.md section 3 does not say how it looks. If it
    shows nothing, an idle core has no column at all. It uses `border`, the track colour of
    the segmented bar.
16. **The agent sends no buffers.** design.md section 3 gives the memory bar used, cached and
    buffers. `mem` has `cached` only, so the memory bar has two segments. The bar stops at
    the end of its track, because `used` plus `cached` can be more than `total`.
17. **A module that another module imports gets no `?v=`.** Static files are cached for a day,
    so after a deploy a browser can run a new `app.js` with an old `graphs.js`. The head has
    an import map that adds the version to `/static/graphs.js`. A new shared module needs a
    line there.
18. **Meter labels.** design.md section 3 puts the meters 14px apart, with C0 to C5 under
    them. A "C0" label in the small size is about 13.5px wide, so the labels touch. A label
    shows the core number only, and the title of the block says what the numbers are.
19. **The htmx version is 2.0.4, not 4.** design.md section 14 names `ws.reconnect` of htmx 4.
    The htmx 2 extension (`static/ws.min.js`, htmx-ext-ws 2.0.4) reconnects only after close
    codes 1006, 1011, 1012 and 1013, and a refused handshake is 1006 in a browser, so a 401 on
    the handshake would loop. `/ws` accepts a socket without a session and closes it with 4001;
    live.js reloads, and the page goes to sign in. live.js also reconnects after a clean close
    (1000, 1001), which a proxy restart can send.
20. **The server `WriteTimeout` (20 s) stays on a hijacked connection.** `/ws` clears the write
    deadline, or each socket would end after 20 s.
21. **design.md section 8 puts "backoff cap reached" under disconnected.** Both sockets retry
    forever, at most 30 s apart, so the dashboard heals alone after a long outage. Only a 401 or
    403 from the agent is disconnected.
22. **The pause toggle is the live dot.** design.md section 5.1 says the header carries it, and
    the drawing puts "paused" at the right of the Overview title. The dot is in the header, and
    it takes the long press on phone in M6.
23. **The stat block detail sits on the number line.** Number, sparkline and a detail line under
    it do not fit in the 88 px of design.md section 2.
24. **Overview container rows are the full row of the Containers view.** design.md section 5.1
    says the row format is the same; its drawing shows fewer columns.
25. **One-shot alerts are active for one hour** since M5, so the Overview alerts block shows
    them with the other active rows. See "One-shot rules are active for one hour".
26. **Rates are "7.2 KB/s"**, as design.md section 12 writes them, with one decimal.
27. **The load sparkline scales to cores × 1.5**, the `load_high` line, and its dots turn crit
    at that line.
28. **A socket message cannot mix rows with other elements.** The htmx extension parses each
    message inside one `<template>`. After any other element, such as `<p id="stat-cpu">`, the
    HTML parser drops every `<tr>` and `<tbody>` tag. The first live check showed it: the
    Overview rows kept old values in a wrong order. So each view sends its elements and its
    table in two messages, and a row travels in a tbody wrapper (see "Rows move").
29. **A selection without the inspector is not in the URL.** design.md section 14 puts the
    selected id and the inspector state in the URL as two values. One value, `sel`, is simpler.
    A highlighted row with the inspector closed does not need a second parameter, and on phone
    (M6) the two are the same.
30. **From the palette, containers and processes go to their view** (design.md section 7 says
    so for containers). An alert opens beside the current view, because the Alerts view has no
    list until M5.
31. **Letters in order match the title only.** design.md section 7 matches the full name and
    the image fuzzily. A full Coolify name holds a 24 character hash, and the letters of almost
    any query are in it in order. So the full name, the image, the command line and the alert
    message match as text. The palette still finds a container by a part of its display name,
    of its full name, or of its image.
32. **The palette list loads at each open, not only with the page** (design.md section 14).
    Containers and processes change while a page stays open for hours. The old list shows at
    once, and the new list replaces it about 200 ms later if it changed.
33. **The palette and the shortcuts sheet are `<dialog>` elements.** design.md section 13
    forbids modals for details. A modal dialog gives the palette the focus trap and the focus
    return that it needs. A click outside closes it.
34. **Reconnect in the palette.** With the browser socket open, it posts `/reconnect`, and the
    server dials the agent now. With the socket closed, it reloads the page: the htmx extension
    already has a reconnect timer, and a second reconnect beside it closes each new socket.
35. **Open API docs** shows `apidoc.md` as plain text at `/docs/api`, after sign in.
36. **The inspector header.** A container shows its display name, and its full name when that
    is different. A process shows its name, because design.md section 6 gives it no full name.
    An alert shows its rule and its key, so its definition list does not show them again.
    Facts with no value, such as the cpu of a stopped container, are not shown.
37. **The memory sparkline** scales to the limit of a limited container, and to its own peak for
    an unlimited one. On a scale of host RAM, most containers are a flat line at the bottom.
38. **Recent activity and the alert timeline read the history file** since M5. The timeline
    shows the newest 20 messages of the key, with the reminders.
39. **Graph frames have two more series:** `m-<container id>` (memory in bytes) and `p-<pid>`
    (process cpu). A frame is about twice as big. The socket compresses the repeated keys.
40. **Motion comes in M7.** The inspector appears without the slide of design.md section 10.
41. **The sidebar row "Search and commands" did not fit.** With its `Ctrl K` hint it needs
    about 200 px, and a 220 px sidebar with 16 px padding gives 187 px, so the hint touched the
    border. The gap in a sidebar row is now 8 px, and this row has 8 px padding at the right.
42. **Coolify needs a persistent storage at `/data`** for the history file. Without it, each
    deploy starts an empty history, which is the loss that track B is there to stop.
43. **Pages are 100 entries, not days**, and **a firing row leaves after one hour of silence**.
    See M5 for both.
44. **A paused page drops toasts**, as it drops the other HTML. design.md section 9 does not
    say. The sidebar count shows the alert after resume.
45. **Motion in M5.** The new Activity row fades in over 200 ms and a toast rises and fades
    (design.md section 10), with `prefers-reduced-motion`. The inspector slide stays in M7
    (flag 40). Only a row that the page did not show before fades. A row that changes, for
    example when its container comes into the snapshot, comes again without a fade.
46. **The subject cell of a feed row had no class.** The phone layout places a cell by its
    `c-key` class, so that cell is `c-subject` now, the name its colgroup already used. The
    column widths moved to `col.c-*`, or a block cell would carry a table width.
47. **Density is not on phone.** design.md section 11 gives the tab bar four tabs and an alerts
    tab, so the sidebar toggles move into the header, and only theme and sign out fit beside
    search. A phone row is already as dense as a thumb allows.
48. **A canvas with no size is not drawn.** The phone sheet can hold canvases while it is hidden.
    The device pixel scale is the backing store width over the css width, so a zero width would
    divide by zero; `redraw` now leaves such a canvas alone instead of resizing it to nothing.

49. **The alerts count badge was a filled severity block.** `canvas` on `warn` is 3.4:1 in the
    light theme, under the bar for 11.5 px text, and design.md section 0 keeps status out of
    coloured blocks. The badge is now the count in `text` on `surface-2` with the severity as a
    1 px border, which is a graphical object at 3.2:1 or more in both themes.
50. **A border is 1.2:1 to 1.4:1 against its ground.** design.md section 2 asks for exactly
    that ("layered by tone instead of by shadow. Borders do the work"). So a border never
    carries focus or state alone: the ring is `accent`, and a selected row also has its 2 px bar.
51. **`warn` as text is 3.4:1 in the light theme.** The Activity feed colours a SIGTERM row with
    it (flag 7). It is the colour of design.md section 2 and the row also carries the exit code
    and, for an alert, the severity word, so the colour is not the only carrier. Repainting a
    token of the doc needs the doc to change first.
52. **The motion of section 10 is now complete.** Flag 40 said the inspector slide waits for
    M7. It is in, and the budget has a test.
53. **A rollback to `725c4ca` loses the history of its window.** redesign-plan.md M8 names that
    commit for a live data fault, and does not say what the history file does. See "Cleanup
    (M8)".
54. **An achromatic accent cannot colour a link.** design.md section 2 gave a link the accent
    colour. With a white accent a link and the text beside it are the same tone, so `.link`,
    the Overview "view all" and "Older" carry an underline 2px below the baseline. The hover
    underline that was there before said nothing to a keyboard or a touch. The doc says so now.

## Open points, in order of value

1. **Long history.** Add a small time series store (SQLite or VictoriaMetrics) and a
   `range` selector wider than 30 minutes. Needed for capacity work, not for live watching.
2. **More than one host.** The agent schema has no server id. A second VPS needs a second
   agent and a second instance of this dashboard, or a `serverId` added here. The config
   would become a list.
3. **Control actions.** Restart a container, stop a process. The agent is read only today,
   so this is server side work first, with an authorization model.
