# vpsdash

A dashboard for [vpsagent](./apidoc.md). One Go binary. Server rendered HTML with
[htmx](https://htmx.org). No build step, no database, no JavaScript framework.

```
browser --(session cookie)--> vpsdash --(bearer token, 1 websocket)--> vpsagent
```

The agent token stays on the server. The browser never receives it. This is the proxy
model that the API doc asks for in section 2.

## What it shows

| Panel | Refresh | Content |
|---|---|---|
| Host bar | 2 s | hostname, uptime, cores, connection state, data age, alert count |
| CPU, Memory, Load, Network | 2 s | current value, 5/15/30 minute chart, per core bars, swap, interface totals |
| Disks | 2 s | fill bar per mount, read and write rate |
| Containers | 5 s | state, health, CPU, memory, status, with filter and search |
| Alerts | 3 s | firing rows, crashes and restarts, rows that cleared in the last 30 minutes |
| Docker events | 3 s | start, die, kill, oom, restart, health, newest first |
| Processes | 3 s | top 40, sort on any column, search by name, user, command or pid |

Charts come from a memory buffer in this server. It holds 30 minutes and it is empty
after a restart. The agent keeps no history of its own.

## Environment

| Variable | Default | Purpose |
|---|---|---|
| `AGENT_URL` | — | **required**, for example `https://agent.gafattechnologies.com` |
| `AGENT_TOKEN` | — | **required**, the agent bearer token |
| `DASH_PASSWORD` | empty | password for the sign in page. Empty means **no** protection. |
| `SESSION_SECRET` | random | keeps sessions valid across restarts. Use 32 random characters. |
| `WEBHOOK_TOKEN` | empty | turns on the reliable alert path, see below |
| `DASH_TITLE` | `VPS Monitor` | page title |
| `PORT` | `8080` | listen port |

## Deploy on Coolify

1. Push this directory to a Git repository.
2. In Coolify add a new resource, type **Dockerfile** (or **Docker Build Pack**), and select the repository.
3. Set the environment variables from the table above.
4. Set the port to `8080` and attach your domain. Coolify terminates TLS.
5. Deploy. The container answers `GET /healthz` with `ok`, which the Docker healthcheck uses.

The dashboard sends no `Origin` header, because it is not a browser. The agent always
accepts such clients, so `AGENT_ORIGINS` needs no change.

## Reliable alerts, optional but advised

The agent websocket drops frames for a slow client, so an alert can be lost. The agent
also POSTs every alert to a webhook. Point that webhook here:

1. Set `WEBHOOK_TOKEN` to a long random string.
2. Ask ops to set the agent webhook to
   `https://<your-dashboard>/hooks/<WEBHOOK_TOKEN>/alert`.

Alerts from both paths merge on the alert `key`, so nothing appears twice.

## Local use

```bash
export AGENT_URL=https://agent.gafattechnologies.com
export AGENT_TOKEN=...
go test ./...
go run .          # http://localhost:8080
```

## HTTP endpoints

| Path | Purpose |
|---|---|
| `GET /` | the dashboard |
| `GET /f/*` | HTML fragments for htmx |
| `GET /healthz` | liveness, no authentication |
| `POST /hooks/{token}/alert` | webhook receiver |
| `GET,POST /login`, `POST /logout` | session |

## Limits

The agent is read only, so this dashboard is read only. It cannot restart a container or
stop a process. One dashboard watches one agent. See [docs/NOTES.md](docs/NOTES.md) for
the design decisions and the open points.
