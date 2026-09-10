# vpsagent — dashboard integration guide

Everything needed to build the monitoring page that consumes this agent. Written for the
frontend developer. You do not need access to the server to build against this.

- **Base URL:** `https://agent.gafattechnologies.com`
- **Transport:** one WebSocket, plus one REST endpoint for the initial paint
- **Payloads:** JSON, one object per frame, discriminated by a `type` field
- **Cadence:** a full snapshot every 2s, events and alerts whenever they happen

The agent is a single Go binary on the host. It has no database and keeps no history. Every
frame is the current state at the moment it was produced. If the dashboard wants graphs over
time, it buffers frames itself or your backend stores them.

---

## 1. Endpoints

| Method | Path | Auth | Purpose |
|---|---|---|---|
| GET | `/healthz` | none | liveness. Returns `ok` as `text/plain`. |
| GET | `/snapshot` | yes | the most recent snapshot as JSON. For first paint and for polling fallback. |
| GET | `/ws` | yes | the live stream. |

`/snapshot` returns **503** with body `no snapshot yet` if the agent started less than one tick
ago and has nothing cached. Treat that as "retry shortly", not as an error state.

### Auth

A single static bearer token. Two accepted forms:

```
Authorization: Bearer <token>          # preferred, works for fetch()
GET /ws?token=<token>                  # for WebSocket, see below
```

Anything else gets **401** with body `unauthorized`. The comparison is constant-time.

The browser `WebSocket` constructor cannot set request headers. That is why the query
parameter exists. It is not a second-class path, it is the only one available to a browser.

### Origin checking

The agent validates the `Origin` header against `AGENT_ORIGINS` (currently `*`, meaning any).
Native clients such as React Native send no `Origin` and are always allowed. If the deployment
later restricts this, a rejected origin fails the handshake with **403** before the upgrade
completes. Ask ops to add your dashboard domain to that list before you go to production.

---

## 2. Security: do not put the token in the browser

The token is long-lived and grants full read access to process lists, container names and
command lines for the whole server. Shipping it into a web bundle publishes it. A URL query
parameter is also the most logged place in the stack: proxy access logs, browser history,
`Referer` headers.

For the **React Native app** this is less acute, but the token still belongs in secure storage
(Keychain / Keystore), not in the JS bundle or in `.env` committed to the repo.

For a **web dashboard**, proxy it. Your backend holds the token and the browser talks to your
backend using the session the user already has:

```
browser  --(session cookie)-->  your backend  --(bearer token)-->  vpsagent
```

Two ways to do that:

1. **WebSocket proxy.** Your backend opens one upstream connection to the agent and fans it out
   to authenticated browser clients. One upstream connection regardless of viewer count, and
   you can drop fields the frontend does not need.
2. **Short-lived ticket.** Your backend issues a signed, single-use, 30-second token that the
   browser puts in the `?token=` parameter. This requires the agent to accept multiple tokens,
   which it does not do today. Would need a small change server-side.

Option 1 needs no agent change and is the recommendation. Build against the agent directly
during development, put the proxy in before anything ships.

---

## 3. Frame types

Every frame has `type` and `ts`. `ts` is **Unix milliseconds**, from the server's clock. Do not
assume it matches the client clock; for "x seconds ago" labels, compute the offset once from
the first frame and apply it, or just render the server timestamp as absolute time.

Three types: `snapshot`, `event`, `alert`.

### 3.1 `snapshot`

Emitted every `INTERVAL` (currently 2s). The full current state.

