# Design notes and open points

Decisions taken while this dashboard was built. The API doc (`../apidoc.md`) is the
source of truth for everything the agent sends.

## Decisions

**The token stays on the server.** The doc, section 2, says a browser must not hold the
agent token. This server keeps one upstream websocket for all viewers and sends the token
in the `Authorization` header, not in `?token=`. A header does not appear in proxy access
logs, browser history, or `Referer`.

**Polling with htmx, not a browser websocket.** Each panel asks for its own HTML fragment
on its own cadence: metrics 2 s, containers 5 s, processes and feeds 3 s. This matches the
doc advice to split state by section, because container data only changes every 5 s and
process rows do not need 2 s updates. Polling also survives any proxy, needs no reconnect
logic in the browser, and needs no client state. Polling stops while the browser tab is
hidden.

**Server side rendering.** The tables and the charts are HTML and inline SVG built in Go.
There is no client chart library and no client store, so a 40 row process table plus 32
containers costs the browser one `innerHTML` swap.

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
