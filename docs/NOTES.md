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

**Fonts.** The Fontsource Latin subsets of IBM Plex Sans 400 and 500 and Plex Mono 400,
served from `/static/fonts` with the OFL licence. Their digits are already equal width, so
numbers do not move when they change.

**Graphs are drawn in the browser.** The dot graphs of design.md section 3 are canvas. The
old SVG sparklines were removed with the old templates.

**History is in memory only.** 900 snapshots, about 30 minutes. A restart clears it. The
agent has no history either. A longer history needs a time series database; that is a new
component, so it is not here.

**Alerts merge on `key`.** Threshold rules are state rows, and they update in place until
they resolve. One shot rules (`container_crash`, `container_oom`, `restart_loop`) never
resolve, so they go to a feed with a timestamp. A resolved row disappears 30 minutes after
it cleared.

**Two CPU scales are kept apart.** `cpu.total` is 0..100 for the machine. A process or a
container can show more than 100 %, because 100 % is one saturated core. The column
headers carry that note as a tooltip.

**Memory pressure follows `available`.** The colour of the memory card comes from
`available / total`, not from `used_pct`, because Linux cache counts as used but is
reclaimable.

**Container memory bars.** A bar shows only when `mem_limit < host.mem.total`. An
unlimited container reports the host RAM as its limit, and a bar for that is misleading.

**Container names.** A Coolify name such as `core-krvfkyt042xgfnky6r5gyh32-193007933683`
shows as `core`. The full name is in the `title` attribute.

**Nothing is hardcoded to 2 s.** The frame interval is measured from the timestamps of the
last frames, and "stale" is three intervals, minimum 10 seconds. The doc says the agent
cadence is a server setting.

**Clock offset.** "12 m ago" uses the difference between the agent clock and this clock,
measured once per snapshot, so a clock difference between the two hosts does not show as a
wrong age.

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
   `GET /snapshot` while the socket is down, and the header says `Polling` instead of
   `Live`.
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
8. **The connection label follows the data, not the dial.** The first paint uses
   `GET /snapshot`, which can finish after the socket opens. The label is set on each frame
   received, so a late fallback cannot leave the header on `Polling` while the socket is
   healthy.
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

## Open points, in order of value

1. **Long history.** Add a small time series store (SQLite or VictoriaMetrics) and a
   `range` selector wider than 30 minutes. Needed for capacity work, not for live watching.
2. **More than one host.** The agent schema has no server id. A second VPS needs a second
   agent and a second instance of this dashboard, or a `serverId` added here. The config
   would become a list.
3. **Alert history across restarts.** Alerts live in memory. If push notifications must not
   repeat, store them, and deduplicate on `key`.
4. **Control actions.** Restart a container, stop a process. The agent is read only today,
   so this is server side work first, with an authorization model.