```json
{
  "type": "snapshot",
  "ts": 1789066250850,
  "host": {
    "hostname": "mail.gafattechnologies.com",
    "uptime": 4074552,
    "cores": 6,
    "load1": 0.47, "load5": 0.84, "load15": 0.97
  },
  "cpu": {
    "total": 16.87,
    "per_core": [16.24, 18.27, 16.75, 13.78, 20.81, 15.38]
  },
  "mem": {
    "total": 12541456384, "used": 6155759616, "available": 6385696768,
    "cached": 4028911616, "free": 3083137024, "used_pct": 49.08,
    "swap_total": 8589930496, "swap_used": 8126464
  },
  "disks": [
    { "mount": "/", "device": "/dev/sda1", "total": 206900281344,
      "used": 46831345664, "used_pct": 22.64, "read_bps": 0, "write_bps": 2047 }
  ],
  "net": [
    { "iface": "eth0", "rx_bps": 36, "tx_bps": 26,
      "rx_total": 52000035851, "tx_total": 21028173459 }
  ],
  "procs": [
    { "pid": 2770180, "name": "dockerd",
      "cmd": "/usr/bin/dockerd -H fd:// --containerd=/run/containerd/containerd.sock",
      "user": "root", "threads": 33, "rss": 347688960, "cpu_pct": 4.15 }
  ],
  "containers": [
    { "id": "fd8c45435501", "name": "n8n", "image": "n8nio/n8n:latest",
      "state": "running", "status": "Up 2 weeks (healthy)", "health": "healthy",
      "cpu_pct": 0.41, "mem_used": 449941504, "mem_limit": 2147483648 }
  ]
}
```

#### Field reference

**`host`**

| Field | Type | Notes |
|---|---|---|
| `hostname` | string | FQDN as the host reports it |
| `uptime` | uint | **seconds** since boot |
| `cores` | int | logical cores including hyperthreads. Use this to scale load and CPU displays. |
| `load1` `load5` `load15` | float | raw load averages. Not percentages. A useful red line is `cores * 1.5`. |

**`cpu`**

| Field | Type | Notes |
|---|---|---|
| `total` | float | 0..100, averaged across all cores. This is the headline number. |
| `per_core` | float[] | 0..100 each, length equals `cores`, index order is stable across frames |

**`mem`** — all byte counts are `uint64`.

`used_pct` comes from the OS and is already computed; do not derive it from `used / total`, the
two differ because of how Linux accounts for cache and buffers. `available` is the number that
actually predicts whether the next allocation succeeds, so a "memory pressure" indicator should
key off `available / total`, not off `used_pct`. `swap_total` of 0 means no swap configured;
guard the division.

**`disks[]`** — one entry per physical mount. `squashfs` and `overlay` are filtered out, so
container layers do not appear.

`total`, `used` are bytes; `used_pct` is 0..100. `read_bps` and `write_bps` are **bytes per
second**, averaged over the interval since the previous frame, not cumulative. They read 0 on
the first frame after the agent starts, and 0 for any mount whose device has no matching IO
counter (`/boot/efi` typically).

**`net[]`** — one entry per real interface. Loopback and all docker plumbing (`docker*`,
`veth*`, `br-*`) are filtered out, so in practice this is just `eth0`.

`rx_bps` / `tx_bps` are **bytes per second** over the last interval. Multiply by 8 for bits if
you want to display Mbps. `rx_total` / `tx_total` are cumulative bytes since boot; they are
counters, so only their delta is meaningful, and they can reset to 0 if the interface is
recreated. The agent already clamps negative deltas to 0.

**`procs[]`** — top 40 by CPU, then by RSS. Not the full process table.

| Field | Type | Notes |
|---|---|---|
| `pid` | int | not stable across restarts of the process |
| `name` | string | executable name, e.g. `python`. Frequently duplicated. |
| `cmd` | string | full command line. Can be very long. Truncate in the UI, full text on hover or tap. |
| `user` | string | login name, or the numeric UID as a string (`"9999"`) when the process runs in a container and the host has no passwd entry for that UID |
| `threads` | int | |
| `rss` | uint | resident bytes |
| `cpu_pct` | float | **100 means one saturated core.** Can exceed 100 for multithreaded processes. Same scale as `containers[].cpu_pct` and as `htop`. It is *not* on the same scale as `cpu.total`. |

The set of PIDs changes between frames. Key list rows by `pid`, and expect rows to appear and
vanish constantly as short-lived processes enter and leave the top 40. A process that just
started reports `cpu_pct: 0` on its first appearance, because a rate needs two samples.

**`containers[]`** — every container, including stopped ones.

