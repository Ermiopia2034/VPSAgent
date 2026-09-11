package main

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"sync"
	"time"
)

// The agent keeps no history, so this process is the only history there is.
// All buffers are bounded; nothing is written to disk.
const (
	frameCap   = 150 // graph frames, 5 min at a 2s cadence: more than the widest graph shows
	eventCap   = 200
	feedCap    = 100
	historyCap = 20        // messages kept for one alert key, for the inspector
	resolveTTL = time.Hour // the overview shows alerts resolved in the last hour
)

// oneShot rules never send a resolve. They are feed entries, not state rows.
var oneShot = map[string]bool{"container_crash": true, "container_oom": true, "restart_loop": true}

type AlertRow struct {
	Alert
	First   time.Time
	Last    time.Time
	Src     string  // ws or webhook
	History []Alert // newest first: the fire, the reminders and the resolve of this key
}

// ConnState is the upstream connection to the agent, design.md section 8.
type ConnState struct {
	Up      bool
	Since   time.Time
	Err     string
	RetryAt time.Time // the next dial while down
	Auth    bool      // 401 or 403: a retry cannot help, so only Retry dials again
}

type Store struct {
	mu      sync.RWMutex
	snap    *Snapshot
	recvAt  time.Time
	frames  [][]byte // graph frames as JSON, oldest first
	seq     int64    // frames put since start
	events  []Event  // newest first
	feed    []Alert  // one-shot alerts, newest first
	active  map[string]*AlertRow
	conn    ConnState
	changed chan struct{} // closed at each change, so every live socket wakes
	retry   chan struct{}
}

func NewStore() *Store {
	return &Store{active: map[string]*AlertRow{}, changed: make(chan struct{}), retry: make(chan struct{}, 1)}
}

// notify wakes the live sockets. The caller holds mu.
func (s *Store) notify() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// Changed returns a channel that is closed at the next change.
func (s *Store) Changed() <-chan struct{} {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.changed
}

func (s *Store) PutSnapshot(sn *Snapshot) {
	f := graphFrame(sn)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snap, s.recvAt = sn, time.Now()
	s.frames = append(s.frames, f)
	if len(s.frames) > frameCap {
		s.frames = s.frames[len(s.frames)-frameCap:]
	}
	s.seq++
	s.notify()
}

// graphFrame is one column of every graph: the series of design.md section 3, named as the
// data-series of their canvases.
func graphFrame(sn *Snapshot) []byte {
	r := func(v float64) float64 { return math.Round(v*100) / 100 }
	m := sn.Mem
	v := map[string]any{"cpu": r(sn.CPU.Total), "load": r(sn.Host.Load1),
		"mem":  []float64{r(pct(float64(m.Used), float64(m.Total))), r(pct(float64(m.Cached), float64(m.Total)))},
		"swap": []float64{r(pct(float64(m.SwapUsed), float64(m.SwapTotal)))}}
	var rx, tx float64
	for _, n := range sn.Net {
		rx, tx = rx+n.RxBps, tx+n.TxBps
	}
	v["rx"], v["tx"] = r(rx), r(tx)
	if d := rootDisk(sn); d != nil {
		v["disk"] = []float64{r(d.UsedPct)}
	}
	for i, c := range sn.CPU.PerCore {
		v["core"+strconv.Itoa(i)] = r(c)
	}
	for _, c := range sn.Containers {
		v["c-"+c.ID], v["m-"+c.ID] = r(c.CPUPct), c.MemUsed
	}
	for _, p := range sn.Procs {
		v["p-"+strconv.Itoa(p.PID)] = r(p.CPUPct)
	}
	b, _ := json.Marshal(map[string]any{"ts": sn.TS, "s": v})
	return b
}

// Frames returns the graph frames put after seq, and the seq of the newest. A socket that
// asks with 0 gets the whole history.
func (s *Store) Frames(after int64) ([][]byte, int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	i := max(0, int(after-(s.seq-int64(len(s.frames)))))
	return s.frames[min(i, len(s.frames)):], s.seq
}

func (s *Store) PutEvent(e Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append([]Event{e}, s.events...)
	if len(s.events) > eventCap {
		s.events = s.events[:eventCap]
	}
}

// PutAlert accepts frames from the socket and from the webhook. Both paths
// carry the same payload, so duplicates are merged on key.
func (s *Store) PutAlert(a Alert, src string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if oneShot[a.Rule] {
		for i, f := range s.feed {
			if i > 20 {
				break
			}
			if f.Key == a.Key && f.TS == a.TS {
				return
			}
		}
		s.feed = append([]Alert{a}, s.feed...)
		if len(s.feed) > feedCap {
			s.feed = s.feed[:feedCap]
		}
		return
	}
	now := time.Now()
	r, ok := s.active[a.Key]
	if ok && r.History[0].TS == a.TS {
		return // the same alert from the other path
	}
	if !ok {
		r = &AlertRow{First: now}
		s.active[a.Key] = r
	}
	r.Alert, r.Last, r.Src = a, now, src
	r.History = append([]Alert{a}, r.History[:min(len(r.History), historyCap-1)]...)
	for k, v := range s.active {
		if !v.Firing && now.Sub(v.Last) > resolveTTL {
			delete(s.active, k)
		}
	}
	s.notify()
}

func (s *Store) SetUp() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.conn.Up {
		s.conn = ConnState{Up: true, Since: time.Now()}
		s.notify()
	}
}

func (s *Store) SetDown(err string, retryAt time.Time, auth bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conn = ConnState{Err: err, Since: time.Now(), RetryAt: retryAt, Auth: auth}
	s.notify()
}

// Retry asks runAgent to dial now, also after a 401 or 403 stopped it.
func (s *Store) Retry() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conn.Auth, s.conn.Err = false, ""
	s.notify()
	select {
	case s.retry <- struct{}{}:
	default:
	}
}

func (s *Store) Conn() ConnState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.conn
}

// Snap returns the last snapshot, the local time it arrived and the clock
// offset between this host and the agent host.
func (s *Store) Snap() (*Snapshot, time.Time, time.Duration) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.snap == nil {
		return nil, time.Time{}, 0
	}
	return s.snap, s.recvAt, s.recvAt.Sub(time.UnixMilli(s.snap.TS))
}

func (s *Store) Events(n int) []Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if n > len(s.events) {
		n = len(s.events)
	}
	out := make([]Event, n)
	copy(out, s.events[:n])
	return out
}

// Alerts returns firing rows (worst first), rows that cleared recently, and
// the one-shot feed.
func (s *Store) Alerts() (firing, resolved []AlertRow, feed []Alert) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.active {
		if r.Firing {
			firing = append(firing, *r)
		} else {
			resolved = append(resolved, *r)
		}
	}
	sort.Slice(firing, func(i, j int) bool {
		if (firing[i].Severity == "crit") != (firing[j].Severity == "crit") {
			return firing[i].Severity == "crit"
		}
		return firing[i].TS > firing[j].TS
	})
	sort.Slice(resolved, func(i, j int) bool { return resolved[i].TS > resolved[j].TS })
	feed = make([]Alert, len(s.feed))
	copy(feed, s.feed)
	return
}
