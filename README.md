# vpsdash

A dashboard for [vpsagent](./apidoc.md). One Go binary. Server rendered HTML with
[htmx](https://htmx.org). No build step, no database, no JavaScript framework.

```
browser --(session cookie)--> vpsdash --(bearer token, 1 websocket)--> vpsagent
```

The agent token stays on the server. The browser never receives it. This is the proxy
model that the API doc asks for in section 2.

## Redesign

The interface is being rebuilt to [design.md](design.md), in the order of
[redesign-plan.md](redesign-plan.md).

**htmx stays** (design.md section 14). The round trip from Addis to the server in Germany
is 183 ms on average and 260 ms at worst. That is fast enough to send sort, filter and
selection to the server. The dot graphs and the command palette cannot wait for a round
trip, so only those two run in the browser.

| Path | View |
|---|---|
| `/` | Overview: is anything wrong now, and the shape of the machine |
| `/containers` | every container, with state, health, cpu and memory |
| `/processes` | the top 40 processes from the agent |
| `/activity` | Docker events and alerts, newest first |
| `/alerts` | active alerts, then history. The sidebar alerts row opens it. |

The URL is the state: a reload or a shared link shows the same screen, with the inspector
(`?sel=container:<id>`, `process:<pid>` or `alert:<key>`). Press `?` for the keyboard
shortcuts, and `Ctrl K` (`⌘K` on macOS) for search and commands.

**Three layouts** (design.md section 11). The full layout from 1280px, an icon sidebar with the
inspector over the view under that, and one column with bottom tabs under 768px. The phone screen
answers "is anything wrong" at 2am, so it is not a narrowed desktop: a row is two lines, the
inspector is a full screen sheet, and a long press on the live dot pauses.

**Motion is four things** (design.md section 10): the dot graphs repaint, the inspector slides,
a new Activity row fades in, a toast rises. Nothing else moves, a test keeps it that way, and
`prefers-reduced-motion` removes all but the repaint.

**Live data.** Each page keeps one websocket to this server. The server keeps what that page
shows and sends only the regions that changed, down to one table row. See
[docs/NOTES.md](docs/NOTES.md), "Live data".

## Environment

| Variable | Default | Purpose |
|---|---|---|
| `AGENT_URL` | — | **required**, for example `https://agent.gafattechnologies.com` |
| `AGENT_TOKEN` | — | **required**, the agent bearer token |
| `DASH_PASSWORD` | empty | password for the sign in page. Empty means **no** protection. |
| `SESSION_SECRET` | random | keeps sessions valid across restarts. Use 32 random characters. |
| `WEBHOOK_TOKEN` | empty | turns on the reliable alert path, see below |
| `DASH_TITLE` | `Gafat` | wordmark and page title |
| `TZ` | `UTC` | timezone of the server for the header clock, for example `Europe/Berlin` |
| `DATA_DIR` | `data`, `/data` in Docker | holds `history.jsonl`: the events and alerts of Activity and Alerts |
| `PORT` | `8080` | listen port |
| `FIXTURE` | empty | a saved `GET /snapshot` file. The views show it, and the agent is not used. For development. |

## Deploy on Coolify

1. Push this directory to a Git repository.
2. In Coolify add a new resource, type **Dockerfile** (or **Docker Build Pack**), and select the repository.
3. Set the environment variables from the table above.
4. Add a persistent storage (a volume) with the destination path `/data`. Without it, each
   deploy starts an empty history.
5. Set the port to `8080` and attach your domain. Coolify terminates TLS.
6. Deploy. The container answers `GET /healthz` with `ok`, which the Docker healthcheck uses.

The dashboard sends no `Origin` header, because it is not a browser. The agent always
accepts such clients, so `AGENT_ORIGINS` needs no change.

## Reliable alerts, optional but advised

The agent websocket drops frames for a slow client, so an alert can be lost. The agent
also POSTs every alert to a webhook. Point that webhook here:

1. Set `WEBHOOK_TOKEN` to a long random string.
2. Ask ops to set the agent webhook to
   `https://<your-dashboard>/hooks/<WEBHOOK_TOKEN>/alert`.

Alerts from both paths merge on the alert `key`, so nothing appears twice. The agent keeps no
history, so this server writes each event and alert to `DATA_DIR/history.jsonl`. Activity,
Alerts and the inspector read it, and it survives a restart.

## Local use

```bash
export AGENT_URL=https://agent.gafattechnologies.com
export AGENT_TOKEN=...
go test ./...
go run .          # http://localhost:8080
```

Without an agent token, use the fixture: `FIXTURE=testdata/snapshot.json go run .` The
fixture is one frame, so the header says stale after two intervals.

## HTTP endpoints

| Path | Purpose |
|---|---|
| `GET /`, `/containers`, `/processes`, `/activity`, `/alerts` | the views, each a full page |
| `GET /static/*` | stylesheets, scripts and fonts |
| `GET /ws` | the live socket of the page: changed regions as HTML, graph frames as JSON |
| `POST /reconnect` | the Retry control: dial the agent once more after a 401 or 403 |
| `GET /palette` | the containers, processes and alerts of the command palette, as JSON |
| `GET /snapshot` | the last snapshot, for "copy snapshot as JSON" |
| `GET /docs/api` | apidoc.md as plain text, for "open API docs" |
| `GET /dev/graphs` | the dot graphs against synthetic data, for development (redesign-plan.md M2) |
| `GET /healthz` | liveness, no authentication |
| `POST /hooks/{token}/alert` | webhook receiver |
| `GET,POST /login`, `POST /logout` | session |

## Limits

The agent is read only, so this dashboard is read only. It cannot restart a container or
stop a process. One dashboard watches one agent. See [docs/NOTES.md](docs/NOTES.md) for
the design decisions and the open points.