| Field | Type | Notes |
|---|---|---|
| `id` | string | short id, 12 hex chars. Stable. **Use this as the React key**, not `name`. |
| `name` | string | Coolify generates long suffixed names like `core-krvfkyt042xgfnky6r5gyh32-193007933683`. Consider trimming the suffix for display. |
| `image` | string | may be a bare `sha256:...` digest for images with no tag |
| `state` | string | `running`, `exited`, `restarting`, `created`, `paused`, `dead` |
| `status` | string | docker's human string, e.g. `Up 2 weeks (healthy)` or `Exited (137) 2 hours ago`. Display as-is, do not parse. |
| `health` | string | `healthy`, `unhealthy`, `starting`, or `""` when the image defines no healthcheck. Empty is normal, not a problem state. |
| `cpu_pct` | float | 100 = one saturated core, same as `docker stats` |
| `mem_used` | uint | bytes, with page cache subtracted the same way the docker CLI does |
| `mem_limit` | uint | bytes. **When no limit is set this equals total host RAM.** Rendering `mem_used / mem_limit` as a bar is misleading for those. Only show the ratio when `mem_limit < host.mem.total`. |

Container data refreshes on its own slower cadence (`CONTAINER_INTERVAL`, currently 5s), so the
same `containers` array repeats across two or three consecutive snapshots. This is expected.
Do not animate on container fields every frame; diff them and only re-render on change.

`cpu_pct` is 0 for a container's first appearance, same two-sample reason as processes.

### 3.2 `event`

Raw Docker lifecycle events, forwarded as they arrive. Unbuffered and not deduplicated. There
is no replay: events that happened before you connected are gone.

```json
{ "type": "event", "ts": 1789065476100, "kind": "container.die",
  "container": "vpsagent-test",
  "attrs": { "image": "alpine", "exitCode": "3" } }
```

| Field | Notes |
|---|---|
| `kind` | one of `container.start`, `container.die`, `container.kill`, `container.oom`, `container.restart`, `container.health` |
| `container` | container name |
| `attrs` | optional string map. `image` on most. `exitCode` and `signal` on `die` and `kill`. `health` on `container.health`, with value `healthy`, `unhealthy` or `starting`. **All values are strings**, including `exitCode`. Parse before comparing numerically. |

Good use: an activity feed. `container.die` with `exitCode: "0"` is a clean stop and should read
as neutral, not as a failure.

### 3.3 `alert`

Output of the agent's rule engine. The same JSON is also POSTed to the configured webhook, so
your push notifications and your dashboard see identical payloads.

```json
{ "type": "alert", "ts": 1789065476150, "rule": "disk_high", "key": "disk_high:/",
  "severity": "crit", "msg": "disk / at 91%", "value": 91.2, "firing": true }
```

| Field | Notes |
|---|---|
| `rule` | rule id, see table below |
| `key` | **stable identity across fire and resolve.** Keep one row per `key` in the UI and update it in place. |
| `severity` | `warn` or `crit` |
| `msg` | human string, ready to display |
| `value` | float, the measurement that triggered it. Omitted for rules with no meaningful number. |
| `firing` | `true` = active, `false` = resolved |

Message prefixes carry meaning:

- no prefix, `firing: true` — first fire
- `still: ` prefix, `firing: true` — reminder, re-sent every `ALERT_REPEAT` (30m) while active
- `resolved: ` prefix, `firing: false` — condition cleared

#### Rules

Threshold rules. Need 3 consecutive ticks to fire and 3 to resolve, so brief spikes do not
produce noise. All of these send a matching `firing: false` when they clear.

| `rule` | `key` shape | Fires when |
|---|---|---|
| `disk_high` | `disk_high:/mount` | mount at or above 90% |
| `mem_low` | `mem_low` | available memory at or below 10% |
| `load_high` | `load_high` | `load1 > cores * 1.5` |
| `container_down` | `container_down:name` | container in `Exited` state with a non-zero exit code |
| `container_unhealthy` | `container_unhealthy:name` | healthcheck reports unhealthy |

One-shot rules, fired straight off the event stream. **These never send a resolve.** They are
notifications of something that already happened, so the UI should treat them as feed entries
with a timestamp, not as state rows that need clearing.

| `rule` | `key` shape | Fires when |
|---|---|---|
| `container_crash` | `container_crash:name` | container exited non-zero |
| `container_oom` | `container_oom:name` | kernel OOM-killed the container |
| `restart_loop` | `restart_loop:name` | 3+ starts within 2 minutes. Rate-limited to one per 30m per container. |

A clean `docker stop` produces exit code 0 and deliberately fires nothing.

If a container is deleted while one of its alerts is firing, the agent sends a resolve with
`msg: "resolved: <name> removed"` so the row can be cleared.

---

## 4. Connection handling

### On connect

The server immediately sends the last cached snapshot, before the next tick. A fresh connection
paints in milliseconds rather than waiting up to 2s. If the agent has produced nothing yet
(just restarted), no replay frame is sent and the first frame arrives on the next tick.

### Keepalive

The server sends a WebSocket ping every 30s and requires a pong within 5s. Browser and React
Native WebSocket implementations answer pings automatically at the protocol level. There is
nothing to implement, and no application-level heartbeat message exists. Do not send anything
to the server; the connection is one-way and inbound messages are ignored.

### Backpressure

Each client has a 64-frame send buffer. If a client cannot keep up, the server **drops frames
for that client** rather than blocking or disconnecting. Consequences:

- Snapshots may skip. Never assume frames are consecutive or that `ts` advances by exactly the
  interval. Anything computed from deltas between frames must use the actual `ts` difference.
- Events and alerts can be lost under sustained overload. **The WebSocket is not a reliable
  alert channel.** The webhook path is the reliable one. Your dashboard should read alert
  history from your own backend, and use the WebSocket only for immediacy.

A slow client is usually a slow render loop, so fixing the render loop fixes the drops.

### Reconnect

The server closes on write timeout, deploy, or restart. There is no auto-reconnect built in.
Implement exponential backoff with jitter, starting around 1s, capping around 30s. On a
successful reconnect the replay frame gives you fresh state, so no catch-up logic is needed for
snapshots. There is no catch-up for missed events or alerts; refetch those from your backend.

Distinguish the failure modes: **401** means the token is wrong or missing and retrying will not
help, so surface it instead of looping. **403** is an origin rejection, same deal. Network
errors and clean closes should retry.

### Reference client

```ts
type Snapshot = { type: "snapshot"; ts: number; host: Host; cpu: Cpu; mem: Mem;
                  disks: Disk[]; net: Net[]; procs: Proc[]; containers: Container[] };
type AgentEvent = { type: "event"; ts: number; kind: string; container: string;
                    attrs?: Record<string, string> };
type Alert = { type: "alert"; ts: number; rule: string; key: string;
               severity: "warn" | "crit"; msg: string; value?: number; firing: boolean };
type Frame = Snapshot | AgentEvent | Alert;

function connect(url: string, onFrame: (f: Frame) => void) {
  let ws: WebSocket | null = null;
  let attempt = 0;
  let stopped = false;

  const open = () => {
    ws = new WebSocket(url);

    ws.onmessage = (e) => {
      try { onFrame(JSON.parse(e.data as string)); }
      catch { /* ignore malformed frame, keep the socket */ }
    };

    ws.onopen = () => { attempt = 0; };

    ws.onclose = (e) => {
      if (stopped) return;
      // 1008 / 1002-class closes after an auth failure are terminal
      if (e.code === 1008) { console.error("agent auth rejected"); return; }
      const wait = Math.min(30_000, 1000 * 2 ** attempt++) * (0.5 + Math.random() / 2);
      setTimeout(open, wait);
    };
  };

  open();
  return () => { stopped = true; ws?.close(); };
}
```

---

## 5. Rendering notes

The volume is the problem: 40 processes and 32 containers arriving every 2 seconds. Storing a
whole snapshot in one state atom re-renders every subscriber twice a second.

**Split state by section.** Host, CPU, memory, disks, net, processes and containers all update
at different rates and are viewed at different times. Keep them in separate stores or separate
contexts so the process table does not re-render when a CPU number moves. With `useState` in a
single component, that separation does not exist.

**Do not re-render at full frame rate.** The snapshot is 2s; the eye needs less than that for
tables. Coalesce into an animation frame or throttle process and container tables to every
second or third snapshot. Charts can consume every frame; tables should not.

**Keys.** `container.id` for containers. `proc.pid` for processes. Never the array index; both
lists reorder every frame because they are sorted by CPU.

**Sorting churn.** Processes come pre-sorted by CPU, so rows jump constantly. Consider a
client-side sort the user controls (default by RSS, which is far more stable) or a short moving
average on `cpu_pct` before sorting.

**History.** The agent stores nothing. For sparklines, keep a bounded ring buffer client-side,
120 entries is 4 minutes at 2s. Never an unbounded array; a page left open overnight is 43,000
snapshots. Anything longer than the session lives in your backend.

**Formatting.** Bytes need binary units (GiB, 1024-based) to match `df` and `docker stats`.
`uptime` is seconds and wants a "45d 17:45" style. Rates are bytes/sec and want "1.2 MB/s".

**Empty and degraded states.** `containers` is `[]` when the docker socket is unreachable, which
looks identical to "no containers exist". Both render as empty; a note is worth showing. Every
array field is always present as an array, never `null`, so `.map()` is safe without guards.

**The two CPU scales.** `cpu.total` and `per_core` are 0..100 across the machine. `procs[].cpu_pct`
and `containers[].cpu_pct` are 100-per-core and can exceed 100. Showing a process at "412%" next
to a host gauge at "17%" is correct and matches `htop`, but it needs a tooltip or the user will
report it as a bug.

---

## 6. Server configuration reference

Read-only context. Changing any of these is an ops task, not a frontend one, but the dashboard's
assumptions depend on them.

| Variable | Default | Effect on the dashboard |
|---|---|---|
| `INTERVAL` | `2s` | snapshot cadence |
| `CONTAINER_INTERVAL` | `5s` | how often container data actually changes |
| `TOP_PROCS` | `40` | length of `procs[]` |
| `DISK_CRIT_PCT` | `90` | `disk_high` threshold |
| `MEM_MIN_PCT` | `10` | `mem_low` threshold |
| `LOAD_FACTOR` | `1.5` | `load_high` is `load1 > cores * this` |
| `ALERT_FOR` | `3` | consecutive ticks before fire or resolve |
| `ALERT_REPEAT` | `30m` | reminder cadence for `still:` alerts |
| `RESTART_LOOP_N` | `3` | starts needed for `restart_loop` |
| `RESTART_LOOP_WINDOW` | `2m` | window for the above |
| `IGNORE_CONTAINERS` | empty | container names excluded from alerting. They still appear in `containers[]`. |

If the dashboard hardcodes "2 seconds" anywhere in copy or in a stale-data timeout, note that it
is a server setting and can change. Deriving staleness from `ts` gaps is safer than a constant.

---

## 7. Local development

Get a token from ops, then:

```bash
export TOKEN=<token>
curl -s -H "Authorization: Bearer $TOKEN" https://agent.gafattechnologies.com/snapshot | jq .
```

That single response is enough to build every panel against. Save one to a fixture file and
drive the UI from it, then switch to the live socket once the layout works.

To watch the live stream from a terminal:

```bash
python3 -c '
import asyncio, json, os, websockets
async def m():
    async with websockets.connect("wss://agent.gafattechnologies.com/ws?token="+os.environ["TOKEN"]) as w:
        while True:
            f = json.loads(await w.recv())
            if f["type"] == "snapshot":
                print("cpu %.1f%%  mem %.1f%%  containers %d" %
                      (f["cpu"]["total"], f["mem"]["used_pct"], len(f["containers"])))
            else:
                print(f)
asyncio.run(m())'
```

Events and alerts are rare on a healthy server, which makes them hard to build against. Ask ops
to trigger a real one:

```bash
docker run --rm --name test-crash alpine sh -c 'exit 3'
```

That produces a `container.start` event, a `container.die` event with `exitCode: "3"`, and a
`container_crash` alert, in that order, within about a second. It touches nothing else on the
server. Build the feed and alert UI against that.

---

## 8. Known limitations

- **No history.** Restarting the agent loses everything. Persistence is your backend's job.
- **No reliability guarantee on the socket.** Frames are dropped for slow clients. Alerts that
  matter must come from the webhook path.
- **Top 40 processes only.** A process below the cut is invisible, and there is no way to query
  for a specific PID.
- **One host.** The schema has no server identifier. Monitoring a second VPS means a second
  agent, a second URL, and a `serverId` added by your backend when it proxies.
- **No control plane.** Read-only. No restarting containers, no killing processes. Any such
  feature is new server-side work and carries obvious authorization questions.
- **Alert state is in memory.** An agent restart clears which alerts were firing, so a condition
  that is still true will fire again as if new. Deduplicate on `key` in the backend if repeat
  pushes are a problem.
